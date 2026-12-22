package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"io"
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

// CurrentVariantSpecVersion is bumped whenever default variant dimensions, quality, or codec change,
// allowing RunScopeMissing bulk jobs to regenerate only outdated derivatives.
const CurrentVariantSpecVersion = 1

// VariantSpec defines target bounding dimensions, WebP quality, and spec version for a derived image variant.
type VariantSpec struct {
	Kind        VariantKind
	SpecVersion int
	MaxWidth    int
	MaxHeight   int
	Quality     int
}

// Processor abstracts uploaded image metadata extraction and WebP derivative generation.
type Processor interface {
	Inspect(r io.Reader) (*Metadata, error)
	GenerateWebPVariant(r io.Reader, w io.Writer, spec VariantSpec) (*Metadata, error)
}

// VipsProcessor implements Processor using libvips.
type VipsProcessor struct{}

var _ Processor = (*VipsProcessor)(nil)

// NewVipsProcessor initializes libvips once and returns a VipsProcessor.
func NewVipsProcessor(logger *slog.Logger) *VipsProcessor {
	Startup(logger)
	return &VipsProcessor{}
}

// Inspect opens an image from r with libvips and extracts its display-oriented dimensions.
func (p *VipsProcessor) Inspect(r io.Reader) (*Metadata, error) {
	return Inspect(r)
}

// GenerateWebPVariant resizes the image from r down to fit within spec.MaxWidth x spec.MaxHeight and writes WebP to w.
func (p *VipsProcessor) GenerateWebPVariant(r io.Reader, w io.Writer, spec VariantSpec) (*Metadata, error) {
	return GenerateWebPVariant(r, w, spec)
}

// DefaultVariantSpecs returns the standard thumbnail and preview variant specifications.
func DefaultVariantSpecs() []VariantSpec {
	return []VariantSpec{
		{
			Kind:        VariantKindThumbnail,
			SpecVersion: CurrentVariantSpecVersion,
			MaxWidth:    400,
			MaxHeight:   400,
			Quality:     80,
		},
		{
			Kind:        VariantKindPreview,
			SpecVersion: CurrentVariantSpecVersion,
			MaxWidth:    1600,
			MaxHeight:   1600,
			Quality:     85,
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

// seekableReadCloser keeps io.Seeker available to libvips without taking ownership of the reader.
type seekableReadCloser struct {
	io.ReadSeeker
}

func (seekableReadCloser) Close() error {
	return nil
}

// newVipsSource wraps r so libvips can stream it without closing the caller's reader.
func newVipsSource(r io.Reader) *vips.Source {
	if rs, ok := r.(io.ReadSeeker); ok {
		return vips.NewSource(seekableReadCloser{ReadSeeker: rs})
	}
	return vips.NewSource(io.NopCloser(r))
}

// Inspect opens an image from r with libvips and extracts its display-oriented dimensions.
func Inspect(r io.Reader) (*Metadata, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: image reader is nil", ErrInvalidImage)
	}
	src := newVipsSource(r)
	defer src.Close()

	img, err := vips.NewImageFromSource(src, &vips.LoadOptions{
		FailOn: vips.FailOnError,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	defer img.Close()

	if err := src.Err(); err != nil {
		return nil, fmt.Errorf("%w: read image: %w", ErrInvalidImage, err)
	}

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

// GenerateWebPVariant resizes the image from r down to fit within spec.MaxWidth x spec.MaxHeight
// (never upscaling, preserving aspect ratio and EXIF orientation) and writes WebP data to w.
func GenerateWebPVariant(r io.Reader, w io.Writer, spec VariantSpec) (*Metadata, error) {
	if spec.MaxWidth <= 0 || spec.MaxHeight <= 0 {
		return nil, fmt.Errorf("invalid variant dimensions %dx%d", spec.MaxWidth, spec.MaxHeight)
	}
	if r == nil {
		return nil, fmt.Errorf("%w: image reader is nil", ErrInvalidImage)
	}
	if w == nil {
		return nil, errors.New("variant writer must not be nil")
	}
	quality := spec.Quality
	if quality <= 0 || quality > 100 {
		quality = 80
	}

	src := newVipsSource(r)
	defer src.Close()

	img, err := vips.NewThumbnailSource(src, spec.MaxWidth, &vips.ThumbnailSourceOptions{
		Height: spec.MaxHeight,
		Size:   vips.SizeDown,
		Crop:   vips.InterestingNone,
		FailOn: vips.FailOnError,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	defer img.Close()

	width, height := img.Width(), img.Height()
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("%w: invalid variant dimensions %dx%d", ErrInvalidImage, width, height)
	}

	effort := 4
	keep := vips.KeepIcc
	data, err := img.WebpsaveBuffer(&vips.WebpsaveBufferOptions{
		Q:              &quality,
		Effort:         &effort,
		SmartSubsample: true,
		Keep:           &keep,
	})
	if err != nil {
		return nil, fmt.Errorf("encode webp variant: %w", err)
	}
	if err := src.Err(); err != nil {
		return nil, fmt.Errorf("%w: read image: %w", ErrInvalidImage, err)
	}
	if _, err := io.Copy(w, bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("write webp variant: %w", err)
	}

	return &Metadata{
		Width:  width,
		Height: height,
	}, nil
}
