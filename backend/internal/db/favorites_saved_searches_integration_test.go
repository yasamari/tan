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

func TestPostgresIntegration_FavoritesSavedSearchesAndBatchOps(t *testing.T) {
	testURL := os.Getenv("TAN_TEST_DATABASE_URL")
	if testURL == "" {
		t.Skip("TAN_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	handle, err := Open(ctx, config.Config{DB: config.DBConfig{URL: testURL}})
	require.NoError(t, err)

	_, err = Migrate(ctx, handle.Bun)
	require.NoError(t, err)

	truncateAll := func() {
		_, _ = handle.Bun.NewRaw(`TRUNCATE saved_searches, deleted_blobs, gallery_dl_archive, import_credentials, image_validations, image_tag_suppressions, image_tags, image_embeddings, image_variants, image_posts, images, posts, authors, import_runs, import_sources RESTART IDENTITY CASCADE`).Exec(context.Background())
	}
	truncateAll()

	imageRepo := NewImageRepository(handle.Bun)
	postRepo := NewPostRepository(handle.Bun)
	tagRepo := NewTagRepository(handle.Bun)
	savedSearchRepo := NewSavedSearchRepository(handle.Bun)

	t.Cleanup(func() {
		truncateAll()
		_ = handle.Close()
	})

	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	// Create a 2-page post plus a standalone image.
	postTitle := "冬のミク特集"
	post, err := postRepo.UpsertPost(ctx, &Post{
		ID:         uuid.Must(uuid.NewV7()),
		Site:       "pixiv",
		ExternalID: "123450001",
		SourceURL:  "https://www.pixiv.net/artworks/123450001",
		Title:      &postTitle,
		PostedAt:   &base,
	})
	require.NoError(t, err)

	thumb := "1QcSHQRnh493V4dIh4eXh1h4kJ"
	imgP0 := &Image{
		ID:               uuid.Must(uuid.NewV7()),
		OriginalFilename: "post_p0.png",
		StoragePath:      "originals/11/22/sha_post_p0.png",
		MimeType:         "image/png",
		SizeBytes:        1024,
		SHA256:           "sha_post_p0",
		ThumbHash:        &thumb,
		CreatedAt:        base.Add(1 * time.Minute),
	}
	imgP1 := &Image{
		ID:               uuid.Must(uuid.NewV7()),
		OriginalFilename: "post_p1.png",
		StoragePath:      "originals/11/22/sha_post_p1.png",
		MimeType:         "image/png",
		SizeBytes:        2048,
		SHA256:           "sha_post_p1",
		ThumbHash:        &thumb,
		CreatedAt:        base.Add(2 * time.Minute),
	}
	imgSolo := &Image{
		ID:               uuid.Must(uuid.NewV7()),
		OriginalFilename: "solo_rin.png",
		StoragePath:      "originals/33/44/sha_solo_rin.png",
		MimeType:         "image/png",
		SizeBytes:        4096,
		SHA256:           "sha_solo_rin",
		ThumbHash:        &thumb,
		CreatedAt:        base.Add(3 * time.Minute),
	}
	for _, img := range []*Image{imgP0, imgP1, imgSolo} {
		require.NoError(t, imageRepo.CreateImage(ctx, img))
	}
	require.NoError(t, postRepo.LinkImagePost(ctx, &ImagePostLink{
		ImageID:   imgP0.ID,
		PostID:    post.ID,
		PageIndex: 0,
	}))
	require.NoError(t, postRepo.LinkImagePost(ctx, &ImagePostLink{
		ImageID:   imgP1.ID,
		PostID:    post.ID,
		PageIndex: 1,
	}))

	// 1. Batch manual tag update + suppression verification against SaveAutoTaggingResult.
	updatedTagsCount, err := tagRepo.BatchUpdateManualImageTags(
		ctx,
		[]uuid.UUID{imgP0.ID, imgP1.ID, imgSolo.ID},
		[]BatchTagAddInput{
			{Name: "rating:g", Category: TagCategoryRating},
			{Name: "winter_theme", Category: TagCategoryGeneral},
		},
		[]string{"bad_auto_tag"},
	)
	require.NoError(t, err)
	assert.Equal(t, int64(3), updatedTagsCount)

	emb := make([]float32, 1024)
	emb[0] = 1
	require.NoError(t, tagRepo.SaveAutoTaggingResult(ctx, SaveAutoTaggingParams{
		ImageID: imgP1.ID,
		ModelID: "pixai-test",
		Tags: []PredictedTagInput{
			{Name: "bad_auto_tag", Category: TagCategoryGeneral, Confidence: 0.99},
			{Name: "hatsune_miku", Category: TagCategoryCharacter, Confidence: 0.95},
		},
		Embedding: emb,
	}))
	p1Tags, err := tagRepo.ListImageTags(ctx, imgP1.ID)
	require.NoError(t, err)
	p1TagNames := make([]string, 0, len(p1Tags))
	for _, tg := range p1Tags {
		p1TagNames = append(p1TagNames, tg.Name)
	}
	assert.Contains(t, p1TagNames, "winter_theme")
	assert.Contains(t, p1TagNames, "hatsune_miku")
	assert.NotContains(t, p1TagNames, "bad_auto_tag", "batch-removed tag must stay suppressed after auto-tagging")

	// 2. Favorite page 1 of the 2-page post AND imgSolo, then verify keyset pagination and post-grouped filtering!
	favAt1, err := imageRepo.SetImageFavorite(ctx, imgP1.ID, true)
	require.NoError(t, err)
	require.NotNil(t, favAt1)

	time.Sleep(10 * time.Millisecond)
	favAt2, err := imageRepo.SetImageFavorite(ctx, imgSolo.ID, true)
	require.NoError(t, err)
	require.NotNil(t, favAt2)

	favCount, err := imageRepo.CountFavoriteImages(ctx, true)
	require.NoError(t, err)
	assert.Equal(t, int64(2), favCount)

	// Keyset pagination on FavoritesOnly + LibrarySortFavoritedNewest (limit=1 -> page 1 = imgSolo, page 2 = imgP1).
	page1, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		FavoritesOnly: true,
		Sort:          LibrarySortFavoritedNewest,
		Limit:         1,
	})
	require.NoError(t, err)
	require.Len(t, page1.Items, 1)
	assert.Equal(t, imgSolo.ID, page1.Items[0].ID)
	require.NotNil(t, page1.Items[0].FavoritedAt)
	require.NotNil(t, page1.NextCursor)

	page2, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		FavoritesOnly: true,
		Sort:          LibrarySortFavoritedNewest,
		Cursor:        page1.NextCursor,
		Limit:         1,
	})
	require.NoError(t, err)
	require.Len(t, page2.Items, 1)
	assert.Equal(t, imgP1.ID, page2.Items[0].ID)
	assert.Nil(t, page2.NextCursor)

	// Grouped-by-post query with FavoritesOnly=true finds the multi-page post even when page 1 (not page 0) was favorited!
	groupedFavs, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		FavoritesOnly: true,
		GroupByPost:   true,
		Sort:          LibrarySortFavoritedNewest,
		Limit:         10,
	})
	require.NoError(t, err)
	assert.Len(t, groupedFavs.Items, 2)

	// Grouped-by-post query with FavoritesOnly=false and Sort=favorited_newest must STILL rank the 2-page post
	// using page 1's favorited_at (ahead of any unfavorited standalone post), even though page 0 is unfavorited!
	imgUnfav := &Image{
		ID:               uuid.Must(uuid.NewV7()),
		OriginalFilename: "unfav_newest.png",
		StoragePath:      "originals/55/66/sha_unfav_newest.png",
		MimeType:         "image/png",
		SizeBytes:        512,
		SHA256:           "sha_unfav_newest",
		ThumbHash:        &thumb,
		CreatedAt:        base.Add(10 * time.Minute),
	}
	require.NoError(t, imageRepo.CreateImage(ctx, imgUnfav))

	groupedAllByFav, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		FavoritesOnly: false,
		GroupByPost:   true,
		Sort:          LibrarySortFavoritedNewest,
		Limit:         10,
	})
	require.NoError(t, err)
	require.Len(t, groupedAllByFav.Items, 3)
	assert.Equal(t, imgSolo.ID, groupedAllByFav.Items[0].ID)
	assert.Equal(t, imgP1.ID, groupedAllByFav.Items[1].ID, "post with favorited page 1 must rank ahead of unfavorited image")
	assert.Equal(t, imgUnfav.ID, groupedAllByFav.Items[2].ID)
	require.NoError(t, imageRepo.DeleteImage(ctx, imgUnfav.ID))

	// Favoriting both pages of the same post still counts as 1 favorited artwork (total 2 with imgSolo).
	_, err = imageRepo.SetImageFavorite(ctx, imgP0.ID, true)
	require.NoError(t, err)
	groupedFavCount, err := imageRepo.CountFavoriteImages(ctx, false)
	require.NoError(t, err)
	assert.Equal(t, int64(2), groupedFavCount)
	_, err = imageRepo.SetImageFavorite(ctx, imgP0.ID, false)
	require.NoError(t, err)

	// 3. SavedSearchRepository CRUD, Reorder, and post-grouped PreviewLibraryFilter with PGroonga query matching post title!
	ssA, err := savedSearchRepo.CreateSavedSearch(ctx, &SavedSearch{
		Name:          "冬のミク検索",
		Query:         "冬のミク",
		Sort:          LibrarySortNewest,
		FavoritesOnly: false,
	})
	require.NoError(t, err)
	assert.Equal(t, 0, ssA.Position)

	ssB, err := savedSearchRepo.CreateSavedSearch(ctx, &SavedSearch{
		Name:          "お気に入りすべて",
		Tags:          []string{"winter_theme"},
		FavoritesOnly: true,
		Sort:          LibrarySortFavoritedNewest,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, ssB.Position)

	previewA, err := imageRepo.PreviewLibraryFilter(ctx, LibraryFilter{
		Query: ssA.Query,
		Sort:  ssA.Sort,
	}, 4)
	require.NoError(t, err)
	assert.Equal(t, int64(1), previewA.MatchCount, "2-page post matching PGroonga title counts as 1 post-grouped artwork")
	require.Len(t, previewA.SampleImages, 1)
	assert.Equal(t, imgP0.ID, previewA.SampleImages[0].ID)

	reordered, err := savedSearchRepo.ReorderSavedSearches(ctx, []uuid.UUID{ssB.ID, ssA.ID})
	require.NoError(t, err)
	require.Len(t, reordered, 2)
	assert.Equal(t, ssB.ID, reordered[0].ID)
	assert.Equal(t, 0, reordered[0].Position)
	assert.Equal(t, ssA.ID, reordered[1].ID)
	assert.Equal(t, 1, reordered[1].Position)

	// 4. BatchTrash, auto-rejection restore override, and BatchDeleteTrashedImages post orphan cleanup + outbox!
	require.NoError(t, imageRepo.TrashImageWithReason(ctx, imgSolo.ID, DeletedReasonValidationNotPainting))
	restoredRecords, err := imageRepo.BatchRestoreImagesWithReasons(ctx, []uuid.UUID{imgSolo.ID})
	require.NoError(t, err)
	require.Len(t, restoredRecords, 1)
	assert.Equal(t, DeletedReasonValidationNotPainting, restoredRecords[0].PreviousReason)

	reloadedSolo, err := imageRepo.GetImageByID(ctx, imgSolo.ID)
	require.NoError(t, err)
	assert.True(t, reloadedSolo.ValidationOverride, "restoring auto-rejected image in batch must set validation_override=TRUE")

	trashedCount, err := imageRepo.BatchTrashImages(ctx, []uuid.UUID{imgP0.ID, imgP1.ID}, DeletedReasonManual)
	require.NoError(t, err)
	assert.Equal(t, int64(2), trashedCount)

	deletedCount, blobPaths, err := imageRepo.BatchDeleteTrashedImages(ctx, []uuid.UUID{imgP0.ID, imgP1.ID})
	require.NoError(t, err)
	assert.Equal(t, int64(2), deletedCount)
	assert.ElementsMatch(t, []string{imgP0.StoragePath, imgP1.StoragePath}, blobPaths)

	// Post must be cleaned up automatically once all its linked pages are permanently deleted!
	_, err = postRepo.GetPostByID(ctx, post.ID)
	assert.ErrorIs(t, err, ErrNotFound)

	pendingBlobs, err := imageRepo.ListDeletedBlobs(ctx, 50)
	require.NoError(t, err)
	assert.Contains(t, pendingBlobs, imgP0.StoragePath)
	assert.Contains(t, pendingBlobs, imgP1.StoragePath)
}
