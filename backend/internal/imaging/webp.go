package imaging

import (
	"fmt"
	"image"
	"os"

	"golang.org/x/image/webp"
)

// DecodeWebPFile decodes a WebP file into a standard Go image.Image without libvips.
func DecodeWebPFile(filePath string) (image.Image, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open webp %q: %w", filePath, err)
	}
	defer func() { _ = f.Close() }()

	img, err := webp.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, fmt.Errorf("%w: invalid dimensions %dx%d", ErrInvalidImage, bounds.Dx(), bounds.Dy())
	}
	return img, nil
}
