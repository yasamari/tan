package tagger

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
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

type inferRequest struct {
	inputs  []ort.Value
	outputs []ort.Value
	done    chan error
}

type sessionInitResult struct {
	provider string
	err      error
}

// PixAIV1Tagger downloads PixAI Tagger v1.0 ONNX assets via go-huggingface and executes
// hardware-accelerated inference via onnxruntime_go on a dedicated OS-thread-locked worker.
type PixAIV1Tagger struct {
	cfg    config.TaggerConfig
	logger *slog.Logger

	initMu     sync.Mutex
	loaded     bool
	metadata   *PixAIV1Metadata
	thresholds []float32
	workerDone chan struct{}
	destroyErr error

	// inferMu guards sending on inferCh against concurrent Shutdown closing it.
	inferMu sync.RWMutex
	inferCh chan inferRequest
}

// NewPixAIV1Tagger constructs a lazily-initialized PixAIV1Tagger.
func NewPixAIV1Tagger(cfg config.TaggerConfig, logger *slog.Logger) *PixAIV1Tagger {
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
	if strings.TrimSpace(t.cfg.ModelID) != "" {
		return t.cfg.ModelID
	}
	if strings.TrimSpace(t.cfg.ModelDir) != "" {
		return filepath.Base(t.cfg.ModelDir)
	}
	return config.DefaultTaggerModelID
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
	loaded := t.loaded
	t.initMu.Unlock()

	if !loaded || meta == nil {
		return nil, errors.New("tagger session is not initialized")
	}

	inputData, err := PreprocessPixAIV1Image(r, meta.ImageSize)
	if err != nil {
		return nil, fmt.Errorf("preprocess image: %w", err)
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

	if err := t.runInference(ctx, inferRequest{
		inputs:  []ort.Value{inputTensor},
		outputs: []ort.Value{logitsTensor, embedTensor},
		done:    make(chan error, 1),
	}); err != nil {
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

func (t *PixAIV1Tagger) runInference(ctx context.Context, req inferRequest) error {
	t.inferMu.RLock()
	if t.inferCh == nil {
		t.inferMu.RUnlock()
		return errors.New("tagger session is not initialized")
	}
	select {
	case t.inferCh <- req:
		t.inferMu.RUnlock()
	case <-ctx.Done():
		t.inferMu.RUnlock()
		return ctx.Err()
	}
	return <-req.done
}

// Shutdown destroys the ONNX Runtime session and releases the runtime environment if initialized by this process.
func (t *PixAIV1Tagger) Shutdown() error {
	t.initMu.Lock()
	t.inferMu.Lock()
	inferCh := t.inferCh
	t.inferCh = nil
	if inferCh != nil {
		close(inferCh)
	}
	t.inferMu.Unlock()

	workerDone := t.workerDone
	t.workerDone = nil
	t.loaded = false
	t.initMu.Unlock()

	var errs []error
	if workerDone != nil {
		<-workerDone
		t.initMu.Lock()
		if t.destroyErr != nil {
			errs = append(errs, t.destroyErr)
			t.destroyErr = nil
		}
		t.initMu.Unlock()
	}

	if err := releaseORTEnvironment(); err != nil {
		errs = append(errs, err)
	}

	return errors.Join(errs...)
}

func (t *PixAIV1Tagger) ensureLoaded(ctx context.Context) error {
	t.initMu.Lock()
	defer t.initMu.Unlock()

	if t.loaded && t.workerDone != nil {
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
		General:   t.cfg.ThresholdGeneral,
		Character: t.cfg.ThresholdCharacter,
		Copyright: t.cfg.ThresholdCopyright,
		Style:     t.cfg.ThresholdStyle,
		Meta:      t.cfg.ThresholdMeta,
		Rating:    t.cfg.ThresholdRating,
	})
	if err != nil {
		return fmt.Errorf("build thresholds: %w", err)
	}

	if err := ensureORTEnvironment(t.cfg.ONNXRuntimeLibPath); err != nil {
		return fmt.Errorf("initialize onnxruntime: %w", err)
	}

	// ONNX Runtime's CUDA execution provider caches handles (cudaStream, cuDNN, cuBLAS)
	// and workspace memory per OS thread. Pin session creation, inference, and destruction
	// to a single OS thread so goroutine scheduling cannot multiply VRAM allocations.
	inferCh := make(chan inferRequest)
	workerDone := make(chan struct{})
	initCh := make(chan sessionInitResult, 1)

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(workerDone)

		session, provider, err := createORTSession(
			modelPath,
			[]string{pixaiV1InputName},
			[]string{pixaiV1OutputLogitsName, pixaiV1OutputEmbedName},
			t.cfg,
			t.logger,
		)
		initCh <- sessionInitResult{provider: provider, err: err}
		if err != nil {
			return
		}

		for req := range inferCh {
			req.done <- session.Run(req.inputs, req.outputs)
		}
		if err := session.Destroy(); err != nil {
			t.destroyErr = err
		}
	}()

	initRes := <-initCh
	if initRes.err != nil {
		<-workerDone
		return initRes.err
	}

	t.metadata = meta
	t.thresholds = thresholds
	t.destroyErr = nil
	t.workerDone = workerDone
	t.inferMu.Lock()
	t.inferCh = inferCh
	t.inferMu.Unlock()
	t.loaded = true

	t.logger.Info(
		"loaded PixAI v1 tagger session",
		"model_id", t.ModelID(),
		"provider", initRes.provider,
		"image_size", meta.ImageSize,
		"num_tags", len(meta.Tags),
		"embed_dim", meta.EmbedDim,
	)
	return nil
}

func (t *PixAIV1Tagger) resolveModelFiles(ctx context.Context) (configPath, preprocessorPath, modelPath string, err error) {
	var repo *hub.Repo
	if localDir := strings.TrimSpace(t.cfg.ModelDir); localDir != "" {
		repo = hub.NewLocal(localDir)
	} else {
		repo = hub.New(t.cfg.ModelID).
			WithProgressBar(false)
		if rev := strings.TrimSpace(t.cfg.ModelRevision); rev != "" {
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

	modelFile := strings.TrimSpace(t.cfg.ModelFile)
	if modelFile == "" {
		modelFile = pixaiV1FileONNX
	}

	paths, err := repo.DownloadFilesCtx(ctx, pixaiV1FileConfig, pixaiV1FilePreprocessor, modelFile)
	if err != nil {
		return "", "", "", err
	}
	if len(paths) != 3 {
		return "", "", "", fmt.Errorf("expected 3 downloaded model files, got %d", len(paths))
	}
	return paths[0], paths[1], paths[2], nil
}
