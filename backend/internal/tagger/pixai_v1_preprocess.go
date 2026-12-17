package tagger

import (
	"fmt"
	"image"
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"

	"github.com/yasamari/tan/backend/internal/imaging"
)

// PreprocessPixAIV1Image decodes imagePath into a standard Go image.Image, composites transparency onto white,
// preserves aspect ratio with bilinear resizing and zero-padding (black before normalization) to outputSize x outputSize,
// and emits a CHW float32 tensor normalized with mean=0.5, std=0.5 matching PixAI Tagger v1.0.
func PreprocessPixAIV1Image(imagePath string, outputSize int) ([]float32, error) {
	if strings.TrimSpace(imagePath) == "" {
		return nil, fmt.Errorf("image path must not be empty")
	}
	if outputSize <= 0 {
		return nil, fmt.Errorf("output size must be positive: %d", outputSize)
	}

	img, err := imaging.DecodeWebPFile(imagePath)
	if err != nil {
		return nil, fmt.Errorf("decode image %q: %w", imagePath, err)
	}

	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("invalid image dimensions %dx%d", w, h)
	}

	r := math.Min(float64(outputSize)/float64(h), float64(outputSize)/float64(w))
	newH := max(1, min(outputSize, int(float64(h)*r)))
	newW := max(1, min(outputSize, int(float64(w)*r)))
	left := (outputSize - newW) / 2
	top := (outputSize - newH) / 2

	canvas := image.NewRGBA(image.Rect(0, 0, outputSize, outputSize))
	dstRect := image.Rect(left, top, left+newW, top+newH)
	xdraw.Draw(canvas, dstRect, image.White, image.Point{}, xdraw.Src)
	xdraw.BiLinear.Scale(canvas, dstRect, img, bounds, xdraw.Over, nil)

	pixelCount := outputSize * outputSize
	chw := make([]float32, 3*pixelCount)
	planeG := pixelCount
	planeB := 2 * pixelCount
	pix := canvas.Pix

	// Normalize uint8 [0..255] via (x/255 - 0.5) / 0.5 == (x / 127.5) - 1.0 in CHW layout.
	const invHalfScale = float32(1.0 / 127.5)
	for i := 0; i < pixelCount; i++ {
		off := i * 4
		chw[i] = float32(pix[off])*invHalfScale - 1.0
		chw[planeG+i] = float32(pix[off+1])*invHalfScale - 1.0
		chw[planeB+i] = float32(pix[off+2])*invHalfScale - 1.0
	}

	return chw, nil
}
