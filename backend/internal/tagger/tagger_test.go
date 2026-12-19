package tagger

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	ort "github.com/yalue/onnxruntime_go"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestLoadModelMetadataAndDecodeOutputs(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.json")
	ppPath := filepath.Join(dir, "preprocessor_config.json")

	configJSON := `{
		"img_size": 1008,
		"embed_dim": 4,
		"num_classes": 6,
		"tags": ["1girl", "hatsune_miku", "touhou", "bkub", "highres", "rating:g"],
		"tags_split": [
			["general", 1],
			["character", 1],
			["copyright", 1],
			["style", 1],
			["meta", 1],
			["rating", 1]
		],
		"category_best_threshold": {
			"general": 0.17,
			"character": 0.27,
			"copyright": 0.24,
			"style": 0.15,
			"meta": 0.17,
			"rating": 0.41
		},
		"tags_best_threshold": null
	}`
	ppJSON := `{"size": 1008}`

	require.NoError(t, os.WriteFile(configPath, []byte(configJSON), 0o644))
	require.NoError(t, os.WriteFile(ppPath, []byte(ppJSON), 0o644))

	meta, err := LoadPixAIV1Metadata(configPath, ppPath)
	require.NoError(t, err)
	assert.Equal(t, 1008, meta.ImageSize)
	assert.Equal(t, 4, meta.EmbedDim)
	assert.Len(t, meta.Tags, 6)

	thresholds, err := meta.BuildThresholds(ThresholdOverrides{})
	require.NoError(t, err)
	assert.InDeltaSlice(t, []float32{0.17, 0.27, 0.24, 0.15, 0.17, 0.41}, thresholds, 1e-6)

	overrideGen := 0.5
	thresholdsWithOverride, err := meta.BuildThresholds(ThresholdOverrides{General: &overrideGen})
	require.NoError(t, err)
	assert.InDelta(t, 0.5, thresholdsWithOverride[0], 1e-6)
	assert.InDelta(t, 0.27, thresholdsWithOverride[1], 1e-6)

	// logit(p) = ln(p / (1-p)):
	// index 0: 1.0 -> ~0.731 > 0.17 (hit)
	// index 1: exact boundary -> must NOT hit (strict >)
	// index 2: -2.0 -> ~0.119 <= 0.24 (miss)
	// index 3: 0.0 -> 0.5 > 0.15 (hit)
	// index 4: -3.0 -> ~0.047 <= 0.17 (miss)
	// index 5: 2.0 -> ~0.881 > 0.41 (hit)
	exactCharLogit := float32(math.Log(float64(thresholds[1]) / float64(1.0-thresholds[1])))
	logits := []float32{1.0, exactCharLogit, -2.0, 0.0, -3.0, 2.0}
	rawEmbed := []float32{3.0, 4.0, 0.0, 0.0}

	tags, normEmbed, err := meta.DecodeOutputs(logits, rawEmbed, thresholds)
	require.NoError(t, err)

	require.Len(t, tags, 3)
	assert.Equal(t, "rating:g", tags[0].Name)
	assert.Equal(t, db.TagCategoryRating, tags[0].Category)
	assert.Equal(t, "1girl", tags[1].Name)
	assert.Equal(t, db.TagCategoryGeneral, tags[1].Category)
	assert.Equal(t, "bkub", tags[2].Name)
	assert.Equal(t, db.TagCategoryStyle, tags[2].Category)

	assert.InDeltaSlice(t, []float32{0.6, 0.8, 0.0, 0.0}, normEmbed, 1e-6)

	// Non-finite embedding values must fail validation.
	_, _, err = meta.DecodeOutputs(logits, []float32{float32(math.NaN()), 1, 0, 0}, thresholds)
	require.Error(t, err)
}

func TestPreprocessImage_AlphaWhiteLetterboxBlackAndCHWOrder(t *testing.T) {
	const (
		srcW       = 400
		srcH       = 200
		outputSize = 1008
	)

	img := image.NewNRGBA(image.Rect(0, 0, srcW, srcH))
	for y := 0; y < srcH; y++ {
		for x := 0; x < srcW; x++ {
			if x < srcW/2 {
				// Left half fully transparent -> must composite over white (+1, +1, +1)
				img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 0})
			} else {
				// Right half pure red -> must map to R=+1, G=-1, B=-1
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
			}
		}
	}

	dir := t.TempDir()
	pngPath := filepath.Join(dir, "sample.png")
	f, err := os.Create(pngPath)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, img))
	require.NoError(t, f.Close())

	// Also test WebP (preview variant format) round-trip.
	webpPath := filepath.Join(dir, "preview.webp")
	testutil.ConvertToLosslessWebP(t, pngPath, webpPath)

	webpData, err := os.ReadFile(webpPath)
	require.NoError(t, err)
	tensor, err := PreprocessPixAIV1Image(bytes.NewReader(webpData), outputSize)
	require.NoError(t, err)

	planeSize := outputSize * outputSize
	require.Len(t, tensor, 3*planeSize)

	at := func(c, y, x int) float32 {
		return tensor[c*planeSize+y*outputSize+x]
	}

	// Top padding border (resized image is 1008x504 centered vertically: y in [252, 756)).
	assert.InDelta(t, -1.0, at(0, 10, 500), 1e-3)
	assert.InDelta(t, -1.0, at(1, 10, 500), 1e-3)
	assert.InDelta(t, -1.0, at(2, 10, 500), 1e-3)

	// Bottom padding border.
	assert.InDelta(t, -1.0, at(0, 990, 500), 1e-3)
	assert.InDelta(t, -1.0, at(1, 990, 500), 1e-3)
	assert.InDelta(t, -1.0, at(2, 990, 500), 1e-3)

	// Left side inside content -> transparent composited over white -> (+1, +1, +1).
	assert.InDelta(t, 1.0, at(0, 504, 100), 0.02)
	assert.InDelta(t, 1.0, at(1, 504, 100), 0.02)
	assert.InDelta(t, 1.0, at(2, 504, 100), 0.02)

	// Right side inside content -> solid red -> (+1, -1, -1).
	assert.InDelta(t, 1.0, at(0, 504, 900), 0.02)
	assert.InDelta(t, -1.0, at(1, 504, 900), 0.02)
	assert.InDelta(t, -1.0, at(2, 504, 900), 0.02)
}

