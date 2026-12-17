package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

func registerTestUser(t *testing.T, h http.Handler, username string) *http.Cookie {
	t.Helper()
	rec := doJSON(t, h, http.MethodPost, "/api/v1/auth/register", map[string]string{
		"username": username,
		"password": "super-secret-password",
	})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	cookie := findCookie(rec.Result().Cookies(), "tan_session")
	require.NotNil(t, cookie)
	return cookie
}

func seedTestImage(
	t *testing.T,
	harness *testHarness,
	store storage.Store,
	userID uuid.UUID,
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

	stored, err := store.SaveOriginal(id, bytes.NewReader(pngBytes), 1024*1024)
	require.NoError(t, err)

	img := &db.Image{
		ID:               id,
		UserID:           userID,
		OriginalFilename: filename,
		StoragePath:      stored.RelativePath,
		MimeType:         stored.MimeType,
		SizeBytes:        stored.SizeBytes,
		SHA256:           stored.SHA256,
		Width:            stored.Width,
		Height:           stored.Height,
		CreatedAt:        createdAt.UTC(),
	}
	require.NoError(t, harness.ImageRepo.CreateImage(ctx, img))

	if withThumbnail {
		require.NoError(t, harness.ImageRepo.UpdateImageThumbHash(ctx, img.ID, "1QcSHQRnh493V4dIh4eXh1h4kJ"))
		relPath, sizeBytes, err := store.SaveVariant(db.VariantKindThumbnail, img.SHA256, img.ID, ".webp", func(tmpPath string) error {
			return os.WriteFile(tmpPath, []byte("WEBP-THUMB-BYTES"), 0o640)
		})
		require.NoError(t, err)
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
		AllowRegistration: true,
		EnableAPI:         true,
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	// Unauthenticated returns 401
	require.Equal(t, http.StatusUnauthorized, doJSON(t, h, http.MethodGet, "/api/v1/images", nil).Code)

	cookie := registerTestUser(t, h, "alice")
	alice, err := harness.AuthRepo.GetUserByUsername(context.Background(), "alice")
	require.NoError(t, err)

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	img1 := seedTestImage(t, harness, store, alice.ID, "b_miku.png", 4, 4, base.Add(1*time.Minute), true)
	img2 := seedTestImage(t, harness, store, alice.ID, "a_reimu.png", 8, 8, base.Add(2*time.Minute), false)
	img3 := seedTestImage(t, harness, store, alice.ID, "c_landscape.png", 12, 12, base.Add(3*time.Minute), false)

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
		TotalCount int64                      `json:"total_count"`
	}
	require.NoError(t, json.Unmarshal(page1Rec.Body.Bytes(), &page1))
	assert.Equal(t, int64(3), page1.TotalCount)
	require.Len(t, page1.Items, 2)
	assert.Equal(t, img3.ID.String(), page1.Items[0].ID)
	assert.Equal(t, img2.ID.String(), page1.Items[1].ID)
	assert.NotEmpty(t, page1.NextCursor)

	page2Rec := doJSON(t, h, http.MethodGet, "/api/v1/images?limit=2&cursor="+page1.NextCursor, nil, cookie)
	require.Equal(t, http.StatusOK, page2Rec.Code, page2Rec.Body.String())
	var page2 struct {
		Items      []api.ImageSummaryResponse `json:"items"`
		NextCursor string                     `json:"next_cursor"`
		TotalCount int64                      `json:"total_count"`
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
	assert.Equal(t, int64(1), filtered.TotalCount)
	require.Len(t, filtered.Items, 1)
	assert.Equal(t, img1.ID.String(), filtered.Items[0].ID)

	excludeAllRec := doJSON(t, h, http.MethodGet, "/api/v1/images?tags=1girl&exclude_tags=hatsune_miku&exclude_tags=hakurei_reimu", nil, cookie)
	require.Equal(t, http.StatusOK, excludeAllRec.Code, excludeAllRec.Body.String())
	require.NoError(t, json.Unmarshal(excludeAllRec.Body.Bytes(), &filtered))
	assert.Equal(t, int64(0), filtered.TotalCount)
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

func TestAPI_ImageDetailFileDeleteTagsAndSimilar(t *testing.T) {
	harness := setupTestRouter(t, config.Config{
		AllowRegistration: true,
		EnableAPI:         true,
	})
	h := harness.Router.Handler
	store, err := do.Invoke[storage.Store](harness.Injector)
	require.NoError(t, err)

	adminCookie := registerTestUser(t, h, "adminuser")
	userCookie := registerTestUser(t, h, "normaluser")

	ctx := context.Background()
	adminUser, err := harness.AuthRepo.GetUserByUsername(ctx, "adminuser")
	require.NoError(t, err)
	normalUser, err := harness.AuthRepo.GetUserByUsername(ctx, "normaluser")
	require.NoError(t, err)
	harness.ImageRepo.SetUsername(adminUser.ID, adminUser.Username)
	harness.ImageRepo.SetUsername(normalUser.ID, normalUser.Username)

	now := time.Now().UTC()
	adminImg := seedTestImage(t, harness, store, adminUser.ID, "admin_art.png", 4, 4, now.Add(-2*time.Minute), true)
	userImg := seedTestImage(t, harness, store, normalUser.ID, "user_art.png", 4, 4, now.Add(-1*time.Minute), false)
	otherImg := seedTestImage(t, harness, store, adminUser.ID, "other_art.png", 4, 4, now, false)

	// File endpoint: thumbnail returns WebP variant, preview falls back to original with no-cache, download sets attachment, ETag returns 304
	thumbRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+adminImg.ID.String()+"/file?variant=thumbnail", nil, userCookie)
	require.Equal(t, http.StatusOK, thumbRec.Code)
	assert.Equal(t, "image/webp", thumbRec.Header().Get("Content-Type"))
	assert.Equal(t, "WEBP-THUMB-BYTES", thumbRec.Body.String())
	etag := thumbRec.Header().Get("ETag")
	require.NotEmpty(t, etag)

	req304 := httptest.NewRequest(http.MethodGet, "/api/v1/images/"+adminImg.ID.String()+"/file?variant=thumbnail", nil)
	req304.RemoteAddr = "192.0.2.10:12345"
	req304.AddCookie(userCookie)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	h.ServeHTTP(rec304, req304)
	assert.Equal(t, http.StatusNotModified, rec304.Code)

	fallbackRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String()+"/file?variant=preview", nil, userCookie)
	require.Equal(t, http.StatusOK, fallbackRec.Code)
	assert.Equal(t, "image/png", fallbackRec.Header().Get("Content-Type"))
	assert.Equal(t, "private, no-cache", fallbackRec.Header().Get("Cache-Control"))

	dlRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String()+"/file?variant=original&download=true", nil, userCookie)
	require.Equal(t, http.StatusOK, dlRec.Code)
	assert.Contains(t, dlRec.Header().Get("Content-Disposition"), "attachment")
	assert.Contains(t, dlRec.Header().Get("Content-Disposition"), "user_art.png")

	// Detail endpoint checks ownership for can_delete
	detailAsUserRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+adminImg.ID.String(), nil, userCookie)
	require.Equal(t, http.StatusOK, detailAsUserRec.Code)
	var detail api.ImageDetailResponse
	require.NoError(t, json.Unmarshal(detailAsUserRec.Body.Bytes(), &detail))
	assert.False(t, detail.CanDelete)
	assert.False(t, detail.HasEmbedding)
	require.NotNil(t, detail.UploadedBy)
	assert.Equal(t, "adminuser", *detail.UploadedBy)
	require.NotNil(t, detail.ThumbHash)
	assert.Equal(t, "1QcSHQRnh493V4dIh4eXh1h4kJ", *detail.ThumbHash)
	require.Len(t, detail.Variants, 1)

	detailAsAdminRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String(), nil, adminCookie)
	require.Equal(t, http.StatusOK, detailAsAdminRec.Code)
	require.NoError(t, json.Unmarshal(detailAsAdminRec.Body.Bytes(), &detail))
	assert.True(t, detail.CanDelete)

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
	}, userCookie)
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
	remTagRec := doJSON(t, h, http.MethodDelete, "/api/v1/images/"+userImg.ID.String()+"/tags/"+strconv.FormatInt(mikuTagID, 10), nil, userCookie)
	require.Equal(t, http.StatusOK, remTagRec.Code, remTagRec.Body.String())
	require.NoError(t, json.Unmarshal(remTagRec.Body.Bytes(), &tagsResp))
	for _, tg := range tagsResp.Tags {
		assert.NotEqual(t, mikuTagID, tg.TagID)
	}

	// Similar images: userImg should rank adminImg before otherImg
	simRec := doJSON(t, h, http.MethodGet, "/api/v1/images/"+userImg.ID.String()+"/similar", nil, userCookie)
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

	// Delete permissions: normaluser cannot delete adminImg (403)
	forbidDel := doJSON(t, h, http.MethodDelete, "/api/v1/images/"+adminImg.ID.String(), nil, userCookie)
	assert.Equal(t, http.StatusForbidden, forbidDel.Code)

	// Owner can delete userImg (204) and file disappears from disk
	userDiskPath, err := store.ResolvePath(userImg.StoragePath)
	require.NoError(t, err)
	_, err = os.Stat(userDiskPath)
	require.NoError(t, err)

	okDel := doJSON(t, h, http.MethodDelete, "/api/v1/images/"+userImg.ID.String(), nil, userCookie)
	assert.Equal(t, http.StatusNoContent, okDel.Code)
	_, err = os.Stat(userDiskPath)
	assert.ErrorIs(t, err, os.ErrNotExist)
}
