package imaging

import (
	"fmt"
	"image"
	"io"

	"golang.org/x/image/webp"
)

// DecodeWebP decodes WebP data from r into a standard Go image.Image without libvips.
func DecodeWebP(r io.Reader) (image.Image, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: image reader is nil", ErrInvalidImage)
	}
	img, err := webp.Decode(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, fmt.Errorf("%w: invalid dimensions %dx%d", ErrInvalidImage, bounds.Dx(), bounds.Dy())
	}
	return img, nil
}