func TestONNXRuntimeInitialization(t *testing.T) {
	libPath := os.Getenv("TAN_ONNXRUNTIME_LIB_PATH")
	if libPath == "" {
		t.Skip("TAN_ONNXRUNTIME_LIB_PATH is not set")
	}

	require.NoError(t, ensureORTEnvironment(libPath))
	t.Cleanup(func() {
		_ = releaseORTEnvironment()
	})

	opts, err := ort.NewSessionOptions()
	require.NoError(t, err)
	defer func() { _ = opts.Destroy() }()

	// Verify OpenVINO execution provider option binding works against the Nix onnxruntime library.
	err = opts.AppendExecutionProviderOpenVINO(map[string]string{
		"device_type": "CPU",
		"cache_dir":   t.TempDir(),
	})
	require.NoError(t, err)
}

func TestFloat16ConversionRoundTrip(t *testing.T) {
	values := []float32{
		0.0,
		-0.0,
		1.0,
		-1.0,
		0.5,
		-0.25,
		0.17,
		6.103515625e-5, // smallest normal fp16
		1.0e-5,         // subnormal fp16
		100.0,
		float32(math.Inf(1)),
		float32(math.Inf(-1)),
	}

	encoded := float32SliceToFloat16Bytes(values)
	decoded := float16BytesToFloat32Slice(encoded)
	require.Len(t, decoded, len(values))

	for i, want := range values {
		got := decoded[i]
		if math.IsInf(float64(want), 0) {
			assert.Equal(t, want, got)
		} else if want == 0 {
			assert.Equal(t, math.Signbit(float64(want)), math.Signbit(float64(got)))
			assert.Equal(t, float32(0), got)
		} else {
			assert.InDelta(t, want, got, math.Max(1e-3, math.Abs(float64(want))*1e-3))
		}
	}

	nanBytes := float32SliceToFloat16Bytes([]float32{float32(math.NaN())})
	nanOut := float16BytesToFloat32Slice(nanBytes)
	assert.True(t, math.IsNaN(float64(nanOut[0])))
}

type fakeORTSessionHandle struct {
	runs     *atomic.Int32
	destroys *atomic.Int32
}

func (f *fakeORTSessionHandle) Run(_, _ []ort.Value) error {
	f.runs.Add(1)
	return nil
}

func (f *fakeORTSessionHandle) Destroy() error {
	f.destroys.Add(1)
	return nil
}

func TestORTSessionIdleUnloadAndReload(t *testing.T) {
	var creates, runs, destroys atomic.Int32
	s := &ortSession{
		cfg: config.TaggerConfig{
			IdleTimeout: 30 * time.Millisecond,
		},
		logger: testLogger(),
		createSession: func() (ortSessionHandle, string, error) {
			creates.Add(1)
			return &fakeORTSessionHandle{runs: &runs, destroys: &destroys}, "fake", nil
		},
		inspectTypes: func(string, []string, []string) (ortIOTypes, error) {
			return ortIOTypes{
				inputs:  map[string]ort.TensorElementDataType{},
				outputs: map[string]ort.TensorElementDataType{},
			}, nil
		},
	}

	ctx := context.Background()
	_, err := s.ensureStarted()
	require.NoError(t, err)
	assert.Equal(t, int32(1), creates.Load())
	assert.Equal(t, int32(0), destroys.Load())

	require.NoError(t, s.runInference(ctx, ortInferRequest{done: make(chan error, 1)}))
	assert.Equal(t, int32(1), runs.Load())

	require.Eventually(t, func() bool {
		return destroys.Load() == 1
	}, time.Second, 5*time.Millisecond)

	// Next call reloads automatically.
	_, err = s.ensureStarted()
	require.NoError(t, err)
	assert.Equal(t, int32(2), creates.Load())
	require.NoError(t, s.runInference(ctx, ortInferRequest{done: make(chan error, 1)}))
	assert.Equal(t, int32(2), runs.Load())

	require.NoError(t, s.Shutdown())
	assert.Equal(t, int32(2), destroys.Load())

	_, err = s.ensureStarted()
	assert.ErrorIs(t, err, errORTSessionClosed)
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
