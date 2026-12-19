package tagger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sync"
	"time"

	ort "github.com/yalue/onnxruntime_go"

	"github.com/yasamari/tan/backend/internal/config"
)

var (
	errORTSessionUnloaded = errors.New("onnxruntime session was unloaded")
	errORTSessionClosed   = errors.New("onnxruntime session is closed")
)

type ortFloatInput struct {
	name  string
	shape ort.Shape
	data  []float32
}

type ortFloatOutput struct {
	name  string
	shape ort.Shape
}

type ortInferRequest struct {
	inputs  []ort.Value
	outputs []ort.Value
	done    chan error
}

type ortInitResult struct {
	provider string
	err      error
}

type ortSessionHandle interface {
	Run(inputs, outputs []ort.Value) error
	Destroy() error
}

// ortSession manages a lazily-loaded ONNX Runtime session pinned to a single OS thread.
//
// ONNX Runtime's CUDA execution provider caches handles (cudaStream, cuDNN, cuBLAS) and
// workspace memory per OS thread. Running session creation, inference, and destruction on
// one thread locked via runtime.LockOSThread() keeps allocations bounded to a single set.
//
// When IdleTimeout > 0, the worker destroys the session and exits without unlocking its OS
// thread so the Go runtime terminates that thread and releases thread-local CUDA resources.
type ortSession struct {
	modelPath   string
	inputNames  []string
	outputNames []string
	cfg         config.TaggerConfig
	logger      *slog.Logger

	createSession func() (ortSessionHandle, string, error)
	inspectTypes  func(modelPath string, inputNames, outputNames []string) (ortIOTypes, error)

	initMu     sync.Mutex
	closed     bool
	loaded     bool
	ioTypes    ortIOTypes
	workerDone chan struct{}
	destroyErr error

	// inferMu guards sending on inferCh against concurrent idle unload or Shutdown closing it.
	inferMu sync.RWMutex
	inferCh chan ortInferRequest
}

type ortIOTypes struct {
	inputs  map[string]ort.TensorElementDataType
	outputs map[string]ort.TensorElementDataType
}

func newORTSession(
	modelPath string,
	inputNames, outputNames []string,
	cfg config.TaggerConfig,
	logger *slog.Logger,
) *ortSession {
	if logger == nil {
		logger = slog.Default()
	}
	return &ortSession{
		modelPath:   modelPath,
		inputNames:  append([]string(nil), inputNames...),
		outputNames: append([]string(nil), outputNames...),
		cfg:         cfg,
		logger:      logger,
		createSession: func() (ortSessionHandle, string, error) {
			return createORTSession(modelPath, inputNames, outputNames, cfg, logger)
		},
		inspectTypes: inspectORTIOTypes,
	}
}

// RunFloat executes inference, automatically loading the session on demand, converting
// float32/float16 tensors according to model metadata, and retrying once if an idle unload
// races with submission.
func (s *ortSession) RunFloat(ctx context.Context, inputs []ortFloatInput, outputs []ortFloatOutput) ([][]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	const maxAttempts = 2
	for attempt := range maxAttempts {
		ioTypes, err := s.ensureStarted()
		if err != nil {
			return nil, err
		}

		inValues := make([]ort.Value, len(inputs))
		outValues := make([]ort.Value, len(outputs))
		readers := make([]func() []float32, len(outputs))

		cleanup := func() {
			for _, v := range inValues {
				if v != nil {
					_ = v.Destroy()
				}
			}
			for _, v := range outValues {
				if v != nil {
					_ = v.Destroy()
				}
			}
		}

		for i, in := range inputs {
			dt, ok := ioTypes.inputs[in.name]
			if !ok {
				cleanup()
				return nil, fmt.Errorf("unknown input tensor %q", in.name)
			}
			v, err := newFloatInputTensor(in.shape, in.data, dt)
			if err != nil {
				cleanup()
				return nil, fmt.Errorf("create input tensor %q: %w", in.name, err)
			}
			inValues[i] = v
		}

		for i, out := range outputs {
			dt, ok := ioTypes.outputs[out.name]
			if !ok {
				cleanup()
				return nil, fmt.Errorf("unknown output tensor %q", out.name)
			}
			v, read, err := newFloatOutputTensor(out.shape, dt)
			if err != nil {
				cleanup()
				return nil, fmt.Errorf("create output tensor %q: %w", out.name, err)
			}
			outValues[i] = v
			readers[i] = read
		}

		err = s.runInference(ctx, ortInferRequest{
			inputs:  inValues,
			outputs: outValues,
			done:    make(chan error, 1),
		})
		if errors.Is(err, errORTSessionUnloaded) && attempt+1 < maxAttempts {
			cleanup()
			continue
		}
		if err != nil {
			cleanup()
			return nil, err
		}

		results := make([][]float32, len(outputs))
		for i, read := range readers {
			results[i] = read()
		}
		cleanup()
		return results, nil
	}

	return nil, errORTSessionUnloaded
}

