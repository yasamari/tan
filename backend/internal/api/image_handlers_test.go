package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func seedTestImage(
	t *testing.T,
	harness *testHarness,
	store storage.Store,
	filename string,
	width, height int,
	createdAt time.Time,
	withThumbnail bool,
) *db.Image {
	t.Helper()
	ctx := context.Background()
	pngBytes := testutil.EncodePNG(t, width, height)
	id, err := uuid.NewV7()
	require.NoError(t, err)

	stored := testutil.StoreOriginal(t, store, id, pngBytes)

	img := &db.Image{
		ID:               id,
		OriginalFilename: filename,
		StoragePath:      stored.StoragePath,
		MimeType:         stored.MimeType,
		SizeBytes:        stored.SizeBytes,
		SHA256:           stored.SHA256,
		Width:            &stored.Width,
		Height:           &stored.Height,
		CreatedAt:        createdAt.UTC(),
	}
	require.NoError(t, harness.ImageRepo.CreateImage(ctx, img))

	if withThumbnail {
		require.NoError(t, harness.ImageRepo.UpdateImageThumbHash(ctx, img.ID, "1QcSHQRnh493V4dIh4eXh1h4kJ"))
		relPath, sizeBytes := testutil.StoreVariant(t, store, imaging.VariantKindThumbnail, img.SHA256, []byte("WEBP-THUMB-BYTES"))
		vid, err := uuid.NewV7()
		require.NoError(t, err)
		require.NoError(t, harness.ImageRepo.UpsertImageVariant(ctx, &db.ImageVariant{
			ID:          vid,
			ImageID:     img.ID,
			Kind:        db.VariantKindThumbnail,
			StoragePath: relPath,
			MimeType:    "image/webp",
			SizeBytes:   sizeBytes,
			Width:       width,
			Height:      height,
			CreatedAt:   createdAt.UTC(),
			UpdatedAt:   createdAt.UTC(),
		}))
	}

	return img
}

