package api_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/samber/do/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/api"
	"github.com/yasamari/tan/backend/internal/config"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/media"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func TestAPI_FavoritesAndSavedSearchesLifecycle(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	// Unauthenticated guard check
	require.Equal(t, http.StatusUnauthorized, doJSON(t, h, http.MethodGet, "/api/v1/saved-searches", nil).Code)

	cookie := loginTestUser(t, h)
	ctx := context.Background()

	base := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	img1 := seedTestImage(t, harness, store, "miku_sky.png", 10, 10, base.Add(1*time.Minute), true)
	img2 := seedTestImage(t, harness, store, "miku_nsfw.png", 10, 10, base.Add(2*time.Minute), true)
	img3 := seedTestImage(t, harness, store, "rin_stage.png", 10, 10, base.Add(3*time.Minute), true)

	emb := make([]float32, 1024)
	emb[0] = 1
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img1.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "hatsune_miku", Category: db.TagCategoryCharacter, Confidence: 0.96},
			{Name: "sky", Category: db.TagCategoryGeneral, Confidence: 0.91},
			{Name: "rating:g", Category: db.TagCategoryRating, Confidence: 0.99},
		},
		Embedding: emb,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img2.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "hatsune_miku", Category: db.TagCategoryCharacter, Confidence: 0.94},
			{Name: "rating:e", Category: db.TagCategoryRating, Confidence: 0.98},
		},
		Embedding: emb,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img3.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "kagamine_rin", Category: db.TagCategoryCharacter, Confidence: 0.95},
			{Name: "rating:g", Category: db.TagCategoryRating, Confidence: 0.99},
		},
		Embedding: emb,
	}))

	// 1. Favorite img1 and img2, verify idempotency and artwork detail reflection.
	fav1Rec := doJSON(t, h, http.MethodPut, "/api/v1/images/"+img1.ID.String()+"/favorite", nil, cookie)
	require.Equal(t, http.StatusOK, fav1Rec.Code, fav1Rec.Body.String())
	var fav1Resp api.ImageFavoriteResponse
	require.NoError(t, json.Unmarshal(fav1Rec.Body.Bytes(), &fav1Resp))
	assert.True(t, fav1Resp.IsFavorite)
	require.NotNil(t, fav1Resp.FavoritedAt)
	firstFavTime := *fav1Resp.FavoritedAt

	// Idempotent second call preserves original favorited_at timestamp.
	fav1AgainRec := doJSON(t, h, http.MethodPut, "/api/v1/images/"+img1.ID.String()+"/favorite", nil, cookie)
	require.Equal(t, http.StatusOK, fav1AgainRec.Code)
	var fav1AgainResp api.ImageFavoriteResponse
	require.NoError(t, json.Unmarshal(fav1AgainRec.Body.Bytes(), &fav1AgainResp))
	require.NotNil(t, fav1AgainResp.FavoritedAt)
	assert.True(t, firstFavTime.Equal(*fav1AgainResp.FavoritedAt))

	time.Sleep(5 * time.Millisecond)
	fav2Rec := doJSON(t, h, http.MethodPut, "/api/v1/images/"+img2.ID.String()+"/favorite", nil, cookie)
	require.Equal(t, http.StatusOK, fav2Rec.Code)

	detailRec := doJSON(t, h, http.MethodGet, "/api/v1/artworks/"+img1.ID.String(), nil, cookie)
	require.Equal(t, http.StatusOK, detailRec.Code)
	var detailResp api.ArtworkDetailResponse
	require.NoError(t, json.Unmarshal(detailRec.Body.Bytes(), &detailResp))
	require.Len(t, detailResp.Pages, 1)
	assert.True(t, detailResp.Pages[0].IsFavorite)

	// 2. Filter images with favorites_only=true and sort=favorited_newest with cursor pagination.
	favPage1Rec := doJSON(t, h, http.MethodGet, "/api/v1/images?favorites_only=true&sort=favorited_newest&limit=1", nil, cookie)
	require.Equal(t, http.StatusOK, favPage1Rec.Code, favPage1Rec.Body.String())
	var favPage1 struct {
		Items      []api.ImageSummaryResponse `json:"items"`
		NextCursor string                     `json:"next_cursor"`
	}
	require.NoError(t, json.Unmarshal(favPage1Rec.Body.Bytes(), &favPage1))
	require.Len(t, favPage1.Items, 1)
	assert.Equal(t, img2.ID.String(), favPage1.Items[0].ID)
	assert.True(t, favPage1.Items[0].IsFavorite)
	require.NotEmpty(t, favPage1.NextCursor)

	favPage2Rec := doJSON(t, h, http.MethodGet, "/api/v1/images?favorites_only=true&sort=favorited_newest&limit=1&cursor="+favPage1.NextCursor, nil, cookie)
	require.Equal(t, http.StatusOK, favPage2Rec.Code)
	var favPage2 struct {
		Items      []api.ImageSummaryResponse `json:"items"`
		NextCursor string                     `json:"next_cursor"`
	}
	require.NoError(t, json.Unmarshal(favPage2Rec.Body.Bytes(), &favPage2))
	require.Len(t, favPage2.Items, 1)
	assert.Equal(t, img1.ID.String(), favPage2.Items[0].ID)
	assert.Empty(t, favPage2.NextCursor)

	// 3. Saved Searches CRUD, preview counts, Safe Mode filtering, and reordering.
	create1Rec := doJSON(t, h, http.MethodPost, "/api/v1/saved-searches", map[string]any{
		"name":           "  初音ミク お気に入り  ",
		"tags":           []string{"Hatsune Miku"},
		"exclude_tags":   []string{"comic"},
		"favorites_only": true,
		"sort":           "favorited_newest",
	}, cookie)
	require.Equal(t, http.StatusCreated, create1Rec.Code, create1Rec.Body.String())
	var ss1 api.SavedSearchResponse
	require.NoError(t, json.Unmarshal(create1Rec.Body.Bytes(), &ss1))
	assert.Equal(t, "初音ミク お気に入り", ss1.Name)
	assert.Equal(t, []string{"hatsune_miku"}, ss1.Tags)
	assert.Equal(t, []string{"comic"}, ss1.ExcludeTags)
	assert.True(t, ss1.FavoritesOnly)
	assert.Equal(t, 0, ss1.Position)

	create2Rec := doJSON(t, h, http.MethodPost, "/api/v1/saved-searches", map[string]any{
		"name":  "リン検索",
		"tags":  []string{"kagamine_rin"},
		"query": "stage",
	}, cookie)
	require.Equal(t, http.StatusCreated, create2Rec.Code, create2Rec.Body.String())
	var ss2 api.SavedSearchResponse
	require.NoError(t, json.Unmarshal(create2Rec.Body.Bytes(), &ss2))
	assert.Equal(t, 1, ss2.Position)

	// List with include_preview=true (safe_mode=false -> 2 matches on ss1; safe_mode=true -> 1 match on ss1).
	listPreviewRec := doJSON(t, h, http.MethodGet, "/api/v1/saved-searches?include_preview=true", nil, cookie)
	require.Equal(t, http.StatusOK, listPreviewRec.Code, listPreviewRec.Body.String())
	var listPreview struct {
		Items          []api.SavedSearchResponse `json:"items"`
		FavoritesCount int64                     `json:"favorites_count"`
	}
	require.NoError(t, json.Unmarshal(listPreviewRec.Body.Bytes(), &listPreview))
	assert.Equal(t, int64(2), listPreview.FavoritesCount)
	require.Len(t, listPreview.Items, 2)
	require.NotNil(t, listPreview.Items[0].MatchCount)
	assert.Equal(t, int64(2), *listPreview.Items[0].MatchCount)
	assert.Len(t, listPreview.Items[0].SampleImages, 2)

	listSafeRec := doJSON(t, h, http.MethodGet, "/api/v1/saved-searches?include_preview=true&safe_mode=true", nil, cookie)
	require.Equal(t, http.StatusOK, listSafeRec.Code)
	var listSafe struct {
		Items          []api.SavedSearchResponse `json:"items"`
		FavoritesCount int64                     `json:"favorites_count"`
	}
	require.NoError(t, json.Unmarshal(listSafeRec.Body.Bytes(), &listSafe))
	assert.Equal(t, int64(1), listSafe.FavoritesCount)
	require.NotNil(t, listSafe.Items[0].MatchCount)
	assert.Equal(t, int64(1), *listSafe.Items[0].MatchCount)

	// Reorder ss2 ahead of ss1.
	reorderRec := doJSON(t, h, http.MethodPut, "/api/v1/saved-searches/order", map[string]any{
		"ids": []string{ss2.ID, ss1.ID},
	}, cookie)
	require.Equal(t, http.StatusOK, reorderRec.Code, reorderRec.Body.String())
	var reordered struct {
		Items []api.SavedSearchResponse `json:"items"`
	}
	require.NoError(t, json.Unmarshal(reorderRec.Body.Bytes(), &reordered))
	require.Len(t, reordered.Items, 2)
	assert.Equal(t, ss2.ID, reordered.Items[0].ID)
	assert.Equal(t, 0, reordered.Items[0].Position)
	assert.Equal(t, ss1.ID, reordered.Items[1].ID)
	assert.Equal(t, 1, reordered.Items[1].Position)

	// Update ss2 name and criteria.
	updRec := doJSON(t, h, http.MethodPut, "/api/v1/saved-searches/"+ss2.ID, map[string]any{
		"name":     "鏡音リン ライブ",
		"tags":     []string{"kagamine_rin"},
		"group_by": "post",
		"sort":     "oldest",
	}, cookie)
	require.Equal(t, http.StatusOK, updRec.Code, updRec.Body.String())
	var updatedSS2 api.SavedSearchResponse
	require.NoError(t, json.Unmarshal(updRec.Body.Bytes(), &updatedSS2))
	assert.Equal(t, "鏡音リン ライブ", updatedSS2.Name)
	assert.Equal(t, "post", updatedSS2.GroupBy)
	assert.Equal(t, "oldest", updatedSS2.Sort)

	// Unfavorite img1 and delete ss1.
	unfavRec := doJSON(t, h, http.MethodDelete, "/api/v1/images/"+img1.ID.String()+"/favorite", nil, cookie)
	require.Equal(t, http.StatusOK, unfavRec.Code)

	delSSRec := doJSON(t, h, http.MethodDelete, "/api/v1/saved-searches/"+ss1.ID, nil, cookie)
	require.Equal(t, http.StatusNoContent, delSSRec.Code)
	delMissingRec := doJSON(t, h, http.MethodDelete, "/api/v1/saved-searches/"+ss1.ID, nil, cookie)
	require.Equal(t, http.StatusNotFound, delMissingRec.Code)
}

