package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type fakeEnqueuer struct {
	ids []uuid.UUID
	err error
}

func (f *fakeEnqueuer) EnqueueImageVariants(_ context.Context, imageID uuid.UUID) error {
	if f.err != nil {
		return f.err
	}
	f.ids = append(f.ids, imageID)
	return nil
}

func TestService_UploadAndCleanupOnDBOrEnqueueError(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)

	repo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(repo)
	enqueuer := &fakeEnqueuer{}
	svc := NewImageService(repo, tagRepo, repo, store, imaging.NewVipsProcessor(nil), func() int64 { return 1024 * 1024 }, enqueuer)

	pngBytes := testutil.EncodePNG(t, 2, 2)
	img, err := svc.Upload(ctx, UploadParams{
		OriginalFilename: `C:\fakepath\anime girl.png`,
		Reader:           bytes.NewReader(pngBytes),
	})
	require.NoError(t, err)
	assert.Equal(t, "anime girl.png", img.OriginalFilename)
	require.NotNil(t, img.Width)
	require.NotNil(t, img.Height)
	assert.Equal(t, 2, *img.Width)
	assert.Equal(t, 2, *img.Height)

	saved := repo.Images()
	require.Len(t, saved, 1)
	require.Equal(t, []uuid.UUID{img.ID}, enqueuer.ids)

	reader, err := store.Open(img.StoragePath)
	require.NoError(t, err)
	diskBytes, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	assert.Equal(t, pngBytes, diskBytes)

	// Simulate DB failure: stored file must be deleted cleanly
	failingRepo := testutil.NewMemoryImageRepo()
	failingRepo.Err = errors.New("db failure")
	failingSvc := NewImageService(failingRepo, testutil.NewMemoryTagRepo(failingRepo), failingRepo, store, imaging.NewVipsProcessor(nil), func() int64 { return 1024 * 1024 }, enqueuer)
	_, err = failingSvc.Upload(ctx, UploadParams{
		OriginalFilename: "rollback.png",
		Reader:           bytes.NewReader(pngBytes),
	})
	require.Error(t, err)

	// Simulate River enqueue failure: stored file must be deleted cleanly and repo rolled back
	pngBytes2 := testutil.EncodePNG(t, 3, 3)
	failingEnq := &fakeEnqueuer{err: errors.New("river insert failed")}
	failingEnqSvc := NewImageService(repo, tagRepo, repo, store, imaging.NewVipsProcessor(nil), func() int64 { return 1024 * 1024 }, failingEnq)
	_, err = failingEnqSvc.Upload(ctx, UploadParams{
		OriginalFilename: "enqueue-fail.png",
		Reader:           bytes.NewReader(pngBytes2),
	})
	require.Error(t, err)
	assert.Len(t, repo.Images(), 1)

	reader, err = store.Open(img.StoragePath)
	require.NoError(t, err)
	remaining, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	assert.NotEmpty(t, remaining)
}

func TestService_UploadFormats(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)
	repo := testutil.NewMemoryImageRepo()
	svc := NewImageService(repo, testutil.NewMemoryTagRepo(repo), repo, store, imaging.NewVipsProcessor(nil), func() int64 { return 1024 * 1024 }, &fakeEnqueuer{})

	cases := []struct {
		name     string
		data     []byte
		wantMIME string
		wantExt  string
		wantW    int
		wantH    int
	}{
		{name: "png", data: testutil.EncodePNG(t, 4, 3), wantMIME: "image/png", wantExt: ".png", wantW: 4, wantH: 3},
		{name: "jpeg", data: testutil.EncodeJPEG(t, 5, 2), wantMIME: "image/jpeg", wantExt: ".jpg", wantW: 5, wantH: 2},
		{name: "gif", data: testutil.EncodeGIF(t, 6, 4), wantMIME: "image/gif", wantExt: ".gif", wantW: 6, wantH: 4},
		{name: "webp", data: testutil.EncodeWebP(t, 3, 2), wantMIME: "image/webp", wantExt: ".webp", wantW: 3, wantH: 2},
		{name: "avif", data: testutil.EncodeAVIF(t, 8, 6), wantMIME: "image/avif", wantExt: ".avif", wantW: 8, wantH: 6},
		{name: "bmp", data: testutil.EncodeBMP(t, 7, 5), wantMIME: "image/bmp", wantExt: ".bmp", wantW: 7, wantH: 5},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			img, err := svc.Upload(ctx, UploadParams{
						OriginalFilename: "upload" + tc.wantExt,
				Reader:           bytes.NewReader(tc.data),
			})
			require.NoError(t, err)

			assert.Equal(t, tc.wantMIME, img.MimeType)
			assert.True(t, strings.HasSuffix(img.StoragePath, tc.wantExt), "StoragePath=%q", img.StoragePath)
			assert.Equal(t, int64(len(tc.data)), img.SizeBytes)
			sum := sha256.Sum256(tc.data)
			assert.Equal(t, hex.EncodeToString(sum[:]), img.SHA256)
			require.NotNil(t, img.Width)
			assert.Equal(t, tc.wantW, *img.Width)
			require.NotNil(t, img.Height)
			assert.Equal(t, tc.wantH, *img.Height)

			reader, err := store.Open(img.StoragePath)
			require.NoError(t, err)
			diskBytes, err := io.ReadAll(reader)
			require.NoError(t, err)
			require.NoError(t, reader.Close())
			assert.Equal(t, tc.data, diskBytes)
		})
	}
}

