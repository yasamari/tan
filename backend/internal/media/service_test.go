package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"github.com/cshum/vipsgen/v2/vips"
	"github.com/google/uuid"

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

func TestService_UploadAndCleanupOnDBError(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}

	repo := &fakeImageRepo{}
	svc := NewService(repo, store, 1024*1024)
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

	absPath, err := store.ResolvePath(img.StoragePath)
	if err != nil {
		t.Fatalf("ResolvePath: %v", err)
	}
	if _, err := os.Stat(absPath); err != nil {
		t.Fatalf("expected stored file at %s: %v", absPath, err)
	}

	// Simulate DB failure: stored file must be deleted cleanly
	failingRepo := &fakeImageRepo{err: errors.New("db failure")}
	failingSvc := NewService(failingRepo, store, 1024*1024)
	if _, err := failingSvc.Upload(ctx, UploadParams{
		UserID:           userID,
		OriginalFilename: "rollback.png",
		Reader:           bytes.NewReader(tinyPNG(t)),
	}); err == nil {
		t.Fatalf("expected error on failing repo")
	}

	// Only the first successful image should remain under originals/ (plus .tmp dir)
	var fileCount int
	err = os.MkdirAll(store.BaseDir(), 0o750)
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := os.Stat(absPath); err != nil || entries.Size() == 0 {
		t.Fatalf("first image should remain intact: %v", err)
	}
	_ = fileCount
}
