package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cshum/vipsgen/v2/vips"
	"github.com/google/uuid"
)

func makeSRGB(t *testing.T, w, h int) *vips.Image {
	t.Helper()
	raw, err := vips.NewBlack(w, h, &vips.BlackOptions{Bands: 3})
	if err != nil {
		t.Fatalf("vips.NewBlack: %v", err)
	}
	defer raw.Close()

	img, err := raw.Copy(&vips.CopyOptions{
		Interpretation: vips.InterpretationSrgb,
	})
	if err != nil {
		t.Fatalf("vips.Copy: %v", err)
	}
	return img
}

func encodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()
	data, err := img.PngsaveBuffer(nil)
	if err != nil {
		t.Fatalf("PngsaveBuffer: %v", err)
	}
	return data
}

func encodeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()
	data, err := img.JpegsaveBuffer(nil)
	if err != nil {
		t.Fatalf("JpegsaveBuffer: %v", err)
	}
	return data
}

func encodeGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()
	data, err := img.GifsaveBuffer(nil)
	if err != nil {
		t.Fatalf("GifsaveBuffer: %v", err)
	}
	return data
}

func encodeWebP(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()
	data, err := img.WebpsaveBuffer(nil)
	if err != nil {
		t.Fatalf("WebpsaveBuffer: %v", err)
	}
	return data
}

func encodeAVIF(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()
	data, err := img.HeifsaveBuffer(&vips.HeifsaveBufferOptions{
		Compression: vips.HeifCompressionAv1,
		Bitdepth:    8,
		Q:           50,
	})
	if err != nil {
		t.Fatalf("HeifsaveBuffer: %v", err)
	}
	return data
}

func encodeBMP(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()
	data, err := img.MagicksaveBuffer(&vips.MagicksaveBufferOptions{
		Format: "BMP",
	})
	if err != nil {
		t.Fatalf("MagicksaveBuffer: %v", err)
	}
	return data
}

func TestLocalStorage_SaveOriginalFormats(t *testing.T) {
	store, err := NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}

	cases := []struct {
		name     string
		data     []byte
		wantMIME string
		wantExt  string
		wantW    int
		wantH    int
	}{
		{name: "png", data: encodePNG(t, 4, 3), wantMIME: "image/png", wantExt: ".png", wantW: 4, wantH: 3},
		{name: "jpeg", data: encodeJPEG(t, 5, 2), wantMIME: "image/jpeg", wantExt: ".jpg", wantW: 5, wantH: 2},
		{name: "gif", data: encodeGIF(t, 6, 4), wantMIME: "image/gif", wantExt: ".gif", wantW: 6, wantH: 4},
		{name: "webp", data: encodeWebP(t, 3, 2), wantMIME: "image/webp", wantExt: ".webp", wantW: 3, wantH: 2},
		{name: "avif", data: encodeAVIF(t, 8, 6), wantMIME: "image/avif", wantExt: ".avif", wantW: 8, wantH: 6},
		{name: "bmp", data: encodeBMP(t, 7, 5), wantMIME: "image/bmp", wantExt: ".bmp", wantW: 7, wantH: 5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id, err := uuid.NewV7()
			if err != nil {
				t.Fatalf("uuid.NewV7: %v", err)
			}
			stored, err := store.SaveOriginal(id, bytes.NewReader(tc.data), 1024*1024)
			if err != nil {
				t.Fatalf("SaveOriginal: %v", err)
			}

			if stored.MimeType != tc.wantMIME {
				t.Errorf("MimeType = %q, want %q", stored.MimeType, tc.wantMIME)
			}
			if !strings.HasSuffix(stored.RelativePath, tc.wantExt) {
				t.Errorf("RelativePath = %q, want suffix %q", stored.RelativePath, tc.wantExt)
			}
			if stored.SizeBytes != int64(len(tc.data)) {
				t.Errorf("SizeBytes = %d, want %d", stored.SizeBytes, len(tc.data))
			}

			sum := sha256.Sum256(tc.data)
			wantSHA := hex.EncodeToString(sum[:])
			if stored.SHA256 != wantSHA {
				t.Errorf("SHA256 = %q, want %q", stored.SHA256, wantSHA)
			}

			if stored.Width == nil || *stored.Width != tc.wantW {
				t.Errorf("Width = %v, want %d", stored.Width, tc.wantW)
			}
			if stored.Height == nil || *stored.Height != tc.wantH {
				t.Errorf("Height = %v, want %d", stored.Height, tc.wantH)
			}

			absPath, err := store.ResolvePath(stored.RelativePath)
			if err != nil {
				t.Fatalf("ResolvePath: %v", err)
			}
			diskBytes, err := os.ReadFile(absPath)
			if err != nil {
				t.Fatalf("ReadFile: %v", err)
			}
			if !bytes.Equal(diskBytes, tc.data) {
				t.Fatalf("disk content mismatch")
			}
		})
	}
}

