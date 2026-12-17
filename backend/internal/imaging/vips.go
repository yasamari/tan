package imaging

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/cshum/vipsgen/v2/vips"
)

// ErrInvalidImage indicates that uploaded image bytes could not be decoded or validated by libvips.
var ErrInvalidImage = errors.New("invalid or corrupted image")

var (
	vipsStartupOnce sync.Once
	vipsStarted     atomic.Bool
)

// Metadata holds decoded image properties extracted via libvips.
type Metadata struct {
	Width  int
	Height int
}

// VariantSpec defines target bounding dimensions and WebP quality for a derived image variant.
type VariantSpec struct {
	Kind      string
	MaxWidth  int
	MaxHeight int
	Quality   int
}

// Processor abstracts uploaded image metadata extraction and WebP derivative generation.
type Processor interface {
	InspectFile(filePath string) (*Metadata, error)
	GenerateWebPVariant(srcPath, dstPath string, spec VariantSpec) (*Metadata, error)
}

// VipsProcessor implements Processor using libvips.
type VipsProcessor struct{}

var _ Processor = (*VipsProcessor)(nil)

// NewVipsProcessor initializes libvips once and returns a VipsProcessor.
func NewVipsProcessor(logger *slog.Logger) *VipsProcessor {
	Startup(logger)
	return &VipsProcessor{}
}

// InspectFile opens an image file with libvips and extracts its display-oriented dimensions.
func (p *VipsProcessor) InspectFile(filePath string) (*Metadata, error) {
	return InspectFile(filePath)
}

// GenerateWebPVariant resizes srcPath down to fit within spec.MaxWidth x spec.MaxHeight and writes WebP to dstPath.
func (p *VipsProcessor) GenerateWebPVariant(srcPath, dstPath string, spec VariantSpec) (*Metadata, error) {
	return GenerateWebPVariant(srcPath, dstPath, spec)
}

// DefaultVariantSpecs returns the standard thumbnail and preview variant specifications.
func DefaultVariantSpecs() []VariantSpec {
	return []VariantSpec{
		{
			Kind:      "thumbnail",
			MaxWidth:  400,
			MaxHeight: 400,
			Quality:   80,
		},
		{
			Kind:      "preview",
			MaxWidth:  1600,
			MaxHeight: 1600,
			Quality:   85,
		},
	}
}

// Startup initializes libvips once for the current process and bridges warnings/errors to logger.
func Startup(logger *slog.Logger) {
	vipsStartupOnce.Do(func() {
		if logger != nil {
			vips.SetLogging(func(domain string, level vips.LogLevel, message string) {
				switch level {
				case vips.LogLevelError, vips.LogLevelCritical:
					logger.Error("libvips", "domain", domain, "message", message)
				case vips.LogLevelWarning:
					logger.Warn("libvips", "domain", domain, "message", message)
				default:
					logger.Debug("libvips", "domain", domain, "message", message)
				}
			}, vips.LogLevelWarning)
		}
		vips.Startup(nil)
		vipsStarted.Store(true)
	})
}

// Shutdown tears down libvips if it was started. Shutdown is permanent for the process lifetime,
// so callers should only invoke it right before process exit.
func Shutdown() {
	if vipsStarted.Swap(false) {
		vips.Shutdown()
	}
}

// InspectFile opens an image file with libvips and extracts its display-oriented dimensions.
func InspectFile(filePath string) (*Metadata, error) {
	img, err := vips.NewImageFromFile(filePath, &vips.LoadOptions{
		FailOn: vips.FailOnError,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	defer img.Close()

	w, h := img.Width(), img.Height()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("%w: invalid dimensions %dx%d", ErrInvalidImage, w, h)
	}

	// EXIF orientations 5-8 swap visual width and height.
	if orient := img.Orientation(); orient >= 5 && orient <= 8 {
		w, h = h, w
	}

	return &Metadata{
		Width:  w,
		Height: h,
	}, nil
}

// GenerateWebPVariant resizes srcPath down to fit within spec.MaxWidth x spec.MaxHeight
// (never upscaling, preserving aspect ratio and EXIF orientation) and writes a WebP file to dstPath.
func GenerateWebPVariant(srcPath, dstPath string, spec VariantSpec) (*Metadata, error) {
	if spec.MaxWidth <= 0 || spec.MaxHeight <= 0 {
		return nil, fmt.Errorf("invalid variant dimensions %dx%d", spec.MaxWidth, spec.MaxHeight)
	}
	quality := spec.Quality
	if quality <= 0 || quality > 100 {
		quality = 80
	}

	img, err := vips.NewThumbnail(srcPath, spec.MaxWidth, &vips.ThumbnailOptions{
		Height: spec.MaxHeight,
		Size:   vips.SizeDown,
		Crop:   vips.InterestingNone,
		FailOn: vips.FailOnError,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	defer img.Close()

	w, h := img.Width(), img.Height()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("%w: invalid variant dimensions %dx%d", ErrInvalidImage, w, h)
	}

	effort := 4
	keep := vips.KeepIcc
	if err := img.Webpsave(dstPath, &vips.WebpsaveOptions{
		Q:              &quality,
		Effort:         &effort,
		SmartSubsample: true,
		Keep:           &keep,
	}); err != nil {
		return nil, fmt.Errorf("encode webp variant: %w", err)
	}

	return &Metadata{
		Width:  w,
		Height: h,
	}, nil
}