func TestAPI_BatchOperationsAndStreamingZipArchive(t *testing.T) {
	variantEnq := &fakeVariantEnqueuer{}
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	}, func(inj do.Injector) {
		do.OverrideValue[media.VariantJobEnqueuer](inj, variantEnq)
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)
	cookie := loginTestUser(t, h)
	ctx := context.Background()

	base := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	// Give img1 and img2 identical original filenames to verify ZIP filename deduplication!
	img1 := seedTestImage(t, harness, store, "illust.png", 6, 6, base.Add(1*time.Minute), true)
	img2 := seedTestImage(t, harness, store, "illust.png", 12, 8, base.Add(2*time.Minute), false)
	img3 := seedTestImage(t, harness, store, "keep.png", 4, 4, base.Add(3*time.Minute), true)

	// Give img1 a preview variant so batchRetag enqueues TagImage directly, while img2 lacks preview so it enqueues Variant generation.
	previewPath, previewSize := testutil.StoreVariant(t, store, imaging.VariantKindPreview, img1.SHA256, []byte("WEBP-PREVIEW"))
	require.NoError(t, harness.ImageRepo.UpsertImageVariant(ctx, &db.ImageVariant{
		ID:          uuid.Must(uuid.NewV7()),
		ImageID:     img1.ID,
		Kind:        db.VariantKindPreview,
		StoragePath: previewPath,
		MimeType:    "image/webp",
		SizeBytes:   previewSize,
		Width:       6,
		Height:      6,
		CreatedAt:   base,
		UpdatedAt:   base,
	}))

	// 1. Batch Favorite
	batchFavRec := doJSON(t, h, http.MethodPost, "/api/v1/images/batch/favorite", map[string]any{
		"image_ids": []string{img1.ID.String(), img2.ID.String()},
		"favorite":  true,
	}, cookie)
	require.Equal(t, http.StatusOK, batchFavRec.Code, batchFavRec.Body.String())
	var batchFavOut struct {
		UpdatedCount int64 `json:"updated_count"`
	}
	require.NoError(t, json.Unmarshal(batchFavRec.Body.Bytes(), &batchFavOut))
	assert.Equal(t, int64(2), batchFavOut.UpdatedCount)

	// 2. Batch Tag Update (add wallpaper + character tag, remove auto_noise) + verify conflict rejection.
	conflictRec := doJSON(t, h, http.MethodPost, "/api/v1/images/batch/tags", map[string]any{
		"image_ids":   []string{img1.ID.String()},
		"add_tags":    []map[string]string{{"name": "same_tag"}},
		"remove_tags": []string{"same_tag"},
	}, cookie)
	require.Equal(t, http.StatusUnprocessableEntity, conflictRec.Code)

	emb := make([]float32, 1024)
	emb[0] = 1
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img1.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "noisy_tag", Category: db.TagCategoryGeneral, Confidence: 0.7},
		},
		Embedding: emb,
	}))

	batchTagsRec := doJSON(t, h, http.MethodPost, "/api/v1/images/batch/tags", map[string]any{
		"image_ids": []string{img1.ID.String(), img2.ID.String()},
		"add_tags": []map[string]string{
			{"name": "wallpaper", "category": "meta"},
			{"name": "hatsune miku", "category": "character"},
		},
		"remove_tags": []string{"noisy_tag"},
	}, cookie)
	require.Equal(t, http.StatusOK, batchTagsRec.Code, batchTagsRec.Body.String())

	// Re-running auto-tagger on img1 must keep manual tags and keep noisy_tag suppressed!
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img1.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "noisy_tag", Category: db.TagCategoryGeneral, Confidence: 0.99},
			{Name: "solo", Category: db.TagCategoryGeneral, Confidence: 0.88},
		},
		Embedding: emb,
	}))
	img1Tags, err := harness.TagRepo.ListImageTags(ctx, img1.ID)
	require.NoError(t, err)
	tagNames := make([]string, 0, len(img1Tags))
	for _, tg := range img1Tags {
		tagNames = append(tagNames, tg.Name)
	}
	assert.Contains(t, tagNames, "wallpaper")
	assert.Contains(t, tagNames, "hatsune_miku")
	assert.Contains(t, tagNames, "solo")
	assert.NotContains(t, tagNames, "noisy_tag")

	// 3. Batch Retag
	variantEnq.ids = nil
	harness.TaggerEnqueuer.ids = nil
	retagRec := doJSON(t, h, http.MethodPost, "/api/v1/images/batch/retag", map[string]any{
		"image_ids": []string{img1.ID.String(), img2.ID.String()},
	}, cookie)
	require.Equal(t, http.StatusOK, retagRec.Code, retagRec.Body.String())
	assert.Equal(t, []uuid.UUID{img1.ID}, harness.TaggerEnqueuer.ids)
	assert.Equal(t, []uuid.UUID{img2.ID}, variantEnq.ids)

	// 4. Batch Streaming ZIP Download (verifies zip.Store bytes + deduplicated filenames!).
	zipRec := doJSON(t, h, http.MethodPost, "/api/v1/images/batch/download", map[string]any{
		"image_ids": []string{img1.ID.String(), img2.ID.String()},
	}, cookie)
	require.Equal(t, http.StatusOK, zipRec.Code)
	assert.Equal(t, "application/zip", zipRec.Header().Get("Content-Type"))
	assert.Contains(t, zipRec.Header().Get("Content-Disposition"), "attachment")

	zr, err := zip.NewReader(bytes.NewReader(zipRec.Body.Bytes()), int64(zipRec.Body.Len()))
	require.NoError(t, err)
	require.Len(t, zr.File, 2)
	assert.Equal(t, "illust.png", zr.File[0].Name)
	assert.Equal(t, "illust (2).png", zr.File[1].Name)

	rc0, err := zr.File[0].Open()
	require.NoError(t, err)
	entry0Bytes, err := io.ReadAll(rc0)
	_ = rc0.Close()
	require.NoError(t, err)
	assert.Equal(t, int(img1.SizeBytes), len(entry0Bytes))

	// 5. Batch Trash -> ZIP returns 404 when all requested images are trashed -> Batch Restore -> Batch Trash -> Batch Permanent Delete!
	trashRec := doJSON(t, h, http.MethodPost, "/api/v1/images/batch/trash", map[string]any{
		"image_ids": []string{img1.ID.String(), img2.ID.String()},
	}, cookie)
	require.Equal(t, http.StatusOK, trashRec.Code, trashRec.Body.String())

	zip404Rec := doJSON(t, h, http.MethodPost, "/api/v1/images/batch/download", map[string]any{
		"image_ids": []string{img1.ID.String(), img2.ID.String()},
	}, cookie)
	require.Equal(t, http.StatusNotFound, zip404Rec.Code)

	restoreRec := doJSON(t, h, http.MethodPost, "/api/v1/trash/images/batch/restore", map[string]any{
		"image_ids": []string{img1.ID.String()},
	}, cookie)
	require.Equal(t, http.StatusOK, restoreRec.Code, restoreRec.Body.String())

	// Permanently delete img2 (which is still in trash); img1 and img3 remain active!
	permDelRec := doJSON(t, h, http.MethodPost, "/api/v1/trash/images/batch/delete", map[string]any{
		"image_ids": []string{img1.ID.String(), img2.ID.String()},
	}, cookie)
	require.Equal(t, http.StatusOK, permDelRec.Code, permDelRec.Body.String())
	var permDelOut struct {
		DeletedCount int64 `json:"deleted_count"`
	}
	require.NoError(t, json.Unmarshal(permDelRec.Body.Bytes(), &permDelOut))
	assert.Equal(t, int64(1), permDelOut.DeletedCount)

	_, err = harness.ImageRepo.GetImageByID(ctx, img2.ID)
	assert.ErrorIs(t, err, db.ErrNotFound)
	_, openErr := store.Open(img2.StoragePath)
	assert.ErrorIs(t, openErr, storage.ErrBlobNotFound)

	stillActive1, err := harness.ImageRepo.GetImageByID(ctx, img1.ID)
	require.NoError(t, err)
	assert.Nil(t, stillActive1.DeletedAt)
	stillActive3, err := harness.ImageRepo.GetImageByID(ctx, img3.ID)
	require.NoError(t, err)
	assert.Nil(t, stillActive3.DeletedAt)
}
