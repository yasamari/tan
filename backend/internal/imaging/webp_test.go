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

func TestDecodeWebPFile(t *testing.T) {
	tmpDir := t.TempDir()

	webpPath := filepath.Join(tmpDir, "valid.webp")
	require.NoError(t, os.WriteFile(webpPath, testutil.EncodeWebP(t, 12, 8), 0o600))

	img, err := imaging.DecodeWebPFile(webpPath)
	require.NoError(t, err)
	assert.Equal(t, 12, img.Bounds().Dx())
	assert.Equal(t, 8, img.Bounds().Dy())

	// Non-WebP input should fail with ErrInvalidImage.
	pngPath := filepath.Join(tmpDir, "not-webp.png")
	require.NoError(t, os.WriteFile(pngPath, testutil.EncodePNG(t, 12, 8), 0o600))

	_, err = imaging.DecodeWebPFile(pngPath)
	require.ErrorIs(t, err, imaging.ErrInvalidImage)
}
