package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/samber/do/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/storage"
)

func TestAPI_ListAndUpdateTags(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	cookie := loginTestUser(t, h)
	ctx := context.Background()

	now := time.Now().UTC()
	img1 := seedTestImage(t, harness, store, "one.png", 4, 4, now.Add(-2*time.Minute), true)
	img2 := seedTestImage(t, harness, store, "two.png", 4, 4, now.Add(-1*time.Minute), false)

	emb := make([]float32, 1024)
	emb[0] = 1.0
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img1.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "1girl", Category: db.TagCategoryGeneral, Confidence: 0.95},
			{Name: "hatsune_miku", Category: db.TagCategoryCharacter, Confidence: 0.91},
			{Name: "vocaloid", Category: db.TagCategoryCopyright, Confidence: 0.89},
		},
		Embedding: emb,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img2.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "1girl", Category: db.TagCategoryGeneral, Confidence: 0.96},
			{Name: "unused_later", Category: db.TagCategoryGeneral, Confidence: 0.50},
		},
		Embedding: emb,
	}))
	tagsBeforeRemove, err := harness.TagRepo.ListImageTags(ctx, img2.ID)
	require.NoError(t, err)
	var unusedTagID int64
	for _, tag := range tagsBeforeRemove {
		if tag.Name == "unused_later" {
			unusedTagID = tag.TagID
		}
	}
	require.NotZero(t, unusedTagID)
	require.NoError(t, harness.TagRepo.RemoveManualImageTagByID(ctx, img2.ID, unusedTagID))

	// List used tags with samples
	listRec := doJSON(t, h, http.MethodGet, "/api/v1/tags?only_used=true&include_samples=true", nil, cookie)
	require.Equal(t, http.StatusOK, listRec.Code, listRec.Body.String())
	var listResp struct {
		Items          []api.TagSummaryResponse `json:"items"`
		TotalCount     int64                    `json:"total_count"`
		CategoryCounts map[string]int64         `json:"category_counts"`
		HasMore        bool                     `json:"has_more"`
	}
	require.NoError(t, json.Unmarshal(listRec.Body.Bytes(), &listResp))
	assert.Equal(t, int64(3), listResp.TotalCount)
	assert.Equal(t, int64(1), listResp.CategoryCounts[db.TagCategoryGeneral])
	assert.Equal(t, int64(1), listResp.CategoryCounts[db.TagCategoryCharacter])
	assert.Equal(t, int64(1), listResp.CategoryCounts[db.TagCategoryCopyright])
	assert.Equal(t, "1girl", listResp.Items[0].Name)
	assert.Equal(t, int64(2), listResp.Items[0].ImageCount)
	assert.Len(t, listResp.Items[0].SampleImageIDs, 2)
	require.Len(t, listResp.Items[0].SampleImages, 2)
	sampleByID := make(map[string]api.TagSampleImageResponse, 2)
	for _, s := range listResp.Items[0].SampleImages {
		sampleByID[s.ID] = s
	}
	require.Contains(t, sampleByID, img1.ID.String())
	require.NotNil(t, sampleByID[img1.ID.String()].ThumbHash)
	assert.Equal(t, "1QcSHQRnh493V4dIh4eXh1h4kJ", *sampleByID[img1.ID.String()].ThumbHash)
	require.Contains(t, sampleByID, img2.ID.String())
	assert.Nil(t, sampleByID[img2.ID.String()].ThumbHash)

	// Including unused tags exposes unused_later
	unusedRec := doJSON(t, h, http.MethodGet, "/api/v1/tags?only_used=false&q=unused%20later", nil, cookie)
	require.Equal(t, http.StatusOK, unusedRec.Code, unusedRec.Body.String())
	require.NoError(t, json.Unmarshal(unusedRec.Body.Bytes(), &listResp))
	require.Len(t, listResp.Items, 1)
	assert.Equal(t, "unused_later", listResp.Items[0].Name)
	assert.Equal(t, int64(0), listResp.Items[0].ImageCount)

	// Filter by exact canonical tag names
	namesRec := doJSON(t, h, http.MethodGet, "/api/v1/tags?names=hatsune_miku&names=vocaloid&only_used=false", nil, cookie)
	require.Equal(t, http.StatusOK, namesRec.Code, namesRec.Body.String())
	require.NoError(t, json.Unmarshal(namesRec.Body.Bytes(), &listResp))
	assert.Equal(t, int64(2), listResp.TotalCount)
	require.Len(t, listResp.Items, 2)
	byName := make(map[string]string, len(listResp.Items))
	for _, it := range listResp.Items {
		byName[it.Name] = it.Category
	}
	assert.Equal(t, db.TagCategoryCharacter, byName["hatsune_miku"])
	assert.Equal(t, db.TagCategoryCopyright, byName["vocaloid"])

	// Filter by category
	charRec := doJSON(t, h, http.MethodGet, "/api/v1/tags?category=character", nil, cookie)
	require.Equal(t, http.StatusOK, charRec.Code)
	require.NoError(t, json.Unmarshal(charRec.Body.Bytes(), &listResp))
	require.Len(t, listResp.Items, 1)
	assert.Equal(t, "hatsune_miku", listResp.Items[0].Name)
	mikuID := listResp.Items[0].ID

	// Update tag category
	patchRec := doJSON(t, h, http.MethodPatch, "/api/v1/tags/"+strconv.FormatInt(mikuID, 10), map[string]string{
		"category": db.TagCategoryCopyright,
	}, cookie)
	require.Equal(t, http.StatusOK, patchRec.Code, patchRec.Body.String())
	var updated api.TagResponse
	require.NoError(t, json.Unmarshal(patchRec.Body.Bytes(), &updated))
	assert.Equal(t, db.TagCategoryCopyright, updated.Category)

	// Unknown tag returns 404
	missingPatch := doJSON(t, h, http.MethodPatch, "/api/v1/tags/999999", map[string]string{
		"category": db.TagCategoryGeneral,
	}, cookie)
	assert.Equal(t, http.StatusNotFound, missingPatch.Code)
}
