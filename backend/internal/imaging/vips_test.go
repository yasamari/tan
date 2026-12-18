package imaging_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestInspect_SupportedFormats(t *testing.T) {
	proc := imaging.NewVipsProcessor(nil)
	const wantW, wantH = 7, 5

	cases := []struct {
		name string
		data []byte
	}{
		{name: "png", data: testutil.EncodePNG(t, wantW, wantH)},
		{name: "jpeg", data: testutil.EncodeJPEG(t, wantW, wantH)},
		{name: "gif", data: testutil.EncodeGIF(t, wantW, wantH)},
		{name: "webp", data: testutil.EncodeWebP(t, wantW, wantH)},
		{name: "avif", data: testutil.EncodeAVIF(t, wantW, wantH)},
		{name: "bmp", data: testutil.EncodeBMP(t, wantW, wantH)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta, err := proc.Inspect(bytes.NewReader(tc.data))
			require.NoError(t, err)
			assert.Equal(t, wantW, meta.Width)
			assert.Equal(t, wantH, meta.Height)
		})
	}
}

func TestInspect_CorruptedImages(t *testing.T) {
	proc := imaging.NewVipsProcessor(nil)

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
			_, err := proc.Inspect(bytes.NewReader(tc.data))
			require.ErrorIs(t, err, imaging.ErrInvalidImage)
		})
	}
}

func TestGenerateWebPVariant(t *testing.T) {
	proc := imaging.NewVipsProcessor(nil)

	// Large 2400x1200 image should downscale to 400x200 (thumbnail) and 1600x800 (preview).
	largeData := testutil.EncodePNG(t, 2400, 1200)

	specs := imaging.DefaultVariantSpecs()
	wantDims := map[imaging.VariantKind][2]int{
		imaging.VariantKindThumbnail: {400, 200},
		imaging.VariantKindPreview:   {1600, 800},
	}

	for _, spec := range specs {
		var out bytes.Buffer
		meta, err := proc.GenerateWebPVariant(bytes.NewReader(largeData), &out, spec)
		require.NoError(t, err)

		want := wantDims[spec.Kind]
		assert.Equal(t, want[0], meta.Width)
		assert.Equal(t, want[1], meta.Height)

		data := out.Bytes()
		head := data
		if len(head) > 512 {
			head = head[:512]
		}
		mime, _, ok := imaging.DetectImage(head)
		assert.True(t, ok)
		assert.Equal(t, "image/webp", mime)
	}

	// Small 120x80 image must never be upscaled.
	smallData := testutil.EncodePNG(t, 120, 80)
	var smallOut bytes.Buffer
	smallMeta, err := proc.GenerateWebPVariant(bytes.NewReader(smallData), &smallOut, specs[0])
	require.NoError(t, err)
	assert.Equal(t, 120, smallMeta.Width)
	assert.Equal(t, 80, smallMeta.Height)
}
