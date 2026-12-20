package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/settings"
)

func TestAPI_AdminSettingsAndEmbeddingIntegrity(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	})
	h := harness.Router.Handler

	// Seed an image and an embedding produced by the default model.
	imgID := uuid.New()
	require.NoError(t, harness.ImageRepo.CreateImage(t.Context(), &db.Image{
		ID:               imgID,
		OriginalFilename: "seed.png",
		StoragePath:      "originals/aa/bb/" + imgID.String() + ".png",
		MimeType:         "image/png",
		SizeBytes:        10,
		SHA256:           "deadbeef",
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(t.Context(), db.SaveAutoTaggingParams{
		ImageID:   imgID,
		ModelID:   settings.DefaultTaggerModelID,
		Embedding: []float32{1, 0, 0},
	}))

	// Unauthenticated requests return 401.
	unauth := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil)
	require.Equal(t, http.StatusUnauthorized, unauth.Code)

	cookie := loginTestUser(t, h)

	// Default settings match built-ins and embedding status reports no mismatch.
	getRec := doJSON(t, h, http.MethodGet, "/api/v1/admin/settings", nil, cookie)
	require.Equal(t, http.StatusOK, getRec.Code, getRec.Body.String())

	var body api.AdminSettingsResponse
	require.NoError(t, json.Unmarshal(getRec.Body.Bytes(), &body))
	assert.True(t, body.Tagger.IsDefault)
	assert.True(t, body.Upload.IsDefault)
	assert.Equal(t, settings.DefaultTaggerModelID, body.Tagger.ModelID)
	assert.Equal(t, settings.DefaultMaxUploadBytes, body.Upload.MaxUploadBytes)
	assert.Equal(t, int64(1), body.EmbeddingStatus.TotalCount)
	assert.Equal(t, int64(0), body.EmbeddingStatus.MismatchCount)
	assert.False(t, body.EmbeddingStatus.NeedsRetag)

	// Invalid threshold returns 422.
	badRec := doJSON(t, h, http.MethodPut, "/api/v1/admin/settings/tagger", map[string]any{
		"model_id":       "org/custom-tagger",
		"model_revision": "main",
		"model_file":     "model.onnx",
		"thresholds": map[string]any{
			"general":   1.2,
			"character": nil,
			"copyright": nil,
			"style":     nil,
			"meta":      nil,
			"rating":    nil,
		},
	}, cookie)
	require.Equal(t, http.StatusUnprocessableEntity, badRec.Code, badRec.Body.String())

	// Valid model change updates settings and flags embedding mismatch.
	putRec := doJSON(t, h, http.MethodPut, "/api/v1/admin/settings/tagger", map[string]any{
		"model_id":       "org/custom-tagger",
		"model_revision": "v2",
		"model_file":     "custom.onnx",
		"thresholds": map[string]any{
			"general":   0.3,
			"character": nil,
			"copyright": nil,
			"style":     nil,
			"meta":      nil,
			"rating":    nil,
		},
	}, cookie)
	require.Equal(t, http.StatusOK, putRec.Code, putRec.Body.String())

	require.NoError(t, json.Unmarshal(putRec.Body.Bytes(), &body))
	assert.False(t, body.Tagger.IsDefault)
	assert.Equal(t, "org/custom-tagger", body.Tagger.ModelID)
	assert.Equal(t, "v2", body.Tagger.ModelRevision)
	assert.Equal(t, "custom.onnx", body.Tagger.ModelFile)
	require.NotNil(t, body.Tagger.Thresholds.General)
	assert.InDelta(t, 0.3, *body.Tagger.Thresholds.General, 1e-9)
	assert.Nil(t, body.Tagger.Thresholds.Character)
	assert.Equal(t, int64(1), body.EmbeddingStatus.MismatchCount)
	assert.True(t, body.EmbeddingStatus.NeedsRetag)
	assert.Equal(t, []string{settings.DefaultTaggerModelID}, body.EmbeddingStatus.ModelIDs)

	// Upload limit update persists.
	upRec := doJSON(t, h, http.MethodPut, "/api/v1/admin/settings/upload", map[string]any{
		"max_upload_bytes": 25 * 1024 * 1024,
	}, cookie)
	require.Equal(t, http.StatusOK, upRec.Code, upRec.Body.String())
	require.NoError(t, json.Unmarshal(upRec.Body.Bytes(), &body))
	assert.False(t, body.Upload.IsDefault)
	assert.Equal(t, int64(25*1024*1024), body.Upload.MaxUploadBytes)

	// Resetting tagger clears mismatch flag.
	resetRec := doJSON(t, h, http.MethodDelete, "/api/v1/admin/settings/tagger", nil, cookie)
	require.Equal(t, http.StatusOK, resetRec.Code, resetRec.Body.String())
	require.NoError(t, json.Unmarshal(resetRec.Body.Bytes(), &body))
	assert.True(t, body.Tagger.IsDefault)
	assert.Equal(t, int64(0), body.EmbeddingStatus.MismatchCount)
	assert.False(t, body.EmbeddingStatus.NeedsRetag)

	// Resetting upload reverts to built-in default.
	resetUpRec := doJSON(t, h, http.MethodDelete, "/api/v1/admin/settings/upload", nil, cookie)
	require.Equal(t, http.StatusOK, resetUpRec.Code, resetUpRec.Body.String())
	require.NoError(t, json.Unmarshal(resetUpRec.Body.Bytes(), &body))
	assert.True(t, body.Upload.IsDefault)
	assert.Equal(t, settings.DefaultMaxUploadBytes, body.Upload.MaxUploadBytes)
}