func TestAPI_ListImagesFilterSortAndCursorPagination(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	// Unauthenticated returns 401
	require.Equal(t, http.StatusUnauthorized, doJSON(t, h, http.MethodGet, "/api/v1/images", nil).Code)

	cookie := loginTestUser(t, h)

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	img1 := seedTestImage(t, harness, store, "b_miku.png", 4, 4, base.Add(1*time.Minute), true)
	img2 := seedTestImage(t, harness, store, "a_reimu.png", 8, 8, base.Add(2*time.Minute), false)
	img3 := seedTestImage(t, harness, store, "c_landscape.png", 12, 12, base.Add(3*time.Minute), false)

	ctx := context.Background()
	emb1 := make([]float32, 1024)
	emb1[0] = 1
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img1.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "1girl", Category: db.TagCategoryGeneral, Confidence: 0.95},
			{Name: "hatsune_miku", Category: db.TagCategoryCharacter, Confidence: 0.92},
			{Name: "rating:g", Category: db.TagCategoryRating, Confidence: 0.99},
		},
		Embedding: emb1,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: img2.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "1girl", Category: db.TagCategoryGeneral, Confidence: 0.90},
			{Name: "hakurei_reimu", Category: db.TagCategoryCharacter, Confidence: 0.88},
		},
		Embedding: emb1,
	}))

	// 1. Default listing (newest first) + cursor pagination (limit=2)
	page1Rec := doJSON(t, h, http.MethodGet, "/api/v1/images?limit=2", nil, cookie)
	require.Equal(t, http.StatusOK, page1Rec.Code, page1Rec.Body.String())
	var page1 struct {
		Items      []api.ImageSummaryResponse `json:"items"`
		NextCursor string                     `json:"next_cursor"`
	}
	require.NoError(t, json.Unmarshal(page1Rec.Body.Bytes(), &page1))
	assert.NotContains(t, page1Rec.Body.String(), "total_count")
	require.Len(t, page1.Items, 2)
	assert.Equal(t, img3.ID.String(), page1.Items[0].ID)
	assert.Equal(t, img2.ID.String(), page1.Items[1].ID)
	assert.NotEmpty(t, page1.NextCursor)

	page2Rec := doJSON(t, h, http.MethodGet, "/api/v1/images?limit=2&cursor="+page1.NextCursor, nil, cookie)
	require.Equal(t, http.StatusOK, page2Rec.Code, page2Rec.Body.String())
	var page2 struct {
		Items      []api.ImageSummaryResponse `json:"items"`
		NextCursor string                     `json:"next_cursor"`
	}
	require.NoError(t, json.Unmarshal(page2Rec.Body.Bytes(), &page2))
	require.Len(t, page2.Items, 1)
	assert.Equal(t, img1.ID.String(), page2.Items[0].ID)
	assert.Empty(t, page2.NextCursor)
	assert.True(t, page2.Items[0].HasThumbnail)
	require.NotNil(t, page2.Items[0].ThumbHash)
	assert.Equal(t, "1QcSHQRnh493V4dIh4eXh1h4kJ", *page2.Items[0].ThumbHash)
	assert.Equal(t, 3, page2.Items[0].TagCount)
	require.NotNil(t, page2.Items[0].Rating)
	assert.Equal(t, "rating:g", *page2.Items[0].Rating)

	// 2. AND + NOT tag filters (including repeated exploded params)
	filterRec := doJSON(t, h, http.MethodGet, "/api/v1/images?tags=1girl&tags=hatsune_miku", nil, cookie)
	require.Equal(t, http.StatusOK, filterRec.Code, filterRec.Body.String())
	var filtered struct {
		Items      []api.ImageSummaryResponse `json:"items"`
		TotalCount int64                      `json:"total_count"`
	}
	require.NoError(t, json.Unmarshal(filterRec.Body.Bytes(), &filtered))
	require.Len(t, filtered.Items, 1)
	assert.Equal(t, img1.ID.String(), filtered.Items[0].ID)

	excludeAllRec := doJSON(t, h, http.MethodGet, "/api/v1/images?tags=1girl&exclude_tags=hatsune_miku&exclude_tags=hakurei_reimu", nil, cookie)
	require.Equal(t, http.StatusOK, excludeAllRec.Code, excludeAllRec.Body.String())
	require.NoError(t, json.Unmarshal(excludeAllRec.Body.Bytes(), &filtered))
	assert.Empty(t, filtered.Items)

	// 3. Free-text query matches both tag name (space->underscore) and filename
	qTagRec := doJSON(t, h, http.MethodGet, "/api/v1/images?q=hatsune%20miku", nil, cookie)
	require.Equal(t, http.StatusOK, qTagRec.Code)
	require.NoError(t, json.Unmarshal(qTagRec.Body.Bytes(), &filtered))
	require.Len(t, filtered.Items, 1)
	assert.Equal(t, img1.ID.String(), filtered.Items[0].ID)

	qFileRec := doJSON(t, h, http.MethodGet, "/api/v1/images?q=landscape", nil, cookie)
	require.Equal(t, http.StatusOK, qFileRec.Code)
	require.NoError(t, json.Unmarshal(qFileRec.Body.Bytes(), &filtered))
	require.Len(t, filtered.Items, 1)
	assert.Equal(t, img3.ID.String(), filtered.Items[0].ID)

	// 4. Tagged / untagged filter
	untaggedRec := doJSON(t, h, http.MethodGet, "/api/v1/images?tagged=untagged", nil, cookie)
	require.Equal(t, http.StatusOK, untaggedRec.Code)
	require.NoError(t, json.Unmarshal(untaggedRec.Body.Bytes(), &filtered))
	require.Len(t, filtered.Items, 1)
	assert.Equal(t, img3.ID.String(), filtered.Items[0].ID)

	// 5. Filename sort
	sortRec := doJSON(t, h, http.MethodGet, "/api/v1/images?sort=filename", nil, cookie)
	require.Equal(t, http.StatusOK, sortRec.Code)
	require.NoError(t, json.Unmarshal(sortRec.Body.Bytes(), &filtered))
	require.Len(t, filtered.Items, 3)
	assert.Equal(t, "a_reimu.png", filtered.Items[0].OriginalFilename)
	assert.Equal(t, "b_miku.png", filtered.Items[1].OriginalFilename)
	assert.Equal(t, "c_landscape.png", filtered.Items[2].OriginalFilename)
}