func (s *ortSession) runInference(ctx context.Context, req ortInferRequest) error {
	s.inferMu.RLock()
	if s.inferCh == nil {
		s.inferMu.RUnlock()
		return errORTSessionUnloaded
	}
	select {
	case s.inferCh <- req:
		s.inferMu.RUnlock()
	case <-ctx.Done():
		s.inferMu.RUnlock()
		return ctx.Err()
	}
	return <-req.done
}

func (s *ortSession) ensureStarted() (ortIOTypes, error) {
	s.initMu.Lock()
	defer s.initMu.Unlock()

	if s.closed {
		return ortIOTypes{}, errORTSessionClosed
	}
	if s.loaded && s.workerDone != nil {
		return s.ioTypes, nil
	}
	if prevDone := s.workerDone; prevDone != nil {
		s.workerDone = nil
		s.initMu.Unlock()
		<-prevDone
		s.initMu.Lock()
		if s.closed {
			return ortIOTypes{}, errORTSessionClosed
		}
		if s.loaded && s.workerDone != nil {
			return s.ioTypes, nil
		}
	}

	ioTypes, err := s.inspectTypes(s.modelPath, s.inputNames, s.outputNames)
	if err != nil {
		return ortIOTypes{}, fmt.Errorf("inspect model i/o types: %w", err)
	}

	inferCh := make(chan ortInferRequest)
	workerDone := make(chan struct{})
	initCh := make(chan ortInitResult, 1)
	idleTimeout := s.cfg.IdleTimeout

	go s.runWorker(inferCh, workerDone, initCh, idleTimeout)

	initRes := <-initCh
	if initRes.err != nil {
		<-workerDone
		return ortIOTypes{}, initRes.err
	}

	s.ioTypes = ioTypes
	s.destroyErr = nil
	s.workerDone = workerDone
	s.inferMu.Lock()
	s.inferCh = inferCh
	s.inferMu.Unlock()
	s.loaded = true

	s.logger.Info(
		"loaded onnxruntime session",
		"provider", initRes.provider,
		"idle_timeout", idleTimeout.String(),
		"inputs", formatORTTypeMap(ioTypes.inputs),
		"outputs", formatORTTypeMap(ioTypes.outputs),
	)
	return ioTypes, nil
}

func (s *ortSession) runWorker(
	inferCh chan ortInferRequest,
	workerDone chan struct{},
	initCh chan ortInitResult,
	idleTimeout time.Duration,
) {
	// Intentionally do not call runtime.UnlockOSThread(): when this goroutine exits,
	// Go terminates the OS thread so ONNX Runtime destroys its thread-local CUDA context.
	runtime.LockOSThread()
	defer close(workerDone)

	session, provider, err := s.createSession()
	initCh <- ortInitResult{provider: provider, err: err}
	if err != nil {
		return
	}

	var idleTimer *time.Timer
	var idleCh <-chan time.Time
	stopTimer := func() {
		if idleTimer == nil {
			return
		}
		if !idleTimer.Stop() {
			select {
			case <-idleTimer.C:
			default:
			}
		}
	}
	resetTimer := func() {
		if idleTimer == nil {
			return
		}
		stopTimer()
		idleTimer.Reset(idleTimeout)
	}

	if idleTimeout > 0 {
		idleTimer = time.NewTimer(idleTimeout)
		idleCh = idleTimer.C
		defer stopTimer()
	}

	for {
		select {
		case req, ok := <-inferCh:
			if !ok {
				if err := session.Destroy(); err != nil {
					s.destroyErr = err
				}
				return
			}
			stopTimer()
			req.done <- session.Run(req.inputs, req.outputs)
			resetTimer()

		case <-idleCh:
			if s.tryBeginIdleUnload(inferCh) {
				s.logger.Info("unloading idle onnxruntime session", "idle_timeout", idleTimeout.String())
				if err := session.Destroy(); err != nil {
					s.destroyErr = err
					s.logger.Warn("failed to destroy idle onnxruntime session", "error", err)
				}
				return
			}
			// A request raced with the timer and is waiting; reset and let the next iteration handle it.
			resetTimer()
		}
	}
}

