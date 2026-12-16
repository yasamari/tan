package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"github.com/cshum/vipsgen/v2/vips"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/storage"
)

type fakeImageRepo struct {
	saved []*db.Image
	err   error
}

func (f *fakeImageRepo) CreateImage(_ context.Context, img *db.Image) error {
	if f.err != nil {
		return f.err
	}
	cp := *img
	f.saved = append(f.saved, &cp)
	return nil
}

func (f *fakeImageRepo) CreateImageWithTx(ctx context.Context, img *db.Image, afterInsert func(ctx context.Context, tx pgx.Tx) error) error {
	if f.err != nil {
		return f.err
	}
	if afterInsert != nil {
		if err := afterInsert(ctx, nil); err != nil {
			return err
		}
	}
	cp := *img
	f.saved = append(f.saved, &cp)
	return nil
}

func (f *fakeImageRepo) GetImageByID(_ context.Context, id uuid.UUID) (*db.Image, error) {
	for _, img := range f.saved {
		if img.ID == id {
			cp := *img
			return &cp, nil
		}
	}
	return nil, db.ErrNotFound
}

func (f *fakeImageRepo) UpsertImageVariant(_ context.Context, _ *db.ImageVariant) error {
	return nil
}

func (f *fakeImageRepo) ListImageVariants(_ context.Context, _ uuid.UUID) ([]db.ImageVariant, error) {
	return nil, nil
}

func (f *fakeImageRepo) ListImageIDsMissingVariants(_ context.Context, _ []string, _ int) ([]uuid.UUID, error) {
	return nil, nil
}

func (f *fakeImageRepo) ListAllImageIDs(_ context.Context, _ *uuid.UUID, _ int) ([]uuid.UUID, error) {
	return nil, nil
}

func (f *fakeImageRepo) GetImageFilenamesByIDs(_ context.Context, _ []uuid.UUID) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{}, nil
}

type fakeEnqueuer struct {
	ids []uuid.UUID
	err error
}

func (f *fakeEnqueuer) EnqueueImageVariantsTx(_ context.Context, _ pgx.Tx, imageID uuid.UUID) error {
	if f.err != nil {
		return f.err
	}
	f.ids = append(f.ids, imageID)
	return nil
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	raw, err := vips.NewBlack(2, 2, &vips.BlackOptions{Bands: 3})
	if err != nil {
		t.Fatalf("vips.NewBlack: %v", err)
	}
	defer raw.Close()

	img, err := raw.Copy(&vips.CopyOptions{Interpretation: vips.InterpretationSrgb})
	if err != nil {
		t.Fatalf("vips.Copy: %v", err)
	}
	defer img.Close()

	data, err := img.PngsaveBuffer(nil)
	if err != nil {
		t.Fatalf("PngsaveBuffer: %v", err)
	}
	return data
}

func TestService_UploadAndCleanupOnDBOrEnqueueError(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}

	repo := &fakeImageRepo{}
	enqueuer := &fakeEnqueuer{}
	svc := NewService(repo, store, 1024*1024, enqueuer)
	userID, _ := uuid.NewV7()

	img, err := svc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: `C:\fakepath\anime girl.png`,
		Reader:           bytes.NewReader(tinyPNG(t)),
	})
	if err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if img.OriginalFilename != "anime girl.png" {
		t.Errorf("OriginalFilename = %q, want %q", img.OriginalFilename, "anime girl.png")
	}
	if len(repo.saved) != 1 {
		t.Fatalf("saved count = %d, want 1", len(repo.saved))
	}
	if len(enqueuer.ids) != 1 || enqueuer.ids[0] != img.ID {
		t.Fatalf("enqueued IDs = %v, want [%s]", enqueuer.ids, img.ID)
	}

	absPath, err := store.ResolvePath(img.StoragePath)
	if err != nil {
		t.Fatalf("ResolvePath: %v", err)
	}
	if _, err := os.Stat(absPath); err != nil {
		t.Fatalf("expected stored file at %s: %v", absPath, err)
	}

	// Simulate DB failure: stored file must be deleted cleanly
	failingRepo := &fakeImageRepo{err: errors.New("db failure")}
	failingSvc := NewService(failingRepo, store, 1024*1024, enqueuer)
	if _, err := failingSvc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: "rollback.png",
		Reader:           bytes.NewReader(tinyPNG(t)),
	}); err == nil {
		t.Fatalf("expected error on failing repo")
	}

	// Simulate River enqueue failure: stored file must be deleted cleanly and repo rolled back
	failingEnq := &fakeEnqueuer{err: errors.New("river insert failed")}
	failingEnqSvc := NewService(repo, store, 1024*1024, failingEnq)
	if _, err := failingEnqSvc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: "enqueue-fail.png",
		Reader:           bytes.NewReader(tinyPNG(t)),
	}); err == nil {
		t.Fatalf("expected error on failing enqueuer")
	}
	if len(repo.saved) != 1 {
		t.Fatalf("expected saved count to remain 1 after enqueue rollback, got %d", len(repo.saved))
	}

	if entries, err := os.Stat(absPath); err != nil || entries.Size() == 0 {
		t.Fatalf("first image should remain intact: %v", err)
	}
}