func TestLocalStorage_RejectionsAndTraversal(t *testing.T) {
	baseDir := t.TempDir()
	store, err := NewLocalStorage(baseDir)
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}

	id, _ := uuid.NewV7()

	if _, err := store.SaveOriginal(id, bytes.NewReader(nil), 1024); !errors.Is(err, ErrEmptyFile) {
		t.Fatalf("empty file err = %v, want ErrEmptyFile", err)
	}

	if _, err := store.SaveOriginal(id, strings.NewReader("<html><body>not an image</body></html>"), 1024); !errors.Is(err, ErrUnsupportedMediaType) {
		t.Fatalf("html file err = %v, want ErrUnsupportedMediaType", err)
	}

	if _, err := store.SaveOriginal(id, strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 1024); !errors.Is(err, ErrUnsupportedMediaType) {
		t.Fatalf("svg file err = %v, want ErrUnsupportedMediaType", err)
	}

	pngBytes := encodePNG(t, 2, 2)
	if _, err := store.SaveOriginal(id, bytes.NewReader(pngBytes), int64(len(pngBytes)-1)); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("oversized png err = %v, want ErrFileTooLarge", err)
	}

	corruptPNG := []byte("\x89PNG\r\n\x1a\ncorrupted-png-payload")
	if _, err := store.SaveOriginal(id, bytes.NewReader(corruptPNG), 1024); !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("corrupt png err = %v, want ErrInvalidImage", err)
	}

	// Ensure no leftover temp files remain after errors
	tmpEntries, err := os.ReadDir(filepath.Join(baseDir, "originals", ".tmp"))
	if err != nil {
		t.Fatalf("ReadDir .tmp: %v", err)
	}
	if len(tmpEntries) != 0 {
		t.Fatalf("expected 0 temp files, found %d", len(tmpEntries))
	}

	// Path traversal checks
	for _, bad := range []string{"", "/etc/passwd", "../secret", "originals/../../etc/passwd"} {
		if _, err := store.ResolvePath(bad); !errors.Is(err, ErrInvalidStoragePath) {
			t.Errorf("ResolvePath(%q) err = %v, want ErrInvalidStoragePath", bad, err)
		}
		if err := store.Delete(bad); !errors.Is(err, ErrInvalidStoragePath) {
			t.Errorf("Delete(%q) err = %v, want ErrInvalidStoragePath", bad, err)
		}
	}
}

func TestLocalStorage_SaveVariant(t *testing.T) {
	baseDir := t.TempDir()
	store, err := NewLocalStorage(baseDir)
	if err != nil {
		t.Fatalf("NewLocalStorage: %v", err)
	}

	id, _ := uuid.NewV7()
	sha := strings.Repeat("ab", 32)
	payload1 := []byte("webp-variant-v1")
	payload2 := []byte("webp-variant-v2-updated")

	rel1, size1, err := store.SaveVariant("thumbnail", sha, id, ".webp", func(tmpPath string) error {
		return os.WriteFile(tmpPath, payload1, 0o640)
	})
	if err != nil {
		t.Fatalf("SaveVariant(1): %v", err)
	}
	if size1 != int64(len(payload1)) {
		t.Errorf("size1 = %d, want %d", size1, len(payload1))
	}
	wantRel := "variants/thumbnail/ab/ab/" + id.String() + ".webp"
	if rel1 != wantRel {
		t.Errorf("rel1 = %q, want %q", rel1, wantRel)
	}

	// Idempotent overwrite on retry
	rel2, size2, err := store.SaveVariant("thumbnail", sha, id, ".webp", func(tmpPath string) error {
		return os.WriteFile(tmpPath, payload2, 0o640)
	})
	if err != nil {
		t.Fatalf("SaveVariant(2): %v", err)
	}
	if rel2 != rel1 || size2 != int64(len(payload2)) {
		t.Errorf("unexpected overwrite result: rel=%q size=%d", rel2, size2)
	}
	absPath, err := store.ResolvePath(rel2)
	if err != nil {
		t.Fatalf("ResolvePath: %v", err)
	}
	diskData, err := os.ReadFile(absPath)
	if err != nil || !bytes.Equal(diskData, payload2) {
		t.Fatalf("disk data mismatch err=%v", err)
	}

	// Callback error cleans up temp file and leaves existing target intact
	if _, _, err := store.SaveVariant("thumbnail", sha, id, ".webp", func(tmpPath string) error {
		_ = os.WriteFile(tmpPath, []byte("partial"), 0o640)
		return errors.New("encode failed")
	}); err == nil {
		t.Fatal("expected error from failing writeFn")
	}
	tmpEntries, err := os.ReadDir(filepath.Join(baseDir, "variants", ".tmp"))
	if err != nil {
		t.Fatalf("ReadDir variants/.tmp: %v", err)
	}
	if len(tmpEntries) != 0 {
		t.Fatalf("expected 0 leftover temp files, got %d", len(tmpEntries))
	}
	diskAfterErr, err := os.ReadFile(absPath)
	if err != nil || !bytes.Equal(diskAfterErr, payload2) {
		t.Fatalf("existing variant file corrupted on failed write: err=%v", err)
	}
}
