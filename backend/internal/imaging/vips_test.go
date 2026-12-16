package imaging_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestInspectFile_SupportedFormats(t *testing.T) {
	proc := imaging.NewVipsProcessor(nil)
	const wantW, wantH = 7, 5
	tmpDir := t.TempDir()

	cases := []struct {
		name string
		ext  string
		data []byte
	}{
		{name: "png", ext: ".png", data: testutil.EncodePNG(t, wantW, wantH)},
		{name: "jpeg", ext: ".jpg", data: testutil.EncodeJPEG(t, wantW, wantH)},
		{name: "gif", ext: ".gif", data: testutil.EncodeGIF(t, wantW, wantH)},
		{name: "webp", ext: ".webp", data: testutil.EncodeWebP(t, wantW, wantH)},
		{name: "avif", ext: ".avif", data: testutil.EncodeAVIF(t, wantW, wantH)},
		{name: "bmp", ext: ".bmp", data: testutil.EncodeBMP(t, wantW, wantH)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			filePath := filepath.Join(tmpDir, tc.name+tc.ext)
			require.NoError(t, os.WriteFile(filePath, tc.data, 0o600))

			meta, err := proc.InspectFile(filePath)
			require.NoError(t, err)
			assert.Equal(t, wantW, meta.Width)
			assert.Equal(t, wantH, meta.Height)
		})
	}
}

func TestInspectFile_CorruptedImages(t *testing.T) {
	proc := imaging.NewVipsProcessor(nil)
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
			require.NoError(t, os.WriteFile(filePath, tc.data, 0o600))

			_, err := proc.InspectFile(filePath)
			require.ErrorIs(t, err, imaging.ErrInvalidImage)
		})
	}
}

func TestGenerateWebPVariant(t *testing.T) {
	proc := imaging.NewVipsProcessor(nil)
	tmpDir := t.TempDir()

	// Large 2400x1200 image should downscale to 400x200 (thumbnail) and 1600x800 (preview).
	largePath := filepath.Join(tmpDir, "large.png")
	require.NoError(t, os.WriteFile(largePath, testutil.EncodePNG(t, 2400, 1200), 0o600))

	specs := imaging.DefaultVariantSpecs()
	wantDims := map[string][2]int{
		"thumbnail": {400, 200},
		"preview":   {1600, 800},
	}

	for _, spec := range specs {
		dstPath := filepath.Join(tmpDir, "large-"+spec.Kind+".webp")
		meta, err := proc.GenerateWebPVariant(largePath, dstPath, spec)
		require.NoError(t, err)

		want := wantDims[spec.Kind]
		assert.Equal(t, want[0], meta.Width)
		assert.Equal(t, want[1], meta.Height)

		data, err := os.ReadFile(dstPath)
		require.NoError(t, err)
		head := data
		if len(head) > 512 {
			head = head[:512]
		}
		mime, _, ok := imaging.DetectImage(head)
		assert.True(t, ok)
		assert.Equal(t, "image/webp", mime)
	}

	// Small 120x80 image must never be upscaled.
	smallPath := filepath.Join(tmpDir, "small.png")
	require.NoError(t, os.WriteFile(smallPath, testutil.EncodePNG(t, 120, 80), 0o600))

	smallOut := filepath.Join(tmpDir, "small-thumb.webp")
	smallMeta, err := proc.GenerateWebPVariant(smallPath, smallOut, specs[0])
	require.NoError(t, err)
	assert.Equal(t, 120, smallMeta.Width)
	assert.Equal(t, 80, smallMeta.Height)
}
