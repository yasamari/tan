package tagger

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"

	ort "github.com/yalue/onnxruntime_go"

	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/ml"
)

const (
	pixaiV1InputName        = "pixel_values"
	pixaiV1OutputLogitsName = "logits"
	pixaiV1OutputEmbedName  = "embedding"
	pixaiV1FileConfig       = "config.json"
	pixaiV1FilePreprocessor = "preprocessor_config.json"
	pixaiV1FileONNX         = "model.onnx"
	pixaiV1ExpectedEmbedDim = 1024
)

var _ Tagger = (*PixAIV1Tagger)(nil)

// PixAIV1ModelConfig specifies the Hugging Face model coordinates and threshold
// overrides for a single PixAIV1Tagger instance.
type PixAIV1ModelConfig struct {
	ModelID       string
	ModelRevision string
	ModelFile     string
	Thresholds    ThresholdOverrides
}

// PixAIV1Tagger implements PixAI Tagger v1.0 specific asset loading, preprocessing,
// postprocessing, and inference on top of the shared ml.Runtime and ml.HubClient.
type PixAIV1Tagger struct {
	runtime  *ml.Runtime
	hub      *ml.HubClient
	modelCfg PixAIV1ModelConfig
	logger   *slog.Logger

	initMu     sync.Mutex
	loaded     bool
	metadata   *PixAIV1Metadata
	thresholds []float32
	session    *ml.Session
}

// NewPixAIV1Tagger constructs a lazily-initialized PixAIV1Tagger for a fixed model configuration.
func NewPixAIV1Tagger(runtime *ml.Runtime, hub *ml.HubClient, modelCfg PixAIV1ModelConfig, logger *slog.Logger) *PixAIV1Tagger {
	if logger == nil {
		logger = slog.Default()
	}
	return &PixAIV1Tagger{
		runtime:  runtime,
		hub:      hub,
		modelCfg: modelCfg,
		logger:   logger,
	}
}

// ModelID returns the Hugging Face model ID configured for this tagger instance.
func (t *PixAIV1Tagger) ModelID() string {
	return strings.TrimSpace(t.modelCfg.ModelID)
}

// UpdateThresholds rebuilds the per-tag threshold vector in place without reloading the model.
func (t *PixAIV1Tagger) UpdateThresholds(overrides ThresholdOverrides) error {
	t.initMu.Lock()
	defer t.initMu.Unlock()

	t.modelCfg.Thresholds = overrides
	if !t.loaded || t.metadata == nil {
		return nil
	}
	thresholds, err := t.metadata.BuildThresholds(overrides)
	if err != nil {
		return fmt.Errorf("build thresholds: %w", err)
	}
	t.thresholds = thresholds
	return nil
}

// TagImage preprocesses the image stream, runs ONNX inference, and returns filtered tags and normalized embedding.
func (t *PixAIV1Tagger) TagImage(ctx context.Context, r io.Reader) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := t.ensureLoaded(ctx); err != nil {
		return nil, err
	}

	t.initMu.Lock()
	meta := t.metadata
	thresholds := t.thresholds
	session := t.session
	t.initMu.Unlock()

	if meta == nil || session == nil {
		return nil, errors.New("tagger session is not initialized")
	}

	inputData, err := PreprocessPixAIV1Image(r, meta.ImageSize)
	if err != nil {
		return nil, fmt.Errorf("preprocess image: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	outputs, err := session.RunFloat(
		ctx,
		[]ml.FloatInput{
			{
				Name:  pixaiV1InputName,
				Shape: ort.NewShape(1, 3, int64(meta.ImageSize), int64(meta.ImageSize)),
				Data:  inputData,
			},
		},
		[]ml.FloatOutput{
			{
				Name:  pixaiV1OutputLogitsName,
				Shape: ort.NewShape(1, int64(len(meta.Tags))),
			},
			{
				Name:  pixaiV1OutputEmbedName,
				Shape: ort.NewShape(1, int64(meta.EmbedDim)),
			},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("onnx inference: %w", err)
	}

	tags, embedding, err := meta.DecodeOutputs(outputs[0], outputs[1], thresholds)
	if err != nil {
		return nil, fmt.Errorf("decode tagger outputs: %w", err)
	}

	return &Result{
		ModelID:   t.ModelID(),
		Tags:      tags,
		Embedding: embedding,
	}, nil
}

// Shutdown destroys this tagger's ONNX session.
// The process-wide ONNX Runtime environment is owned by ml.Runtime.
func (t *PixAIV1Tagger) Shutdown() error {
	t.initMu.Lock()
	session := t.session
	t.session = nil
	t.loaded = false
	t.initMu.Unlock()

	if session != nil {
		return session.Shutdown()
	}
	return nil
}

func (t *PixAIV1Tagger) ensureLoaded(ctx context.Context) error {
	t.initMu.Lock()
	defer t.initMu.Unlock()

	if t.loaded && t.session != nil {
		return nil
	}
	if t.runtime == nil {
		return errors.New("onnx runtime is not configured")
	}
	if t.hub == nil {
		return errors.New("huggingface hub client is not configured")
	}

	imaging.Startup(t.logger)

	modelFile := strings.TrimSpace(t.modelCfg.ModelFile)
	if modelFile == "" {
		modelFile = pixaiV1FileONNX
	}

	paths, err := t.hub.DownloadFiles(
		ctx,
		ml.ModelRef{
			RepoID:   t.modelCfg.ModelID,
			Revision: t.modelCfg.ModelRevision,
		},
		pixaiV1FileConfig,
		pixaiV1FilePreprocessor,
		modelFile,
	)
	if err != nil {
		return fmt.Errorf("fetch model files: %w", err)
	}

	meta, err := LoadPixAIV1Metadata(paths[0], paths[1])
	if err != nil {
		return fmt.Errorf("load model metadata: %w", err)
	}
	if meta.EmbedDim != pixaiV1ExpectedEmbedDim {
		return fmt.Errorf("unsupported model embed_dim %d (expected %d)", meta.EmbedDim, pixaiV1ExpectedEmbedDim)
	}

	thresholds, err := meta.BuildThresholds(t.modelCfg.Thresholds)
	if err != nil {
		return fmt.Errorf("build thresholds: %w", err)
	}

	session, err := t.runtime.NewSession(
		paths[2],
		[]string{pixaiV1InputName},
		[]string{pixaiV1OutputLogitsName, pixaiV1OutputEmbedName},
	)
	if err != nil {
		return fmt.Errorf("create onnx session: %w", err)
	}

	t.metadata = meta
	t.thresholds = thresholds
	t.session = session
	t.loaded = true

	t.logger.Info(
		"loaded PixAI v1 tagger metadata",
		"model_id", t.ModelID(),
		"revision", t.modelCfg.ModelRevision,
		"model_file", modelFile,
		"image_size", meta.ImageSize,
		"num_tags", len(meta.Tags),
		"embed_dim", meta.EmbedDim,
	)
	return nil
}
