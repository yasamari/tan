package imaging_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestDetectImage_SupportedFormats(t *testing.T) {
	cases := []struct {
		name     string
		data     []byte
		wantMIME string
		wantExt  string
	}{
		{name: "png", data: testutil.EncodePNG(t, 7, 5), wantMIME: "image/png", wantExt: ".png"},
		{name: "jpeg", data: testutil.EncodeJPEG(t, 7, 5), wantMIME: "image/jpeg", wantExt: ".jpg"},
		{name: "gif", data: testutil.EncodeGIF(t, 7, 5), wantMIME: "image/gif", wantExt: ".gif"},
		{name: "webp", data: testutil.EncodeWebP(t, 7, 5), wantMIME: "image/webp", wantExt: ".webp"},
		{name: "avif", data: testutil.EncodeAVIF(t, 7, 5), wantMIME: "image/avif", wantExt: ".avif"},
		{name: "bmp", data: testutil.EncodeBMP(t, 7, 5), wantMIME: "image/bmp", wantExt: ".bmp"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			head := tc.data
			if len(head) > 512 {
				head = head[:512]
			}
			mime, ext, ok := imaging.DetectImage(head)
			require.True(t, ok, "DetectImage failed for %s (len=%d)", tc.name, len(head))
			assert.Equal(t, tc.wantMIME, mime)
			assert.Equal(t, tc.wantExt, ext)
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
			mime, ext, ok := imaging.DetectImage(tc.data)
			assert.False(t, ok, "unexpected accept: mime=%q ext=%q", mime, ext)
			assert.Empty(t, mime)
			assert.Empty(t, ext)
		})
	}
}
