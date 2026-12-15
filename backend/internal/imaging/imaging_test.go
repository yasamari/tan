package imaging

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/cshum/vipsgen/v2/vips"
)

func makeTestSRGB(t *testing.T, w, h int) *vips.Image {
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

func encodeAllFormats(t *testing.T, w, h int) []struct {
	name     string
	data     []byte
	wantMIME string
	wantExt  string
} {
	t.Helper()
	img := makeTestSRGB(t, w, h)
	defer img.Close()

	pngBytes, err := img.PngsaveBuffer(nil)
	if err != nil {
		t.Fatalf("PngsaveBuffer: %v", err)
	}
	jpgBytes, err := img.JpegsaveBuffer(nil)
	if err != nil {
		t.Fatalf("JpegsaveBuffer: %v", err)
	}
	gifBytes, err := img.GifsaveBuffer(nil)
	if err != nil {
		t.Fatalf("GifsaveBuffer: %v", err)
	}
	webpBytes, err := img.WebpsaveBuffer(nil)
	if err != nil {
		t.Fatalf("WebpsaveBuffer: %v", err)
	}
	avifBytes, err := img.HeifsaveBuffer(&vips.HeifsaveBufferOptions{
		Compression: vips.HeifCompressionAv1,
		Bitdepth:    8,
		Q:           50,
	})
	if err != nil {
		t.Fatalf("HeifsaveBuffer(AVIF): %v", err)
	}
	bmpBytes, err := img.MagicksaveBuffer(&vips.MagicksaveBufferOptions{
		Format: "BMP",
	})
	if err != nil {
		t.Fatalf("MagicksaveBuffer(BMP): %v", err)
	}

	return []struct {
		name     string
		data     []byte
		wantMIME string
		wantExt  string
	}{
		{name: "png", data: pngBytes, wantMIME: "image/png", wantExt: ".png"},
		{name: "jpeg", data: jpgBytes, wantMIME: "image/jpeg", wantExt: ".jpg"},
		{name: "gif", data: gifBytes, wantMIME: "image/gif", wantExt: ".gif"},
		{name: "webp", data: webpBytes, wantMIME: "image/webp", wantExt: ".webp"},
		{name: "avif", data: avifBytes, wantMIME: "image/avif", wantExt: ".avif"},
		{name: "bmp", data: bmpBytes, wantMIME: "image/bmp", wantExt: ".bmp"},
	}
}

func TestDetectImageAndInspectFile_SupportedFormats(t *testing.T) {
	Startup(nil)

	const wantW, wantH = 7, 5
	formats := encodeAllFormats(t, wantW, wantH)
	tmpDir := t.TempDir()

	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			head := tc.data
			if len(head) > 512 {
				head = head[:512]
			}
			mime, ext, ok := DetectImage(head)
			if !ok {
				t.Fatalf("DetectImage failed for %s (len=%d)", tc.name, len(head))
			}
			if mime != tc.wantMIME {
				t.Errorf("mime = %q, want %q", mime, tc.wantMIME)
			}
			if ext != tc.wantExt {
				t.Errorf("ext = %q, want %q", ext, tc.wantExt)
			}

			filePath := filepath.Join(tmpDir, tc.name+tc.wantExt)
			if err := os.WriteFile(filePath, tc.data, 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}

			meta, err := InspectFile(filePath)
			if err != nil {
				t.Fatalf("InspectFile: %v", err)
			}
			if meta.Width != wantW || meta.Height != wantH {
				t.Errorf("dimensions = %dx%d, want %dx%d", meta.Width, meta.Height, wantW, wantH)
			}
		})
	}
}

func TestDetectImage_Rejections(t *testing.T) {
	cases := []struct {
		name string
		data []byte
	}{
		{name: "empty", data: nil},
		{name: "html", data: []byte("<!doctype html><html><body>hi</body></html>")},
		{name: "svg", data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)},
		{name: "plain_text", data: []byte("just some text")},
		{name: "pdf_not_allowlisted", data: []byte("%PDF-1.7\n1 0 obj\n")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if mime, ext, ok := DetectImage(tc.data); ok {
				t.Fatalf("DetectImage unexpectedly accepted %s: mime=%q ext=%q", tc.name, mime, ext)
			}
		})
	}
}

func TestInspectFile_CorruptedImages(t *testing.T) {
	Startup(nil)
	tmpDir := t.TempDir()

	corruptCases := []struct {
		name string
		data []byte
	}{
		{
			name: "corrupt_png",
			data: []byte("\x89PNG\r\n\x1a\ncorrupted-png-payload"),
		},
		{
			name: "corrupt_avif",
			data: []byte{
				0, 0, 0, 24, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f',
				0, 0, 0, 0, 'a', 'v', 'i', 'f', 'm', 'i', 'f', '1',
				'g', 'a', 'r', 'b', 'a', 'g', 'e',
			},
		},
	}

	for _, tc := range corruptCases {
		t.Run(tc.name, func(t *testing.T) {
			filePath := filepath.Join(tmpDir, tc.name)
			if err := os.WriteFile(filePath, tc.data, 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			if _, err := InspectFile(filePath); !errors.Is(err, ErrInvalidImage) {
				t.Fatalf("InspectFile err = %v, want ErrInvalidImage", err)
			}
		})
	}
}
