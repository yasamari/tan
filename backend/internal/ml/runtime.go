package ml

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/samber/do/v2"
	ort "github.com/yalue/onnxruntime_go"

	"github.com/yasamari/tan/backend/internal/config"
)

const openVINOCacheSubdir = "openvino-cache"

var _ do.ShutdownerWithError = (*Runtime)(nil)

// Runtime owns the process-wide ONNX Runtime environment and creates sessions
// configured with shared execution provider and threading settings.
type Runtime struct {
	cfg    config.ONNXConfig
	logger *slog.Logger

	envMu            sync.Mutex
	envInitializedBy bool
}

// NewRuntime constructs a lazily-initialized ONNX Runtime manager.
func NewRuntime(cfg config.ONNXConfig, logger *slog.Logger) *Runtime {
	if logger == nil {
		logger = slog.Default()
	}
	return &Runtime{
		cfg:    cfg,
		logger: logger,
	}
}

// EnsureEnvironment initializes the process-global ONNX Runtime environment once.
func (r *Runtime) EnsureEnvironment() error {
	r.envMu.Lock()
	defer r.envMu.Unlock()

	if ort.IsInitialized() {
		return nil
	}
	if trimmed := strings.TrimSpace(r.cfg.ONNXRuntimeLibPath); trimmed != "" {
		ort.SetSharedLibraryPath(trimmed)
	}
	if err := ort.InitializeEnvironment(); err != nil {
		return err
	}
	r.envInitializedBy = true
	return nil
}

// Shutdown destroys the process-global ONNX Runtime environment if initialized by this Runtime.
func (r *Runtime) Shutdown() error {
	r.envMu.Lock()
	defer r.envMu.Unlock()

	if !r.envInitializedBy {
		return nil
	}
	r.envInitializedBy = false
	return ort.DestroyEnvironment()
}

// NewSession creates a lazily-loaded, OS-thread-pinned ONNX Runtime session
// sharing this Runtime's execution provider, thread counts, and idle timeout.
func (r *Runtime) NewSession(modelPath string, inputNames, outputNames []string) (*Session, error) {
	if err := r.EnsureEnvironment(); err != nil {
		return nil, fmt.Errorf("initialize onnxruntime: %w", err)
	}
	return newSession(modelPath, inputNames, outputNames, r.cfg, r.logger), nil
}

func createORTSession(
	modelPath string,
	inputNames, outputNames []string,
	cfg config.ONNXConfig,
	logger *slog.Logger,
) (*ort.DynamicAdvancedSession, string, error) {
	if logger == nil {
		logger = slog.Default()
	}

	mode := strings.ToLower(strings.TrimSpace(cfg.ExecutionProvider))
	if mode == "" {
		mode = config.ExecutionProviderAuto
	}

	var candidates []string
	switch mode {
	case config.ExecutionProviderAuto:
		candidates = []string{
			config.ExecutionProviderCUDA,
			config.ExecutionProviderOpenVINO,
			config.ExecutionProviderCPU,
		}
	case config.ExecutionProviderCUDA, config.ExecutionProviderOpenVINO, config.ExecutionProviderCPU:
		candidates = []string{mode}
	default:
		return nil, "", fmt.Errorf("unsupported execution provider %q", mode)
	}

	var errs []error
	for _, provider := range candidates {
		sess, err := tryCreateORTSessionForProvider(modelPath, inputNames, outputNames, cfg, provider)
		if err == nil {
			return sess, provider, nil
		}
		if mode == config.ExecutionProviderAuto && provider != config.ExecutionProviderCPU {
			logger.Warn("onnxruntime execution provider unavailable, trying fallback", "provider", provider, "error", err)
		}
		errs = append(errs, fmt.Errorf("%s: %w", provider, err))
	}
	return nil, "", fmt.Errorf("create onnxruntime session: %w", errors.Join(errs...))
}

func tryCreateORTSessionForProvider(
	modelPath string,
	inputNames, outputNames []string,
	cfg config.ONNXConfig,
	provider string,
) (*ort.DynamicAdvancedSession, error) {
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("create session options: %w", err)
	}
	defer func() { _ = opts.Destroy() }()

	if cfg.IntraOpThreads > 0 {
		if err := opts.SetIntraOpNumThreads(cfg.IntraOpThreads); err != nil {
			return nil, fmt.Errorf("set intra-op threads: %w", err)
		}
	}
	if cfg.InterOpThreads > 0 {
		if err := opts.SetInterOpNumThreads(cfg.InterOpThreads); err != nil {
			return nil, fmt.Errorf("set inter-op threads: %w", err)
		}
	}

	switch provider {
	case config.ExecutionProviderCUDA:
		cudaOpts, err := ort.NewCUDAProviderOptions()
		if err != nil {
			return nil, fmt.Errorf("create cuda provider options: %w", err)
		}
		defer func() { _ = cudaOpts.Destroy() }()

		if err := cudaOpts.Update(map[string]string{
			"device_id":             strconv.Itoa(cfg.CUDADeviceID),
			"arena_extend_strategy": "kSameAsRequested",
		}); err != nil {
			return nil, fmt.Errorf("configure cuda provider options: %w", err)
		}
		if err := opts.AppendExecutionProviderCUDA(cudaOpts); err != nil {
			return nil, fmt.Errorf("append cuda execution provider: %w", err)
		}

	case config.ExecutionProviderOpenVINO:
		ovOpts := map[string]string{}
		if deviceType := strings.TrimSpace(cfg.OpenVINODeviceType); deviceType != "" {
			ovOpts["device_type"] = deviceType
		}
		if cacheRoot := strings.TrimSpace(cfg.ModelCacheDir); cacheRoot != "" {
			ovCacheDir := filepath.Join(cacheRoot, openVINOCacheSubdir)
			if err := os.MkdirAll(ovCacheDir, 0o750); err != nil {
				return nil, fmt.Errorf("create openvino cache dir %q: %w", ovCacheDir, err)
			}
			ovOpts["cache_dir"] = ovCacheDir
		}
		if err := opts.AppendExecutionProviderOpenVINO(ovOpts); err != nil {
			return nil, fmt.Errorf("append openvino execution provider: %w", err)
		}

	case config.ExecutionProviderCPU:
		// Default CPU provider requires no additional provider append.
	}

	sess, err := ort.NewDynamicAdvancedSession(
		modelPath,
		inputNames,
		outputNames,
		opts,
	)
	if err != nil {
		return nil, fmt.Errorf("create dynamic onnx session: %w", err)
	}
	return sess, nil
}
