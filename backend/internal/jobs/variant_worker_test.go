package jobs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/cshum/vipsgen/v2/vips"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
)

type memoryImageRepo struct {
	mu       sync.Mutex
	images   map[uuid.UUID]*db.Image
	variants map[uuid.UUID]map[string]db.ImageVariant
}

func newMemoryImageRepo() *memoryImageRepo {
	return &memoryImageRepo{
		images:   make(map[uuid.UUID]*db.Image),
		variants: make(map[uuid.UUID]map[string]db.ImageVariant),
	}
}

func (m *memoryImageRepo) CreateImage(_ context.Context, img *db.Image) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *img
	m.images[img.ID] = &cp
	return nil
}

func (m *memoryImageRepo) CreateImageWithTx(ctx context.Context, img *db.Image, afterInsert func(ctx context.Context, tx pgx.Tx) error) error {
	if err := m.CreateImage(ctx, img); err != nil {
		return err
	}
	if afterInsert != nil {
		return afterInsert(ctx, nil)
	}
	return nil
}

func (m *memoryImageRepo) GetImageByID(_ context.Context, id uuid.UUID) (*db.Image, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	img, ok := m.images[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *img
	return &cp, nil
}

func (m *memoryImageRepo) UpsertImageVariant(_ context.Context, variant *db.ImageVariant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	byKind, ok := m.variants[variant.ImageID]
	if !ok {
		byKind = make(map[string]db.ImageVariant)
		m.variants[variant.ImageID] = byKind
	}
	byKind[variant.Kind] = *variant
	return nil
}

func (m *memoryImageRepo) ListImageVariants(_ context.Context, imageID uuid.UUID) ([]db.ImageVariant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byKind := m.variants[imageID]
	out := make([]db.ImageVariant, 0, len(byKind))
	for _, v := range byKind {
		out = append(out, v)
	}
	return out, nil
}

func (m *memoryImageRepo) ListImageIDsMissingVariants(_ context.Context, requiredKinds []string, limit int) ([]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []uuid.UUID
	for id := range m.images {
		byKind := m.variants[id]
		if len(byKind) < len(requiredKinds) {
			ids = append(ids, id)
		}
		if limit > 0 && len(ids) >= limit {
			break
		}
	}
	return ids, nil
}

func (m *memoryImageRepo) ListAllImageIDs(_ context.Context, _ *uuid.UUID, limit int) ([]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]uuid.UUID, 0, len(m.images))
	for id := range m.images {
		ids = append(ids, id)
		if limit > 0 && len(ids) >= limit {
			break
		}
	}
	return ids, nil
}

func (m *memoryImageRepo) GetImageFilenamesByIDs(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[uuid.UUID]string, len(ids))
	for _, id := range ids {
		if img, ok := m.images[id]; ok {
			out[id] = img.OriginalFilename
		}
	}
	return out, nil
}

func largePNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	raw, err := vips.NewBlack(w, h, &vips.BlackOptions{Bands: 3})
	if err != nil {
		t.Fatalf("vips.NewBlack: %v", err)
	}
	defer raw.Close()

	srgb, err := raw.Copy(&vips.CopyOptions{Interpretation: vips.InterpretationSrgb})
	if err != nil {
		t.Fatalf("vips.Copy: %v", err)
	}
	defer srgb.Close()

	data, err := srgb.PngsaveBuffer(nil)
	if err != nil {
		t.Fatalf("PngsaveBuffer: %v", err)
	}
	return data
}

func TestGenerateImageVariantsWorker_Work(t *testing.T) {
	imaging.Startup(nil)
	ctx := context.Background()

	store, err := storage.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}
	repo := newMemoryImageRepo()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	worker := NewGenerateImageVariantsWorker(repo, store, logger)

	imageID, _ := uuid.NewV7()
	userID, _ := uuid.NewV7()
	pngData := largePNGBytes(t, 2000, 1000)

	stored, err := store.SaveOriginal(imageID, bytes.NewReader(pngData), 10*1024*1024)
	if err != nil {
		t.Fatalf("SaveOriginal: %v", err)
	}

	if err := repo.CreateImage(ctx, &db.Image{
		ID:               imageID,
		UserID:           userID,
		OriginalFilename: "poster.png",
		StoragePath:      stored.RelativePath,
		MimeType:         stored.MimeType,
		SizeBytes:        stored.SizeBytes,
		SHA256:           stored.SHA256,
		Width:            stored.Width,
		Height:           stored.Height,
		CreatedAt:        time.Now().UTC(),
	}); err != nil {
		t.Fatalf("CreateImage: %v", err)
	}

	job := &river.Job[GenerateImageVariantsArgs]{
		JobRow: &rivertype.JobRow{ID: 42},
		Args:   GenerateImageVariantsArgs{ImageID: imageID},
	}

	// First run creates both variants.
	if err := worker.Work(ctx, job); err != nil {
		t.Fatalf("Work() error = %v", err)
	}
	// Second run is idempotent.
	if err := worker.Work(ctx, job); err != nil {
		t.Fatalf("Work() second run error = %v", err)
	}

	variants, err := repo.ListImageVariants(ctx, imageID)
	if err != nil {
		t.Fatalf("ListImageVariants: %v", err)
	}
	if len(variants) != 2 {
		t.Fatalf("len(variants) = %d, want 2", len(variants))
	}

	byKind := make(map[string]db.ImageVariant, len(variants))
	for _, v := range variants {
		byKind[v.Kind] = v
		if v.MimeType != "image/webp" {
			t.Errorf("variant %s mime_type = %q, want image/webp", v.Kind, v.MimeType)
		}
		absPath, err := store.ResolvePath(v.StoragePath)
		if err != nil {
			t.Fatalf("ResolvePath(%s): %v", v.StoragePath, err)
		}
		if _, err := os.Stat(absPath); err != nil {
			t.Fatalf("variant file missing at %s: %v", absPath, err)
		}
		if filepath.Ext(absPath) != ".webp" {
			t.Errorf("variant ext = %q, want .webp", filepath.Ext(absPath))
		}
	}

	if thumb := byKind[db.VariantKindThumbnail]; thumb.Width != 400 || thumb.Height != 200 {
		t.Errorf("thumbnail dims = %dx%d, want 400x200", thumb.Width, thumb.Height)
	}
	if prev := byKind[db.VariantKindPreview]; prev.Width != 1600 || prev.Height != 800 {
		t.Errorf("preview dims = %dx%d, want 1600x800", prev.Width, prev.Height)
	}

	// Missing image ID should return a river.JobCancel error (check via errors.As or non-nil).
	missingID, _ := uuid.NewV7()
	cancelErr := worker.Work(ctx, &river.Job[GenerateImageVariantsArgs]{
		JobRow: &rivertype.JobRow{ID: 43},
		Args:   GenerateImageVariantsArgs{ImageID: missingID},
	})
	if cancelErr == nil {
		t.Fatal("expected error for missing image")
	}
	var riverCancelErr *rivertype.JobCancelError
	if !errors.As(cancelErr, &riverCancelErr) {
		t.Errorf("expected *rivertype.JobCancelError, got %T (%v)", cancelErr, cancelErr)
	}
}