func (s *ortSession) tryBeginIdleUnload(expectedCh chan ortInferRequest) bool {
	s.initMu.Lock()
	defer s.initMu.Unlock()

	s.inferMu.Lock()
	defer s.inferMu.Unlock()

	// If Shutdown or another state transition already replaced inferCh, let the loop exit via close.
	if s.inferCh != expectedCh {
		return false
	}
	s.inferCh = nil
	s.loaded = false
	close(expectedCh)
	return true
}

// Shutdown permanently closes the session runner and waits for the worker goroutine to exit.
func (s *ortSession) Shutdown() error {
	s.initMu.Lock()
	s.closed = true
	s.inferMu.Lock()
	inferCh := s.inferCh
	s.inferCh = nil
	if inferCh != nil {
		close(inferCh)
	}
	s.inferMu.Unlock()

	workerDone := s.workerDone
	s.workerDone = nil
	s.loaded = false
	s.initMu.Unlock()

	if workerDone == nil {
		return nil
	}
	<-workerDone

	s.initMu.Lock()
	err := s.destroyErr
	s.destroyErr = nil
	s.initMu.Unlock()
	return err
}

func inspectORTIOTypes(modelPath string, inputNames, outputNames []string) (ortIOTypes, error) {
	inputs, outputs, err := ort.GetInputOutputInfo(modelPath)
	if err != nil {
		return ortIOTypes{}, err
	}
	inMap := make(map[string]ort.TensorElementDataType, len(inputNames))
	for _, name := range inputNames {
		dt, err := lookupSupportedFloatType(inputs, name)
		if err != nil {
			return ortIOTypes{}, fmt.Errorf("input %q: %w", name, err)
		}
		inMap[name] = dt
	}
	outMap := make(map[string]ort.TensorElementDataType, len(outputNames))
	for _, name := range outputNames {
		dt, err := lookupSupportedFloatType(outputs, name)
		if err != nil {
			return ortIOTypes{}, fmt.Errorf("output %q: %w", name, err)
		}
		outMap[name] = dt
	}
	return ortIOTypes{
		inputs:  inMap,
		outputs: outMap,
	}, nil
}

func lookupSupportedFloatType(infos []ort.InputOutputInfo, name string) (ort.TensorElementDataType, error) {
	for _, info := range infos {
		if info.Name != name {
			continue
		}
		switch info.DataType {
		case ort.TensorElementDataTypeFloat, ort.TensorElementDataTypeFloat16:
			return info.DataType, nil
		default:
			return 0, fmt.Errorf("unsupported tensor element type %s (expected float or float16)", info.DataType)
		}
	}
	return 0, fmt.Errorf("tensor %q not found in model metadata", name)
}

func newFloatInputTensor(shape ort.Shape, data []float32, dt ort.TensorElementDataType) (ort.Value, error) {
	switch dt {
	case ort.TensorElementDataTypeFloat:
		return ort.NewTensor(shape, data)
	case ort.TensorElementDataTypeFloat16:
		return ort.NewCustomDataTensor(shape, float32SliceToFloat16Bytes(data), ort.TensorElementDataTypeFloat16)
	default:
		return nil, fmt.Errorf("unsupported input tensor element type %s", dt)
	}
}

func newFloatOutputTensor(shape ort.Shape, dt ort.TensorElementDataType) (ort.Value, func() []float32, error) {
	switch dt {
	case ort.TensorElementDataTypeFloat:
		t, err := ort.NewEmptyTensor[float32](shape)
		if err != nil {
			return nil, nil, err
		}
		return t, t.GetData, nil
	case ort.TensorElementDataTypeFloat16:
		raw := make([]byte, int(shape.FlattenedSize())*2)
		t, err := ort.NewCustomDataTensor(shape, raw, ort.TensorElementDataTypeFloat16)
		if err != nil {
			return nil, nil, err
		}
		return t, func() []float32 { return float16BytesToFloat32Slice(t.GetData()) }, nil
	default:
		return nil, nil, fmt.Errorf("unsupported output tensor element type %s", dt)
	}
}

func formatORTTypeMap(m map[string]ort.TensorElementDataType) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v.String()
	}
	return out
}
