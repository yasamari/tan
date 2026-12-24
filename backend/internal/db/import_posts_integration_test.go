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

func TestPostgresIntegration_AuthorsPostsTrashOutboxAndArchive(t *testing.T) {
	testURL := os.Getenv("TAN_TEST_DATABASE_URL")
	if testURL == "" {
		t.Skip("TAN_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	handle, err := Open(ctx, config.Config{DB: config.DBConfig{URL: testURL}})
	require.NoError(t, err)
	defer func() { _ = handle.Close() }()

	_, err = Migrate(ctx, handle.Bun)
	require.NoError(t, err)

	imageRepo := NewImageRepository(handle.Bun)
	postRepo := NewPostRepository(handle.Bun)
	tagRepo := NewTagRepository(handle.Bun)
	importRepo := NewImportRepository(handle.Bun)

	t.Cleanup(func() {
		_, _ = handle.Bun.NewRaw(`TRUNCATE deleted_blobs, gallery_dl_archive, import_credentials, image_validations, image_tag_suppressions, image_tags, image_embeddings, image_variants, image_posts, images, posts, authors, import_runs, import_sources RESTART IDENTITY CASCADE`).Exec(context.Background())
	})

	// 1. UpsertAuthor links a canonical artist tag and preserves tag_id when handle changes.
	oldHandle := "old_handle"
	oldName := "Old Name"
	oldURL := "https://x.com/old_handle"
	a1, err := postRepo.UpsertAuthor(ctx, &Author{
		Site:       "twitter",
		ExternalID: "1999999999999999999",
		Name:       &oldName,
		Handle:     &oldHandle,
		URL:        &oldURL,
	}, "twitter:old_handle")
	require.NoError(t, err)
	require.NotNil(t, a1.TagID)
	canonicalTagID := *a1.TagID

	newHandle := "new_handle"
	newName := "星野アキラ"
	newURL := "https://x.com/new_handle"
	a2, err := postRepo.UpsertAuthor(ctx, &Author{
		Site:       "twitter",
		ExternalID: "1999999999999999999",
		Name:       &newName,
		Handle:     &newHandle,
		URL:        &newURL,
	}, "twitter:new_handle")
	require.NoError(t, err)
	assert.Equal(t, a1.ID, a2.ID)
	require.NotNil(t, a2.TagID)
	assert.Equal(t, canonicalTagID, *a2.TagID, "handle change must preserve original canonical artist tag_id")
	require.NotNil(t, a2.Handle)
	assert.Equal(t, "new_handle", *a2.Handle)

	// 2. UpsertPost + GetPostByID hydrates normalized Author via Relation("Author").
	twPostedAt := time.Date(2025, 1, 10, 12, 0, 0, 0, time.UTC)
	twTitle := "夜空の少女"
	twCaption := "冬の星空を描きました"
	twPost, err := postRepo.UpsertPost(ctx, &Post{
		ID:         uuid.Must(uuid.NewV7()),
		Site:       "twitter",
		ExternalID: "2134976828456763424",
		SourceURL:  "https://x.com/new_handle/status/2134976828456763424",
		Title:      &twTitle,
		Caption:    &twCaption,
		AuthorID:   &a2.ID,
		PostedAt:   &twPostedAt,
	})
	require.NoError(t, err)

	pxPostedAt := time.Date(2024, 6, 1, 9, 0, 0, 0, time.UTC)
	pxPost, err := postRepo.UpsertPost(ctx, &Post{
		ID:         uuid.Must(uuid.NewV7()),
		Site:       "pixiv",
		ExternalID: "98765432",
		SourceURL:  "https://www.pixiv.net/artworks/98765432",
		PostedAt:   &pxPostedAt,
	})
	require.NoError(t, err)

	loadedPost, err := postRepo.GetPostByID(ctx, twPost.ID)
	require.NoError(t, err)
	require.NotNil(t, loadedPost.Author)
	assert.Equal(t, "new_handle", *loadedPost.Author.Handle)
	assert.Equal(t, "星野アキラ", *loadedPost.Author.Name)

	// 3. Create two content-addressed images, link both to twPost (page 0 & 1), AND link img1 also to pxPost (multi-source!).
	img1 := &Image{
		ID:               uuid.Must(uuid.NewV7()),
		OriginalFilename: "p0.png",
		StoragePath:      "originals/aa/bb/shap0.png",
		MimeType:         "image/png",
		SizeBytes:        100,
		SHA256:           "sha-p0",
		CreatedAt:        time.Now().UTC(),
	}
	img2 := &Image{
		ID:               uuid.Must(uuid.NewV7()),
		OriginalFilename: "p1.png",
		StoragePath:      "originals/aa/bb/shap1.png",
		MimeType:         "image/png",
		SizeBytes:        100,
		SHA256:           "sha-p1",
		CreatedAt:        time.Now().UTC().Add(time.Second),
	}
	require.NoError(t, imageRepo.CreateImage(ctx, img1))
	require.NoError(t, imageRepo.CreateImage(ctx, img2))
	require.NoError(t, postRepo.LinkImagePost(ctx, &ImagePostLink{ImageID: img1.ID, PostID: twPost.ID, PageIndex: 0}))
	require.NoError(t, postRepo.LinkImagePost(ctx, &ImagePostLink{ImageID: img2.ID, PostID: twPost.ID, PageIndex: 1}))
	require.NoError(t, postRepo.LinkImagePost(ctx, &ImagePostLink{ImageID: img1.ID, PostID: pxPost.ID, PageIndex: 0}))

	found, err := imageRepo.GetImageBySHA256(ctx, "sha-p0")
	require.NoError(t, err)
	assert.Equal(t, img1.ID, found.ID)

	foundPage, err := imageRepo.GetImageByPostPage(ctx, twPost.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, img1.ID, foundPage.ID)

	// Multi-source ListImagePosts returns both Twitter and Pixiv posts.
	linkedPosts, err := postRepo.ListImagePosts(ctx, img1.ID)
	require.NoError(t, err)
	require.Len(t, linkedPosts, 2)

	// Fast-path group_by=post returns only the cover page (img1) with post_image_count = 2.
	stacked, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		GroupBy: LibraryGroupPost,
		Sort:    LibrarySortNewest,
		Limit:   10,
	})
	require.NoError(t, err)
	require.Len(t, stacked.Items, 1)
	assert.Equal(t, img1.ID, stacked.Items[0].ID)
	assert.Equal(t, 2, stacked.Items[0].PostImageCount)

	// Filtering by post_id returns all pages of that post in page_index ASC order even when group_by=post.
	postPage1, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		GroupBy: LibraryGroupPost,
		PostID:  &twPost.ID,
		Sort:    LibrarySortNewest,
		Limit:   1,
	})
	require.NoError(t, err)
	require.Len(t, postPage1.Items, 1)
	assert.Equal(t, img1.ID, postPage1.Items[0].ID)
	require.NotNil(t, postPage1.NextCursor)
	postPage2, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		GroupBy: LibraryGroupPost,
		PostID:  &twPost.ID,
		Sort:    LibrarySortNewest,
		Cursor:  postPage1.NextCursor,
		Limit:   1,
	})
	require.NoError(t, err)
	require.Len(t, postPage2.Items, 1)
	assert.Equal(t, img2.ID, postPage2.Items[0].ID)
	assert.Nil(t, postPage2.NextCursor)

	// LinkImagePost syncs images.posted_at to LEAST(posted_at) across linked posts:
	// img1 has both twPostedAt (2025-01-10) and pxPostedAt (2024-06-01) -> 2024-06-01; img2 has 2025-01-10.
	postedPage1, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		Sort:  LibrarySortPostedNewest,
		Limit: 1,
	})
	require.NoError(t, err)
	require.Len(t, postedPage1.Items, 1)
	assert.Equal(t, img2.ID, postedPage1.Items[0].ID, "newer posted_at must come first in posted_newest")
	require.NotNil(t, postedPage1.NextCursor)
	postedPage2, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{
		Sort:   LibrarySortPostedNewest,
		Cursor: postedPage1.NextCursor,
		Limit:  1,
	})
	require.NoError(t, err)
	require.Len(t, postedPage2.Items, 1)
	assert.Equal(t, img1.ID, postedPage2.Items[0].ID)

	// PGroonga full-text search matches post title, post caption, and author display name.
	for _, q := range []string{"夜空の少女", "冬の星空", "星野アキラ"} {
		res, err := imageRepo.ListLibraryImages(ctx, LibraryFilter{Query: q, Limit: 10})
		require.NoError(t, err)
		assert.Len(t, res.Items, 2, "expected PGroonga match for query %q", q)
	}

	// Variant spec_version filtering detects outdated variants when minSpecVersion is bumped.
	require.NoError(t, imageRepo.UpdateImageThumbHash(ctx, img1.ID, "thumbhash1"))
	require.NoError(t, imageRepo.UpsertImageVariant(ctx, &ImageVariant{
		ID:          uuid.Must(uuid.NewV7()),
		ImageID:     img1.ID,
		Kind:        VariantKindThumbnail,
		SpecVersion: 1,
		StoragePath: "variants/thumbnail/aa/bb/shap0.webp",
		MimeType:    "image/webp",
		SizeBytes:   50,
		Width:       100,
		Height:      100,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}))
	missingV1, err := imageRepo.ListImageIDsMissingVariants(ctx, []string{VariantKindThumbnail}, 1, nil, 10)
	require.NoError(t, err)
	assert.NotContains(t, missingV1, img1.ID)
	missingV2, err := imageRepo.ListImageIDsMissingVariants(ctx, []string{VariantKindThumbnail}, 2, nil, 10)
	require.NoError(t, err)
	assert.Contains(t, missingV2, img1.ID)

	// 4. Active source exclusivity prevents two concurrent queued/running runs for the same source.
	src, err := importRepo.CreateSource(ctx, &ImportSource{
		Name:            "Test Source",
		Site:            "generic",
		URL:             "https://example.com/gallery",
		Enabled:         true,
		IntervalMinutes: 60,
	})
	require.NoError(t, err)
	run1, err := importRepo.CreateRun(ctx, &ImportRun{
		SourceID:  &src.ID,
		Trigger:   ImportTriggerPeriodic,
		TargetURL: src.URL,
		Status:    ImportStatusRunning,
	})
	require.NoError(t, err)
	_, err = importRepo.CreateRun(ctx, &ImportRun{
		SourceID:  &src.ID,
		Trigger:   ImportTriggerManualSource,
		TargetURL: src.URL,
		Status:    ImportStatusQueued,
	})
	assert.ErrorIs(t, err, ErrActiveImportRunExists)
	run1.Status = ImportStatusCompleted
	require.NoError(t, importRepo.UpdateRun(ctx, run1))

	// 5. Attach canonical artist tag by TagID via SaveSourceTags and additive AddSourceTags.
	require.NoError(t, tagRepo.SaveSourceTags(ctx, img1.ID, TagSourceMetadata, []PredictedTagInput{
		{TagID: canonicalTagID},
	}))
	require.NoError(t, tagRepo.AddSourceTags(ctx, img1.ID, TagSourceMetadata, []PredictedTagInput{
		{Name: "pixiv:other", Category: TagCategoryArtist},
	}))
	img1Tags, err := tagRepo.ListImageTags(ctx, img1.ID)
	require.NoError(t, err)
	require.Len(t, img1Tags, 2)

	// 6. RecordArchiveEntry is idempotent, and import_credentials supports encrypted upsert/list/delete.
	require.NoError(t, importRepo.RecordArchiveEntry(ctx, "twitter:2134976828456763424_1"))
	require.NoError(t, importRepo.RecordArchiveEntry(ctx, "twitter:2134976828456763424_1"))

	savedCred, err := importRepo.UpsertCredential(ctx, &ImportCredential{
		Name:             "pixiv",
		Site:             "pixiv",
		HasCookie:        false,
		OptionKeys:       []string{"refresh-token"},
		EncryptedPayload: []byte("encrypted-bytes"),
	})
	require.NoError(t, err)
	creds, err := importRepo.ListCredentials(ctx)
	require.NoError(t, err)
	require.Len(t, creds, 1)
	assert.Equal(t, []string{"refresh-token"}, creds[0].OptionKeys)
	require.NoError(t, importRepo.DeleteCredential(ctx, savedCred.ID))
	credsAfterDel, err := importRepo.ListCredentials(ctx)
	require.NoError(t, err)
	assert.Empty(t, credsAfterDel)

	// 7. Permanently deleting img1 removes orphaned pxPost while keeping twPost (still used by img2).
	require.NoError(t, imageRepo.TrashImageWithReason(ctx, img1.ID, DeletedReasonValidationReal))
	delPaths, err := imageRepo.DeleteTrashedImage(ctx, img1.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"originals/aa/bb/shap0.png", "variants/thumbnail/aa/bb/shap0.webp"}, delPaths)

	_, err = postRepo.GetPostByID(ctx, pxPost.ID)
	assert.ErrorIs(t, err, ErrNotFound, "orphaned single-image post must be deleted")
	_, err = postRepo.GetPostByID(ctx, twPost.ID)
	require.NoError(t, err, "shared post still referenced by img2 must remain")

	// Trash img2 and test PurgeExpiredTrash (onlyAutoRejected=true purges expired auto-rejected items).
	require.NoError(t, imageRepo.TrashImageWithReason(ctx, img2.ID, DeletedReasonValidationNotPainting))
	// Cutoff in the past should not purge a just-trashed item.
	purgedNone, _, err := imageRepo.PurgeExpiredTrash(ctx, time.Now().UTC().Add(-time.Hour), true)
	require.NoError(t, err)
	assert.Equal(t, int64(0), purgedNone)

	// Cutoff in the future purges img2, cleans up orphaned twPost, and records deleted_blobs.
	emptied, emptyPaths, err := imageRepo.PurgeExpiredTrash(ctx, time.Now().UTC().Add(time.Hour), true)
	require.NoError(t, err)
	assert.Equal(t, int64(1), emptied)
	assert.Equal(t, []string{"originals/aa/bb/shap1.png"}, emptyPaths)

	_, err = postRepo.GetPostByID(ctx, twPost.ID)
	assert.ErrorIs(t, err, ErrNotFound, "orphaned post must be cleaned up when last image is permanently deleted")

	pending, err := imageRepo.ListDeletedBlobs(ctx, 100)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{
		"originals/aa/bb/shap0.png",
		"variants/thumbnail/aa/bb/shap0.webp",
		"originals/aa/bb/shap1.png",
	}, pending)

	// Re-uploading the exact same SHA-256 original before DrainDeletedBlobs runs clears its
	// deleted_blobs outbox row so the newly recreated file can never be deleted by a later drain.
	recreated := &Image{
		ID:               uuid.Must(uuid.NewV7()),
		OriginalFilename: "p0-reupload.png",
		StoragePath:      "originals/aa/bb/shap0.png",
		MimeType:         "image/png",
		SizeBytes:        100,
		SHA256:           "sha-p0",
		CreatedAt:        time.Now().UTC(),
	}
	require.NoError(t, imageRepo.CreateImage(ctx, recreated))
	pendingAfterReupload, err := imageRepo.ListDeletedBlobs(ctx, 100)
	require.NoError(t, err)
	assert.NotContains(t, pendingAfterReupload, "originals/aa/bb/shap0.png")

	require.NoError(t, imageRepo.AckDeletedBlobs(ctx, pendingAfterReupload))
	pendingAfterAck, err := imageRepo.ListDeletedBlobs(ctx, 100)
	require.NoError(t, err)
	assert.Empty(t, pendingAfterAck)
}
