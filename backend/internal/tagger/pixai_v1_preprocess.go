package tagger

import (
	"fmt"
	"math"
	"strings"

	"github.com/cshum/vipsgen/v2/vips"
)

// PreprocessPixAIV1Image decodes imagePath, composites transparency onto white, preserves aspect ratio
// with bilinear resizing and zero-padding (black before normalization) to outputSize x outputSize,
// and emits a CHW float32 tensor normalized with mean=0.5, std=0.5 matching PixAI Tagger v1.0.
func PreprocessPixAIV1Image(imagePath string, outputSize int) ([]float32, error) {
	if strings.TrimSpace(imagePath) == "" {
		return nil, fmt.Errorf("image path must not be empty")
	}
	if outputSize <= 0 {
		return nil, fmt.Errorf("output size must be positive: %d", outputSize)
	}

	img, err := vips.NewImageFromFile(imagePath, &vips.LoadOptions{
		FailOn: vips.FailOnError,
	})
	if err != nil {
		return nil, fmt.Errorf("load image %q: %w", imagePath, err)
	}
	defer img.Close()

	if err := img.Autorot(nil); err != nil {
		return nil, fmt.Errorf("autorot image %q: %w", imagePath, err)
	}
	if err := img.Colourspace(vips.InterpretationSrgb, nil); err != nil {
		return nil, fmt.Errorf("convert image %q to sRGB: %w", imagePath, err)
	}
	if img.HasAlpha() {
		if err := img.Flatten(&vips.FlattenOptions{
			Background: []float64{255, 255, 255},
			MaxAlpha:   vips.Ptr(255.0),
		}); err != nil {
			return nil, fmt.Errorf("flatten alpha on %q: %w", imagePath, err)
		}
	}
	if img.Bands() > 3 {
		if err := img.ExtractBand(0, &vips.ExtractBandOptions{N: 3}); err != nil {
			return nil, fmt.Errorf("extract RGB bands from %q: %w", imagePath, err)
		}
	}
	if img.BandFormat() != vips.BandFormatUchar {
		if err := img.Cast(vips.BandFormatUchar, nil); err != nil {
			return nil, fmt.Errorf("cast image %q to uint8: %w", imagePath, err)
		}
	}

	h, w := img.Height(), img.Width()
	if h <= 0 || w <= 0 {
		return nil, fmt.Errorf("invalid image dimensions %dx%d", w, h)
	}

	if h != outputSize || w != outputSize {
		r := math.Min(float64(outputSize)/float64(h), float64(outputSize)/float64(w))
		newH := max(1, min(outputSize, int(float64(h)*r)))
		newW := max(1, min(outputSize, int(float64(w)*r)))

		scaleX := float64(newW) / float64(w)
		scaleY := float64(newH) / float64(h)
		if err := img.Resize(scaleX, &vips.ResizeOptions{
			Kernel: vips.Ptr(vips.KernelLinear),
			Vscale: scaleY,
		}); err != nil {
			return nil, fmt.Errorf("resize image %q: %w", imagePath, err)
		}

		curW, curH := img.Width(), img.Height()
		if curW > outputSize || curH > outputSize {
			cropW := min(curW, outputSize)
			cropH := min(curH, outputSize)
			if err := img.ExtractArea(0, 0, cropW, cropH); err != nil {
				return nil, fmt.Errorf("clamp resized image %q: %w", imagePath, err)
			}
			curW, curH = img.Width(), img.Height()
		}

		if curW != outputSize || curH != outputSize {
			left := (outputSize - curW) / 2
			top := (outputSize - curH) / 2
			bg := make([]float64, img.Bands())
			if err := img.Embed(left, top, outputSize, outputSize, &vips.EmbedOptions{
				Extend:     vips.ExtendBackground,
				Background: bg,
			}); err != nil {
				return nil, fmt.Errorf("pad image %q: %w", imagePath, err)
			}
		}
	}

	if img.Width() != outputSize || img.Height() != outputSize {
		return nil, fmt.Errorf("preprocessed image size mismatch: got %dx%d, want %dx%d", img.Width(), img.Height(), outputSize, outputSize)
	}

	bands := img.Bands()
	if bands != 1 && bands != 3 {
		return nil, fmt.Errorf("unexpected band count %d after RGB normalization", bands)
	}

	rawPixels, err := img.WriteToMemory()
	if err != nil {
		return nil, fmt.Errorf("export preprocessed pixels: %w", err)
	}

	pixelCount := outputSize * outputSize
	expectedBytes := pixelCount * bands
	if len(rawPixels) != expectedBytes {
		return nil, fmt.Errorf("unexpected pixel buffer size %d (expected %d)", len(rawPixels), expectedBytes)
	}

	// Normalize uint8 [0..255] via (x/255 - 0.5) / 0.5 == (x / 127.5) - 1.0 in CHW layout.
	chw := make([]float32, 3*pixelCount)
	planeG := pixelCount
	planeB := 2 * pixelCount

	const invHalfScale = float32(1.0 / 127.5)
	if bands == 3 {
		for i := 0; i < pixelCount; i++ {
			off := i * 3
			chw[i] = float32(rawPixels[off])*invHalfScale - 1.0
			chw[planeG+i] = float32(rawPixels[off+1])*invHalfScale - 1.0
			chw[planeB+i] = float32(rawPixels[off+2])*invHalfScale - 1.0
		}
	} else {
		for i := 0; i < pixelCount; i++ {
			v := float32(rawPixels[i])*invHalfScale - 1.0
			chw[i] = v
			chw[planeG+i] = v
			chw[planeB+i] = v
		}
	}

	return chw, nil
}
