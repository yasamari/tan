package settings

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/db"
)

type memoryRepo struct {
	rows map[string]db.AppSetting
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{rows: make(map[string]db.AppSetting)}
}

func (m *memoryRepo) List(_ context.Context) ([]db.AppSetting, error) {
	out := make([]db.AppSetting, 0, len(m.rows))
	for _, r := range m.rows {
		out = append(out, r)
	}
	return out, nil
}

func (m *memoryRepo) UpsertAndNotify(_ context.Context, key string, value json.RawMessage) (time.Time, error) {
	now := time.Now().UTC()
	m.rows[key] = db.AppSetting{Key: key, Value: append(json.RawMessage(nil), value...), UpdatedAt: now}
	return now, nil
}

func (m *memoryRepo) DeleteAndNotify(_ context.Context, key string) error {
	delete(m.rows, key)
	return nil
}

func floatPtr(v float64) *float64 { return &v }

func TestTaggerSettingsValidation(t *testing.T) {
	valid := DefaultTaggerSettings()
	require.NoError(t, valid.Validate())

	cases := []struct {
		name string
		edit func(*TaggerSettings)
	}{
		{"empty model_id", func(s *TaggerSettings) { s.ModelID = "" }},
		{"whitespace in model_id", func(s *TaggerSettings) { s.ModelID = "foo bar" }},
		{"whitespace in revision", func(s *TaggerSettings) { s.ModelRevision = "a b" }},
		{"path traversal in model_file", func(s *TaggerSettings) { s.ModelFile = "../model.onnx" }},
		{"absolute model_file", func(s *TaggerSettings) { s.ModelFile = "/etc/passwd" }},
		{"threshold zero", func(s *TaggerSettings) { s.Thresholds.General = floatPtr(0) }},
		{"threshold one", func(s *TaggerSettings) { s.Thresholds.Character = floatPtr(1) }},
		{"threshold negative", func(s *TaggerSettings) { s.Thresholds.Copyright = floatPtr(-0.1) }},
		{"threshold NaN", func(s *TaggerSettings) { s.Thresholds.Style = floatPtr(math.NaN()) }},
		{"threshold Inf", func(s *TaggerSettings) { s.Thresholds.Meta = floatPtr(math.Inf(1)) }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := DefaultTaggerSettings()
			tc.edit(&s)
			err := s.Validate()
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrValidation)
		})
	}
}

func TestServiceLifecycleAndCallbacks(t *testing.T) {
	repo := newMemoryRepo()
	svc := NewService(repo, nil, nil)

	var seen []Snapshot
	svc.OnChange(func(snap Snapshot) {
		seen = append(seen, snap)
	})

	snap := svc.Snapshot()
	assert.True(t, snap.TaggerIsDefault)
	assert.True(t, snap.UploadIsDefault)
	assert.Equal(t, DefaultTaggerModelID, snap.Tagger.ModelID)
	assert.Equal(t, DefaultMaxUploadBytes, snap.Upload.MaxUploadBytes)

	updated, err := svc.UpdateTagger(t.Context(), TaggerSettings{
		ModelID: "org/custom-tagger",
		Thresholds: TaggerThresholds{
			General: floatPtr(0.35),
		},
	})
	require.NoError(t, err)
	assert.False(t, updated.TaggerIsDefault)
	assert.Equal(t, "org/custom-tagger", updated.Tagger.ModelID)
	assert.Equal(t, DefaultTaggerModelRevision, updated.Tagger.ModelRevision)
	assert.Equal(t, DefaultTaggerModelFile, updated.Tagger.ModelFile)
	require.NotNil(t, updated.Tagger.Thresholds.General)
	assert.InDelta(t, 0.35, *updated.Tagger.Thresholds.General, 1e-9)
	assert.Nil(t, updated.Tagger.Thresholds.Character)
	require.Len(t, seen, 1)

	updated, err = svc.UpdateUpload(t.Context(), UploadSettings{MaxUploadBytes: 12 * 1024 * 1024})
	require.NoError(t, err)
	assert.False(t, updated.UploadIsDefault)
	assert.Equal(t, int64(12*1024*1024), svc.MaxUploadBytes())
	require.Len(t, seen, 2)

	reloaded, err := svc.Reload(t.Context())
	require.NoError(t, err)
	assert.Equal(t, "org/custom-tagger", reloaded.Tagger.ModelID)
	assert.Equal(t, int64(12*1024*1024), reloaded.Upload.MaxUploadBytes)

	reset, err := svc.ResetTagger(t.Context())
	require.NoError(t, err)
	assert.True(t, reset.TaggerIsDefault)
	assert.Equal(t, DefaultTaggerModelID, reset.Tagger.ModelID)
	assert.Nil(t, reset.Tagger.Thresholds.General)

	reset, err = svc.ResetUpload(t.Context())
	require.NoError(t, err)
	assert.True(t, reset.UploadIsDefault)
	assert.Equal(t, DefaultMaxUploadBytes, reset.Upload.MaxUploadBytes)
}
