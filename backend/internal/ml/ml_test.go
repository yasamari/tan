package ml

import (
	"context"
	"io"
	"log/slog"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	ort "github.com/yalue/onnxruntime_go"

	"github.com/yasamari/tan/backend/internal/config"
)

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

type fakeSessionHandle struct {
	runs     *atomic.Int32
	destroys *atomic.Int32
}

func (f *fakeSessionHandle) Run(_, _ []ort.Value) error {
	f.runs.Add(1)
	return nil
}

func (f *fakeSessionHandle) Destroy() error {
	f.destroys.Add(1)
	return nil
}

func TestSessionIdleUnloadAndReload(t *testing.T) {
	var creates, runs, destroys atomic.Int32
	s := &Session{
		cfg: config.ONNXConfig{
			IdleTimeout: 30 * time.Millisecond,
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		createSession: func() (sessionHandle, string, error) {
			creates.Add(1)
			return &fakeSessionHandle{runs: &runs, destroys: &destroys}, "fake", nil
		},
		inspectTypes: func(string, []string, []string) (ioTypes, error) {
			return ioTypes{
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

	require.NoError(t, s.runInference(ctx, inferRequest{done: make(chan error, 1)}))
	assert.Equal(t, int32(1), runs.Load())

	require.Eventually(t, func() bool {
		return destroys.Load() == 1
	}, time.Second, 5*time.Millisecond)

	_, err = s.ensureStarted()
	require.NoError(t, err)
	assert.Equal(t, int32(2), creates.Load())
	require.NoError(t, s.runInference(ctx, inferRequest{done: make(chan error, 1)}))
	assert.Equal(t, int32(2), runs.Load())

	require.NoError(t, s.Shutdown())
	assert.Equal(t, int32(2), destroys.Load())

	_, err = s.ensureStarted()
	assert.ErrorIs(t, err, errSessionClosed)
}

type fakeModel struct {
	id        string
	param     int
	updates   int
	shutdowns int
}

func (f *fakeModel) Shutdown() error {
	f.shutdowns++
	return nil
}

type fakeModelCfg struct {
	id    string
	param int
}

func TestModelSlotLifecycleAndHotSwap(t *testing.T) {
	var created []*fakeModel
	slot := NewModelSlot(fakeModelCfg{id: "m1", param: 1}, SlotOptions[*fakeModel, fakeModelCfg]{
		Factory: func(cfg fakeModelCfg) *fakeModel {
			m := &fakeModel{id: cfg.id, param: cfg.param}
			created = append(created, m)
			return m
		},
		NeedsReload: func(prev, next fakeModelCfg) bool {
			return prev.id != next.id
		},
		TryUpdate: func(active *fakeModel, next fakeModelCfg) error {
			active.param = next.param
			active.updates++
			return nil
		},
	})

	assert.Empty(t, created)

	m1, err := slot.Acquire()
	require.NoError(t, err)
	assert.Equal(t, "m1", m1.id)
	require.Len(t, created, 1)

	// Non-reload change updates in place.
	slot.Update(fakeModelCfg{id: "m1", param: 42})
	assert.Equal(t, 42, m1.param)
	assert.Equal(t, 1, m1.updates)
	assert.Equal(t, 0, m1.shutdowns)

	m1Again, err := slot.Acquire()
	require.NoError(t, err)
	assert.Same(t, m1, m1Again)

	// Reload change swaps instance on next Acquire and shuts down old instance.
	slot.Update(fakeModelCfg{id: "m2", param: 7})
	assert.Equal(t, 0, m1.shutdowns)

	m2, err := slot.Acquire()
	require.NoError(t, err)
	assert.Equal(t, "m2", m2.id)
	assert.Equal(t, 7, m2.param)
	assert.Equal(t, 1, m1.shutdowns)
	assert.Equal(t, 0, m2.shutdowns)

	require.NoError(t, slot.Shutdown())
	assert.Equal(t, 1, m2.shutdowns)
}
