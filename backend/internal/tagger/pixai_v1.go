package tagger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/gomlx/go-huggingface/hub"
	"github.com/samber/do/v2"
	ort "github.com/yalue/onnxruntime_go"

	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/imaging"
)

const (
	pixaiV1InputName        = "pixel_values"
	pixaiV1OutputLogitsName = "logits"
	pixaiV1OutputEmbedName  = "embedding"
	pixaiV1FileConfig       = "config.json"
	pixaiV1FilePreprocessor = "preprocessor_config.json"
	pixaiV1FileONNX         = "model.onnx"
)

var (
	_ Tagger                 = (*PixAIV1Tagger)(nil)
	_ do.ShutdownerWithError = (*PixAIV1Tagger)(nil)
)

// PixAIV1Tagger downloads PixAI Tagger v1.0 ONNX assets via go-huggingface and executes
// hardware-accelerated inference via onnxruntime_go.
type PixAIV1Tagger struct {
	cfg    config.Config
	logger *slog.Logger

	initMu     sync.Mutex
	loaded     bool
	metadata   *PixAIV1Metadata
	thresholds []float32
	session    *ort.DynamicAdvancedSession
}

// NewPixAIV1Tagger constructs a lazily-initialized PixAIV1Tagger.
func NewPixAIV1Tagger(cfg config.Config, logger *slog.Logger) *PixAIV1Tagger {
	if logger == nil {
		logger = slog.Default()
	}
	return &PixAIV1Tagger{
		cfg:    cfg,
		logger: logger,
	}
}

// ModelID returns the configured Hugging Face model ID (or local directory path).
func (t *PixAIV1Tagger) ModelID() string {
	if strings.TrimSpace(t.cfg.TaggerModelID) != "" {
		return t.cfg.TaggerModelID
	}
	if strings.TrimSpace(t.cfg.TaggerModelDir) != "" {
		return filepath.Base(t.cfg.TaggerModelDir)
	}
	return config.DefaultTaggerModelID
}

// TagImage preprocesses imagePath, runs ONNX inference, and returns filtered tags and normalized embedding.
func (t *PixAIV1Tagger) TagImage(ctx context.Context, imagePath string) (*Result, error) {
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

	inputData, err := PreprocessPixAIV1Image(imagePath, meta.ImageSize)
	if err != nil {
		return nil, fmt.Errorf("preprocess image %q: %w", imagePath, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	inputShape := ort.NewShape(1, 3, int64(meta.ImageSize), int64(meta.ImageSize))
	inputTensor, err := ort.NewTensor(inputShape, inputData)
	if err != nil {
		return nil, fmt.Errorf("create input tensor: %w", err)
	}
	defer func() { _ = inputTensor.Destroy() }()

	logitsTensor, err := ort.NewEmptyTensor[float32](ort.NewShape(1, int64(len(meta.Tags))))
	if err != nil {
		return nil, fmt.Errorf("create logits output tensor: %w", err)
	}
	defer func() { _ = logitsTensor.Destroy() }()

	embedTensor, err := ort.NewEmptyTensor[float32](ort.NewShape(1, int64(meta.EmbedDim)))
	if err != nil {
		return nil, fmt.Errorf("create embedding output tensor: %w", err)
	}
	defer func() { _ = embedTensor.Destroy() }()

	if err := session.Run(
		[]ort.Value{inputTensor},
		[]ort.Value{logitsTensor, embedTensor},
	); err != nil {
		return nil, fmt.Errorf("onnx inference: %w", err)
	}

	tags, embedding, err := meta.DecodeOutputs(logitsTensor.GetData(), embedTensor.GetData(), thresholds)
	if err != nil {
		return nil, fmt.Errorf("decode tagger outputs: %w", err)
	}

	return &Result{
		ModelID:   t.ModelID(),
		Tags:      tags,
		Embedding: embedding,
	}, nil
}

// Shutdown destroys the ONNX Runtime session and releases the runtime environment if initialized by this process.
func (t *PixAIV1Tagger) Shutdown() error {
	t.initMu.Lock()
	var errs []error
	if t.session != nil {
		if err := t.session.Destroy(); err != nil {
			errs = append(errs, err)
		}
		t.session = nil
	}
	t.loaded = false
	t.initMu.Unlock()

	if err := releaseORTEnvironment(); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

func (t *PixAIV1Tagger) ensureLoaded(ctx context.Context) error {
	t.initMu.Lock()
	defer t.initMu.Unlock()

	if t.loaded && t.session != nil {
		return nil
	}

	imaging.Startup(t.logger)

	configPath, preprocessorPath, modelPath, err := t.resolveModelFiles(ctx)
	if err != nil {
		return fmt.Errorf("fetch model files: %w", err)
	}

	meta, err := LoadPixAIV1Metadata(configPath, preprocessorPath)
	if err != nil {
		return fmt.Errorf("load model metadata: %w", err)
	}

	thresholds, err := meta.BuildThresholds(ThresholdOverrides{
		General:   t.cfg.TaggerThresholdGeneral,
		Character: t.cfg.TaggerThresholdCharacter,
		Copyright: t.cfg.TaggerThresholdCopyright,
		Style:     t.cfg.TaggerThresholdStyle,
		Meta:      t.cfg.TaggerThresholdMeta,
		Rating:    t.cfg.TaggerThresholdRating,
	})
	if err != nil {
		return fmt.Errorf("build thresholds: %w", err)
	}

	if err := ensureORTEnvironment(t.cfg.ONNXRuntimeLibPath); err != nil {
		return fmt.Errorf("initialize onnxruntime: %w", err)
	}

	session, provider, err := createORTSession(
		modelPath,
		[]string{pixaiV1InputName},
		[]string{pixaiV1OutputLogitsName, pixaiV1OutputEmbedName},
		t.cfg,
		t.logger,
	)
	if err != nil {
		return err
	}

	t.metadata = meta
	t.thresholds = thresholds
	t.session = session
	t.loaded = true

	t.logger.Info(
		"loaded PixAI v1 tagger session",
		"model_id", t.ModelID(),
		"provider", provider,
		"image_size", meta.ImageSize,
		"num_tags", len(meta.Tags),
		"embed_dim", meta.EmbedDim,
	)
	return nil
}

func (t *PixAIV1Tagger) resolveModelFiles(ctx context.Context) (configPath, preprocessorPath, modelPath string, err error) {
	var repo *hub.Repo
	if localDir := strings.TrimSpace(t.cfg.TaggerModelDir); localDir != "" {
		repo = hub.NewLocal(localDir)
	} else {
		repo = hub.New(t.cfg.TaggerModelID).
			WithProgressBar(false)
		if rev := strings.TrimSpace(t.cfg.TaggerModelRevision); rev != "" {
			repo = repo.WithRevision(rev)
		}
		if cacheDir := strings.TrimSpace(t.cfg.ModelCacheDir); cacheDir != "" {
			if err := os.MkdirAll(cacheDir, 0o750); err != nil {
				return "", "", "", fmt.Errorf("create model cache dir %q: %w", cacheDir, err)
			}
			repo = repo.WithCacheDir(cacheDir)
		}
		if token := strings.TrimSpace(t.cfg.HFToken); token != "" {
			repo = repo.WithAuth(token)
		}
	}

	paths, err := repo.DownloadFilesCtx(ctx, pixaiV1FileConfig, pixaiV1FilePreprocessor, pixaiV1FileONNX)
	if err != nil {
		return "", "", "", err
	}
	if len(paths) != 3 {
		return "", "", "", fmt.Errorf("expected 3 downloaded model files, got %d", len(paths))
	}
	return paths[0], paths[1], paths[2], nil
}