func TestAPI_ListImagesShuffleWithSeedAndPagination(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	cookie := loginTestUser(t, h)

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	expectedIDs := make(map[string]struct{}, 10)
	for i := range 10 {
		img := seedTestImage(t, harness, store, "img_"+strconv.Itoa(i)+".png", 4, 4, base.Add(time.Duration(i)*time.Minute), false)
		expectedIDs[img.ID.String()] = struct{}{}
	}

	fetchAll := func(seed string, limit int) []string {
		var ids []string
		cursor := ""
		for range 20 {
			u := "/api/v1/images?sort=shuffle&seed=" + seed + "&limit=" + strconv.Itoa(limit)
			if cursor != "" {
				u += "&cursor=" + cursor
			}
			rec := doJSON(t, h, http.MethodGet, u, nil, cookie)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var resp struct {
				Items      []api.ImageSummaryResponse `json:"items"`
				NextCursor string                     `json:"next_cursor"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
			for _, item := range resp.Items {
				ids = append(ids, item.ID)
			}
			if resp.NextCursor == "" {
				break
			}
			cursor = resp.NextCursor
		}
		return ids
	}

	// Deterministic across repeated requests and identical whether fetched in 1 page or paginated.
	seedAFull := fetchAll("seed-alpha", 20)
	seedAPaged := fetchAll("seed-alpha", 3)
	require.Len(t, seedAFull, 10)
	assert.Equal(t, seedAFull, seedAPaged)

	seen := make(map[string]struct{}, len(seedAPaged))
	for _, id := range seedAPaged {
		seen[id] = struct{}{}
	}
	assert.Equal(t, expectedIDs, seen)

	// A different seed produces a different ordering.
	seedBFull := fetchAll("seed-beta", 20)
	require.Len(t, seedBFull, 10)
	assert.NotEqual(t, seedAFull, seedBFull)
}

func TestAPI_SafeModeFiltering(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	cookie := loginTestUser(t, h)
	ctx := context.Background()

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	imgG := seedTestImage(t, harness, store, "general.png", 4, 4, base.Add(1*time.Minute), false)
	imgS := seedTestImage(t, harness, store, "sensitive.png", 4, 4, base.Add(2*time.Minute), false)
	imgE := seedTestImage(t, harness, store, "explicit.png", 4, 4, base.Add(3*time.Minute), false)
	imgUnrated := seedTestImage(t, harness, store, "unrated.png", 4, 4, base.Add(4*time.Minute), false)

	emb := make([]float32, 1024)
	emb[0] = 1.0
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   imgG.ID,
		ModelID:   "test-model",
		Tags:      []db.PredictedTagInput{{Name: "rating:g", Category: db.TagCategoryRating, Confidence: 0.95}},
		Embedding: emb,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   imgS.ID,
		ModelID:   "test-model",
		Tags:      []db.PredictedTagInput{{Name: "rating:s", Category: db.TagCategoryRating, Confidence: 0.95}},
		Embedding: emb,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   imgE.ID,
		ModelID:   "test-model",
		Tags:      []db.PredictedTagInput{{Name: "rating:e", Category: db.TagCategoryRating, Confidence: 0.95}},
		Embedding: emb,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   imgUnrated.ID,
		ModelID:   "test-model",
		Tags:      []db.PredictedTagInput{{Name: "1girl", Category: db.TagCategoryGeneral, Confidence: 0.95}},
		Embedding: emb,
	}))

	// Library list with safe_mode=true returns only rating:g.
	safeRec := doJSON(t, h, http.MethodGet, "/api/v1/images?safe_mode=true", nil, cookie)
	require.Equal(t, http.StatusOK, safeRec.Code, safeRec.Body.String())
	var listResp struct {
		Items []api.ImageSummaryResponse `json:"items"`
	}
	require.NoError(t, json.Unmarshal(safeRec.Body.Bytes(), &listResp))
	require.Len(t, listResp.Items, 1)
	assert.Equal(t, imgG.ID.String(), listResp.Items[0].ID)

	// Similar images with safe_mode=true returns only rating:g.
	simRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+imgS.ID.String()+"/similar?safe_mode=true", nil, cookie)
	require.Equal(t, http.StatusOK, simRec.Code, simRec.Body.String())
	var simResp struct {
		Items []api.SimilarImageResponse `json:"items"`
	}
	require.NoError(t, json.Unmarshal(simRec.Body.Bytes(), &simResp))
	require.Len(t, simResp.Items, 1)
	assert.Equal(t, imgG.ID.String(), simResp.Items[0].ID)
}

func TestAPI_ImageDetailFileDeleteTagsAndSimilar(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		HTTP: config.HTTPConfig{EnableAPI: true},
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	cookie := loginTestUser(t, h)

	ctx := context.Background()

	now := time.Now().UTC()
	adminImg := seedTestImage(t, harness, store, "admin_art.png", 4, 4, now.Add(-2*time.Minute), true)
	userImg := seedTestImage(t, harness, store, "user_art.png", 4, 4, now.Add(-1*time.Minute), false)
	otherImg := seedTestImage(t, harness, store, "other_art.png", 4, 4, now, false)

	// File endpoint: thumbnail returns WebP variant, preview falls back to original with no-cache, download sets attachment, ETag returns 304
	thumbRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+adminImg.ID.String()+"/file?variant=thumbnail", nil, cookie)
	require.Equal(t, http.StatusOK, thumbRec.Code)
	assert.Equal(t, "image/webp", thumbRec.Header().Get("Content-Type"))
	assert.Equal(t, "WEBP-THUMB-BYTES", thumbRec.Body.String())
	etag := thumbRec.Header().Get("ETag")
	require.NotEmpty(t, etag)

	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/images/"+adminImg.ID.String()+"/file?variant=thumbnail", nil)
	req304.RemoteAddr = "192.0.2.10:12345"
	req304.AddCookie(cookie)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	h.ServeHTTP(rec304, req304)
	assert.Equal(t, http.StatusNotModified, rec304.Code)

	fallbackRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String()+"/file?variant=preview", nil, cookie)
	require.Equal(t, http.StatusOK, fallbackRec.Code)
	assert.Equal(t, "image/png", fallbackRec.Header().Get("Content-Type"))
	assert.Equal(t, "private, no-cache", fallbackRec.Header().Get("Cache-Control"))

	dlRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String()+"/file?variant=original&download=true", nil, cookie)
	require.Equal(t, http.StatusOK, dlRec.Code)
	assert.Contains(t, dlRec.Header().Get("Content-Disposition"), "attachment")
	assert.Contains(t, dlRec.Header().Get("Content-Disposition"), "user_art.png")

	// Detail endpoint returns metadata, variants, and tags
	detailRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+adminImg.ID.String(), nil, cookie)
	require.Equal(t, http.StatusOK, detailRec.Code)
	var detail api.ImageDetailResponse
	require.NoError(t, json.Unmarshal(detailRec.Body.Bytes(), &detail))
	assert.False(t, detail.HasEmbedding)
	require.NotNil(t, detail.ThumbHash)
	assert.Equal(t, "1QcSHQRnh493V4dIh4eXh1h4kJ", *detail.ThumbHash)
	require.Len(t, detail.Variants, 1)

	// Manual tag add preserves existing category when omitted, and remove tombstones by tag_id
	embAdmin := make([]float32, 1024)
	embAdmin[0] = 1.0
	embUser := make([]float32, 1024)
	embUser[0] = 0.9
	embUser[1] = 0.1
	embOther := make([]float32, 1024)
	embOther[2] = 1.0

	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID: adminImg.ID,
		ModelID: "test-model",
		Tags: []db.PredictedTagInput{
			{Name: "hatsune_miku", Category: db.TagCategoryCharacter, Confidence: 0.95},
			{Name: "1girl", Category: db.TagCategoryGeneral, Confidence: 0.90},
		},
		Embedding: embAdmin,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   userImg.ID,
		ModelID:   "test-model",
		Tags:      []db.PredictedTagInput{{Name: "solo", Category: db.TagCategoryGeneral, Confidence: 0.8}},
		Embedding: embUser,
	}))
	require.NoError(t, harness.TagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   otherImg.ID,
		ModelID:   "test-model",
		Tags:      []db.PredictedTagInput{{Name: "scenery", Category: db.TagCategoryGeneral, Confidence: 0.8}},
		Embedding: embOther,
	}))

	// Add existing character tag "hatsune miku" to userImg WITHOUT specifying category -> should keep "character"!
	addTagRec := doJSON(t, h, http.MethodPost, "/api/v1/images/"+userImg.ID.String()+"/tags", map[string]string{
		"name": "Hatsune Miku",
	}, cookie)
	require.Equal(t, http.StatusOK, addTagRec.Code, addTagRec.Body.String())
	var tagsResp struct {
		Tags []api.ImageTagResponse `json:"tags"`
	}
	require.NoError(t, json.Unmarshal(addTagRec.Body.Bytes(), &tagsResp))
	var mikuTagID int64
	for _, tg := range tagsResp.Tags {
		if tg.Name == "hatsune_miku" {
			mikuTagID = tg.TagID
			assert.Equal(t, db.TagCategoryCharacter, tg.Category)
			assert.Equal(t, db.TagSourceManualAdded, tg.Source)
		}
	}
	require.NotZero(t, mikuTagID)

	// Remove tag by ID
	remTagRec := doJSON(t, h, http.MethodDelete, "/api/v1/images/"+userImg.ID.String()+"/tags/"+strconv.FormatInt(mikuTagID, 10), nil, cookie)
	require.Equal(t, http.StatusOK, remTagRec.Code, remTagRec.Body.String())
	require.NoError(t, json.Unmarshal(remTagRec.Body.Bytes(), &tagsResp))
	for _, tg := range tagsResp.Tags {
		assert.NotEqual(t, mikuTagID, tg.TagID)
	}

	// Similar images: userImg should rank adminImg before otherImg
	simRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String()+"/similar", nil, cookie)
	require.Equal(t, http.StatusOK, simRec.Code, simRec.Body.String())
	var simResp struct {
		Items        []api.SimilarImageResponse `json:"items"`
		HasEmbedding bool                       `json:"has_embedding"`
	}
	require.NoError(t, json.Unmarshal(simRec.Body.Bytes(), &simResp))
	assert.True(t, simResp.HasEmbedding)
	require.Len(t, simResp.Items, 2)
	assert.Equal(t, adminImg.ID.String(), simResp.Items[0].ID)
	require.NotNil(t, simResp.Items[0].ThumbHash)
	assert.Equal(t, "1QcSHQRnh493V4dIh4eXh1h4kJ", *simResp.Items[0].ThumbHash)
	assert.Greater(t, simResp.Items[0].Similarity, simResp.Items[1].Similarity)

	// Soft-delete image (204): file remains in storage and moves to trash
	userReader, err := store.Open(userImg.StoragePath)
	require.NoError(t, err)
	require.NoError(t, userReader.Close())

	okDel := doJSON(t, h, http.MethodDelete, "/api/v1/images/"+userImg.ID.String(), nil, cookie)
	assert.Equal(t, http.StatusNoContent, okDel.Code)

	// File still exists on storage and can still be served for trash thumbnails
	userReader, err = store.Open(userImg.StoragePath)
	require.NoError(t, err)
	require.NoError(t, userReader.Close())

	// Detail endpoint returns 404 for trashed image
	assert.Equal(t, http.StatusNotFound, doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String(), nil, cookie).Code)

	// Library list excludes trashed image
	listRec := doJSON(t, h, http.MethodGet, "/api/v1/images", nil, cookie)
	require.Equal(t, http.StatusOK, listRec.Code)
	var listResp struct {
		Items []api.ImageSummaryResponse `json:"items"`
	}
	require.NoError(t, json.Unmarshal(listRec.Body.Bytes(), &listResp))
	for _, item := range listResp.Items {
		assert.NotEqual(t, userImg.ID.String(), item.ID)
	}

	// Similar images excludes trashed image
	simAfterTrash := doJSON(t, h, http.MethodGet, "/api/v1/images/"+adminImg.ID.String()+"/similar", nil, cookie)
	require.Equal(t, http.StatusOK, simAfterTrash.Code)
	var simAfterResp struct {
		Items []api.SimilarImageResponse `json:"items"`
	}
	require.NoError(t, json.Unmarshal(simAfterTrash.Body.Bytes(), &simAfterResp))
	for _, item := range simAfterResp.Items {
		assert.NotEqual(t, userImg.ID.String(), item.ID)
	}

	// Trash list includes trashed image
	trashRec := doJSON(t, h, http.MethodGet, "/api/v1/trash/images", nil, cookie)
	require.Equal(t, http.StatusOK, trashRec.Code, trashRec.Body.String())
	var trashResp struct {
		Items      []api.TrashedImageResponse `json:"items"`
		TotalCount int64                      `json:"total_count"`
	}
	require.NoError(t, json.Unmarshal(trashRec.Body.Bytes(), &trashResp))
	assert.Equal(t, int64(1), trashResp.TotalCount)
	require.Len(t, trashResp.Items, 1)
	assert.Equal(t, userImg.ID.String(), trashResp.Items[0].ID)

	// Permanently deleting an active image returns 404
	assert.Equal(t, http.StatusNotFound, doJSON(t, h, http.MethodDelete, "/api/v1/trash/images/"+adminImg.ID.String(), nil, cookie).Code)

	// Restore image (204) -> reappears in library and leaves trash
	restoreRec := doJSON(t, h, http.MethodPost, "/api/v1/trash/images/"+userImg.ID.String()+"/restore", nil, cookie)
	assert.Equal(t, http.StatusNoContent, restoreRec.Code)
	assert.Equal(t, http.StatusOK, doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String(), nil, cookie).Code)

	// Trash both userImg and adminImg, permanently delete userImg, then empty trash
	require.Equal(t, http.StatusNoContent, doJSON(t, h, http.MethodDelete, "/api/v1/images/"+userImg.ID.String(), nil, cookie).Code)
	require.Equal(t, http.StatusNoContent, doJSON(t, h, http.MethodDelete, "/api/v1/images/"+adminImg.ID.String(), nil, cookie).Code)

	permDelRec := doJSON(t, h, http.MethodDelete, "/api/v1/trash/images/"+userImg.ID.String(), nil, cookie)
	assert.Equal(t, http.StatusNoContent, permDelRec.Code)
	_, err = store.Open(userImg.StoragePath)
	assert.ErrorIs(t, err, storage.ErrBlobNotFound)

	emptyRec := doJSON(t, h, http.MethodDelete, "/api/v1/trash/images", nil, cookie)
	require.Equal(t, http.StatusOK, emptyRec.Code, emptyRec.Body.String())
	var emptyResp struct {
		DeletedCount int64 `json:"deleted_count"`
	}
	require.NoError(t, json.Unmarshal(emptyRec.Body.Bytes(), &emptyResp))
	assert.Equal(t, int64(1), emptyResp.DeletedCount)
	_, err = store.Open(adminImg.StoragePath)
	assert.ErrorIs(t, err, storage.ErrBlobNotFound)
}