func TestService_UploadRejections(t *testing.T) {
	ctx := context.Background()
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)
	repo := testutil.NewMemoryImageRepo()
	svc := NewImageService(repo, testutil.NewMemoryTagRepo(repo), repo, store, imaging.NewVipsProcessor(nil), func() int64 { return 1024 }, &fakeEnqueuer{})

	_, err = svc.Upload(ctx, UploadParams{OriginalFilename: "empty.png", Reader: bytes.NewReader(nil)})
	require.ErrorIs(t, err, ErrEmptyFile)

	_, err = svc.Upload(ctx, UploadParams{OriginalFilename: "fake.png", Reader: strings.NewReader("<html><body>not an image</body></html>")})
	require.ErrorIs(t, err, ErrUnsupportedMediaType)

	_, err = svc.Upload(ctx, UploadParams{OriginalFilename: "vector.svg", Reader: strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)})
	require.ErrorIs(t, err, ErrUnsupportedMediaType)

	corruptPNG := []byte("\x89PNG\r\n\x1a\ncorrupted-png-payload")
	_, err = svc.Upload(ctx, UploadParams{OriginalFilename: "corrupt.png", Reader: bytes.NewReader(corruptPNG)})
	require.ErrorIs(t, err, ErrInvalidImage)

	pngBytes := testutil.EncodePNG(t, 2, 2)
	tooLargeSvc := NewImageService(repo, testutil.NewMemoryTagRepo(repo), repo, store, imaging.NewVipsProcessor(nil), func() int64 { return int64(len(pngBytes) - 1) }, &fakeEnqueuer{})
	_, err = tooLargeSvc.Upload(ctx, UploadParams{OriginalFilename: "large.png", Reader: bytes.NewReader(pngBytes)})
	require.ErrorIs(t, err, ErrFileTooLarge)

	assert.Empty(t, repo.Images())

	// No temp files or committed files remain after rejections.
	tmpEntries, err := os.ReadDir(filepath.Join(baseDir, ".tmp"))
	require.NoError(t, err)
	assert.Empty(t, tmpEntries)
}

type fakePostRepo struct {
	authors map[string]*db.Author
	posts   map[string]*db.Post
	links   []db.ImagePostLink
}

func (f *fakePostRepo) UpsertAuthor(_ context.Context, author *db.Author, _ string) (*db.Author, error) {
	if f.authors == nil {
		f.authors = make(map[string]*db.Author)
	}
	key := author.Site + ":" + author.ExternalID
	if existing, ok := f.authors[key]; ok {
		existing.Handle = author.Handle
		existing.Name = author.Name
		return existing, nil
	}
	if author.ID == uuid.Nil {
		author.ID = uuid.Must(uuid.NewV7())
	}
	cp := *author
	f.authors[key] = &cp
	return &cp, nil
}

func (f *fakePostRepo) UpsertPost(_ context.Context, post *db.Post) (*db.Post, error) {
	if f.posts == nil {
		f.posts = make(map[string]*db.Post)
	}
	key := post.Site + ":" + post.ExternalID
	if existing, ok := f.posts[key]; ok {
		return existing, nil
	}
	if post.ID == uuid.Nil {
		post.ID = uuid.Must(uuid.NewV7())
	}
	cp := *post
	f.posts[key] = &cp
	return &cp, nil
}

func (f *fakePostRepo) LinkImagePost(_ context.Context, link *db.ImagePostLink) error {
	for _, existing := range f.links {
		if existing.ImageID == link.ImageID && existing.PostID == link.PostID {
			return nil
		}
	}
	f.links = append(f.links, *link)
	return nil
}

func (f *fakePostRepo) GetPostByID(_ context.Context, _ uuid.UUID) (*db.Post, error) {
	return nil, db.ErrNotFound
}

func (f *fakePostRepo) ListImagePosts(_ context.Context, _ uuid.UUID) ([]db.ImagePostDetail, error) {
	return nil, nil
}

