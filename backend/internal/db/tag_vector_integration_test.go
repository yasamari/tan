package db

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/config"
)

func TestPostgresIntegration_TagsAndVectorChord(t *testing.T) {
	dsn := os.Getenv("TAN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TAN_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	handle, err := Open(ctx, config.Config{DB: config.DBConfig{URL: dsn}})
	require.NoError(t, err)
	defer func() { _ = handle.Close() }()

	_, err = Migrate(ctx, handle.Bun)
	require.NoError(t, err)

	var extVersion string
	require.NoError(t, handle.Pool.QueryRow(ctx, `SELECT extversion FROM pg_extension WHERE extname = 'vchord'`).Scan(&extVersion))
	assert.Equal(t, "1.5.0", extVersion)

	imgRepo := NewImageRepository(handle.Bun)
	tagRepo := NewTagRepository(handle.Bun)
	vecRepo := NewVectorIndexRepository(handle.Bun)

	img1ID, err := uuid.NewV7()
	require.NoError(t, err)
	img2ID, err := uuid.NewV7()
	require.NoError(t, err)

	for _, id := range []uuid.UUID{img1ID, img2ID} {
		require.NoError(t, imgRepo.CreateImage(ctx, &Image{
			ID:               id,
			OriginalFilename: id.String() + ".png",
			StoragePath:      "originals/" + id.String() + ".png",
			MimeType:         "image/png",
			SizeBytes:        1234,
			SHA256:           id.String(),
			CreatedAt:        time.Now().UTC(),
		}))
	}
	t.Cleanup(func() {
		_ = imgRepo.DeleteImage(context.Background(), img1ID)
		_ = imgRepo.DeleteImage(context.Background(), img2ID)
	})

	emb1 := make([]float32, 1024)
	emb1[0] = 1.0
	emb2 := make([]float32, 1024)
	emb2[1] = 1.0

	// 1. Initial auto tagging
	require.NoError(t, tagRepo.SaveAutoTaggingResult(ctx, SaveAutoTaggingParams{
		ImageID: img1ID,
		ModelID: "yasamari/pixai-tagger-v1.0-onnx",
		Tags: []PredictedTagInput{
			{Name: "1girl", Category: TagCategoryGeneral, Confidence: 0.95},
			{Name: "solo", Category: TagCategoryGeneral, Confidence: 0.90},
			{Name: "old_auto_tag", Category: TagCategoryGeneral, Confidence: 0.45},
		},
		Embedding: emb1,
	}))
	require.NoError(t, tagRepo.SaveAutoTaggingResult(ctx, SaveAutoTaggingParams{
		ImageID: img2ID,
		ModelID: "yasamari/pixai-tagger-v1.0-onnx",
		Tags: []PredictedTagInput{
			{Name: "1boy", Category: TagCategoryGeneral, Confidence: 0.91},
		},
		Embedding: emb2,
	}))

	// 2. Manual deletion of "solo" and manual addition of "custom_manual_tag"
	tagsBeforeRemove, err := tagRepo.ListImageTags(ctx, img1ID)
	require.NoError(t, err)
	var soloTagID int64
	for _, tg := range tagsBeforeRemove {
		if tg.Name == "solo" {
			soloTagID = tg.TagID
		}
	}
	require.NotZero(t, soloTagID)
	require.NoError(t, tagRepo.RemoveManualImageTagByID(ctx, img1ID, soloTagID))
	require.NoError(t, tagRepo.AddManualImageTag(ctx, img1ID, "custom_manual_tag", TagCategoryArtist))

	// 3. Re-generate tags: "solo" must stay deleted, "custom_manual_tag" stays manual_added,
	//    "old_auto_tag" is cleaned up, "new_auto_tag" is inserted.
	require.NoError(t, tagRepo.SaveAutoTaggingResult(ctx, SaveAutoTaggingParams{
		ImageID: img1ID,
		ModelID: "yasamari/pixai-tagger-v1.0-onnx",
		Tags: []PredictedTagInput{
			{Name: "1girl", Category: TagCategoryGeneral, Confidence: 0.98},
			{Name: "solo", Category: TagCategoryGeneral, Confidence: 0.92},
			{Name: "new_auto_tag", Category: TagCategoryGeneral, Confidence: 0.70},
		},
		Embedding: emb1,
	}))

	tags, err := tagRepo.ListImageTags(ctx, img1ID)
	require.NoError(t, err)
	byName := make(map[string]ImageTagWithDetails, len(tags))
	for _, tg := range tags {
		byName[tg.Name] = tg
	}
	assert.Contains(t, byName, "1girl")
	assert.Contains(t, byName, "new_auto_tag")
	assert.Contains(t, byName, "custom_manual_tag")
	assert.Equal(t, TagSourceManualAdded, byName["custom_manual_tag"].Source)
	assert.NotContains(t, byName, "solo")
	assert.NotContains(t, byName, "old_auto_tag")

	// 4. VectorChord maintenance: non-forced skips when below 100k; forced performs CONCURRENTLY swap.
	checkRes, err := vecRepo.MaintainVectorIndex(ctx, false)
	require.NoError(t, err)
	assert.False(t, checkRes.Rebuilt)
	assert.Equal(t, "up_to_date", checkRes.Reason)

	forceRes, err := vecRepo.MaintainVectorIndex(ctx, true)
	require.NoError(t, err)
	assert.True(t, forceRes.Rebuilt)
	assert.Equal(t, "manual_force", forceRes.Reason)
	require.NotNil(t, forceRes.Status)
	assert.True(t, forceRes.Status.IndexExists)
	assert.True(t, forceRes.Status.IndexValid)
	assert.Equal(t, int64(2), forceRes.Status.IndexedRowCount)

	// 5. Cosine vector search query using VectorChord vchordrq index
	queryVec, err := FormatVector(emb1)
	require.NoError(t, err)
	var closestID uuid.UUID
	require.NoError(t, handle.Pool.QueryRow(ctx, `
		SELECT image_id
		FROM image_embeddings
		ORDER BY embedding <=> $1::vector
		LIMIT 1
	`, queryVec).Scan(&closestID))
	assert.Equal(t, img1ID, closestID)

	// 6. Exercise Bun-backed library, detail, similarity, and tag queries
	page, err := imgRepo.ListLibraryImages(ctx, LibraryFilter{
		Tags:        []string{"1girl"},
		ExcludeTags: []string{"1boy"},
		Query:       "new_auto",
		Tagged:      LibraryTaggedOnly,
		Sort:        LibrarySortNewest,
		Limit:       10,
	})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.Equal(t, img1ID, page.Items[0].ID)

	detail, err := imgRepo.GetImageDetail(ctx, img1ID)
	require.NoError(t, err)
	assert.Equal(t, img1ID, detail.Image.ID)

	similar, hasEmb, err := imgRepo.ListSimilarImages(ctx, img1ID, 10, false)
	require.NoError(t, err)
	assert.True(t, hasEmb)
	require.Len(t, similar, 1)
	assert.Equal(t, img2ID, similar[0].ID)

	tagList, err := tagRepo.ListTags(ctx, TagListFilter{
		Query:          "custom",
		OnlyUsed:       true,
		IncludeSamples: true,
		Limit:          10,
	})
	require.NoError(t, err)
	require.Len(t, tagList.Items, 1)
	assert.Equal(t, "custom_manual_tag", tagList.Items[0].Name)
	assert.Equal(t, []uuid.UUID{img1ID}, tagList.Items[0].SampleImageIDs)

	updatedTag, err := tagRepo.UpdateTagCategory(ctx, tagList.Items[0].ID, TagCategoryCopyright)
	require.NoError(t, err)
	assert.Equal(t, TagCategoryCopyright, updatedTag.Category)

	require.NoError(t, tagRepo.RemoveManualImageTagByID(ctx, img1ID, updatedTag.ID))
	tagsAfterRemove, err := tagRepo.ListImageTags(ctx, img1ID)
	require.NoError(t, err)
	for _, tg := range tagsAfterRemove {
		assert.NotEqual(t, updatedTag.ID, tg.TagID)
	}

	require.NoError(t, imgRepo.DeleteImage(ctx, img2ID))
	_, err = imgRepo.GetImageDetail(ctx, img2ID)
	require.ErrorIs(t, err, ErrNotFound)
}
