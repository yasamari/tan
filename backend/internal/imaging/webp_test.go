package imaging_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestDecodeWebP(t *testing.T) {
	img, err := imaging.DecodeWebP(bytes.NewReader(testutil.EncodeWebP(t, 12, 8)))
	require.NoError(t, err)
	assert.Equal(t, 12, img.Bounds().Dx())
	assert.Equal(t, 8, img.Bounds().Dy())

	// Non-WebP input should fail with ErrInvalidImage.
	_, err = imaging.DecodeWebP(bytes.NewReader(testutil.EncodePNG(t, 12, 8)))
	require.ErrorIs(t, err, imaging.ErrInvalidImage)
}
