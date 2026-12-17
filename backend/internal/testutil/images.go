package testutil

import (
	"testing"

	"github.com/cshum/vipsgen/v2/vips"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/imaging"
)

func makeSRGB(t *testing.T, w, h int) *vips.Image {
	t.Helper()
	imaging.Startup(nil)

	raw, err := vips.NewBlack(w, h, &vips.BlackOptions{Bands: 3})
	require.NoError(t, err)
	defer raw.Close()

	img, err := raw.Copy(&vips.CopyOptions{
		Interpretation: vips.InterpretationSrgb,
	})
	require.NoError(t, err)
	return img
}

// EncodePNG creates an in-memory sRGB PNG image for tests.
func EncodePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()

	data, err := img.PngsaveBuffer(nil)
	require.NoError(t, err)
	return data
}

// EncodeJPEG creates an in-memory sRGB JPEG image for tests.
func EncodeJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()

	data, err := img.JpegsaveBuffer(nil)
	require.NoError(t, err)
	return data
}

// EncodeGIF creates an in-memory sRGB GIF image for tests.
func EncodeGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()

	data, err := img.GifsaveBuffer(nil)
	require.NoError(t, err)
	return data
}

// EncodeWebP creates an in-memory sRGB WebP image for tests.
func EncodeWebP(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()

	data, err := img.WebpsaveBuffer(nil)
	require.NoError(t, err)
	return data
}

// EncodeAVIF creates an in-memory sRGB AVIF image for tests.
func EncodeAVIF(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()

	data, err := img.HeifsaveBuffer(&vips.HeifsaveBufferOptions{
		Compression: vips.HeifCompressionAv1,
		Bitdepth:    8,
		Q:           50,
	})
	require.NoError(t, err)
	return data
}

// EncodeBMP creates an in-memory sRGB BMP image for tests.
func EncodeBMP(t *testing.T, w, h int) []byte {
	t.Helper()
	img := makeSRGB(t, w, h)
	defer img.Close()

	data, err := img.MagicksaveBuffer(&vips.MagicksaveBufferOptions{
		Format: "BMP",
	})
	require.NoError(t, err)
	return data
}

// ConvertToLosslessWebP converts srcPath to a lossless WebP file at dstPath for tests.
func ConvertToLosslessWebP(t *testing.T, srcPath, dstPath string) {
	t.Helper()
	imaging.Startup(nil)

	vimg, err := vips.NewImageFromFile(srcPath, nil)
	require.NoError(t, err)
	defer vimg.Close()

	require.NoError(t, vimg.Webpsave(dstPath, &vips.WebpsaveOptions{Lossless: true}))
}