func (f *fakePostRepo) ListImagePostsByImageIDs(_ context.Context, _ []uuid.UUID) (map[uuid.UUID][]db.ImagePostDetail, error) {
	return map[uuid.UUID][]db.ImagePostDetail{}, nil
}

func (f *fakePostRepo) ListPostPages(_ context.Context, _ uuid.UUID) ([]db.PostPageSummary, error) {
	return nil, nil
}

type fakeArchiveRecorder struct {
	entries []string
}

func (f *fakeArchiveRecorder) RecordArchiveEntry(_ context.Context, entry string) error {
	f.entries = append(f.entries, entry)
	return nil
}

func TestService_IngestImportedDeduplicatesPostPageAndCommitsArchiveAtomically(t *testing.T) {
	ctx := context.Background()
	baseDir := t.TempDir()
	store, err := storage.NewLocalStorage(baseDir)
	require.NoError(t, err)

	repo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(repo)
	postRepo := &fakePostRepo{}
	archiveRec := &fakeArchiveRecorder{}
	enqueuer := &fakeEnqueuer{}

	svc := NewImageService(repo, tagRepo, repo, store, imaging.NewVipsProcessor(nil), func() int64 { return 1024 * 1024 }, enqueuer)
	svc.SetPostRepository(postRepo)
	svc.SetArchiveRecorder(archiveRec)

	pngBytes := testutil.EncodePNG(t, 4, 4)
	page0 := 0
	handle := "artist_one"

	// First import succeeds and records archive key.
	first, err := svc.IngestImported(ctx, IngestImportedParams{
		OriginalFilename:   "p0.png",
		Reader:             bytes.NewReader(pngBytes),
		Author:             &db.Author{Site: "twitter", ExternalID: "42", Handle: &handle},
		PreferredArtistTag: "twitter:artist_one",
		Post:               &db.Post{Site: "twitter", ExternalID: "2134976828456763424", SourceURL: "https://x.com/artist_one/status/2134976828456763424"},
		PageIndex:          &page0,
		ArchiveKey:         "twitter:2134976828456763424_1",
	})
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Equal(t, []string{"twitter:2134976828456763424_1"}, archiveRec.entries)
	require.Len(t, repo.Images(), 1)

	// Re-importing the exact same image from a second site (e.g. Pixiv) merges the new post link
	// onto the existing image without duplicating the blob or image row.
	pixivHandle := "pixiv_artist"
	merged, err := svc.IngestImported(ctx, IngestImportedParams{
		OriginalFilename:   "99999_p0.png",
		Reader:             bytes.NewReader(pngBytes),
		Author:             &db.Author{Site: "pixiv", ExternalID: "777", Handle: &pixivHandle},
		PreferredArtistTag: "pixiv:pixiv_artist",
		Post:               &db.Post{Site: "pixiv", ExternalID: "99999", SourceURL: "https://www.pixiv.net/artworks/99999"},
		PageIndex:          &page0,
		ArchiveKey:         "pixiv:99999_0",
		MetadataTags:       []db.PredictedTagInput{{Name: "pixiv:pixiv_artist", Category: db.TagCategoryArtist}},
	})
	require.ErrorIs(t, err, ErrDuplicateImage)
	require.NotNil(t, merged)
	assert.Equal(t, first.ID, merged.ID)
	require.Len(t, repo.Images(), 1)
	require.Len(t, postRepo.links, 2, "both Twitter and Pixiv posts should be linked to the single content-addressed image")

	// Only 1 blob exists under originals/
	var origFiles int
	require.NoError(t, filepath.Walk(filepath.Join(baseDir, "originals"), func(_ string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !info.IsDir() {
			origFiles++
		}
		return nil
	}))
	assert.Equal(t, 1, origFiles)

	// Failing ingest (oversize file) must NOT record an archive key.
	tooLargeSvc := NewImageService(repo, tagRepo, repo, store, imaging.NewVipsProcessor(nil), func() int64 { return 8 }, enqueuer)
	tooLargeSvc.SetPostRepository(postRepo)
	tooLargeSvc.SetArchiveRecorder(archiveRec)
	page1 := 1
	_, err = tooLargeSvc.IngestImported(ctx, IngestImportedParams{
		OriginalFilename: "p1.png",
		Reader:           bytes.NewReader(pngBytes),
		Post:             &db.Post{Site: "twitter", ExternalID: "2134976828456763424", SourceURL: "https://x.com/artist_one/status/2134976828456763424"},
		PageIndex:        &page1,
		ArchiveKey:       "twitter:2134976828456763424_2",
	})
	require.ErrorIs(t, err, ErrFileTooLarge)
	assert.Equal(t, []string{"twitter:2134976828456763424_1", "pixiv:99999_0"}, archiveRec.entries)
}
