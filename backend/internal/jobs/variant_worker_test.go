package jobs

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.n16f.net/thumbhash"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type recordingTagEnqueuer struct {
	ids []uuid.UUID
}

func (r *recordingTagEnqueuer) EnqueueTagImage(_ context.Context, imageID uuid.UUID) error {
	r.ids = append(r.ids, imageID)
	return nil
}

func TestGenerateImageVariantsWorker_Work(t *testing.T) {
	ctx := context.Background()

	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)

	repo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(repo)
	enqueuer := &recordingTagEnqueuer{}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	processor := imaging.NewVipsProcessor(logger)
	worker := NewGenerateImageVariantsWorker(repo, store, processor, tagRepo, enqueuer, logger)

	imageID, err := uuid.NewV7()
	require.NoError(t, err)
	userID, err := uuid.NewV7()
	require.NoError(t, err)
	pngData := testutil.EncodePNG(t, 2000, 1000)

	stored := testutil.StoreOriginal(t, store, imageID, pngData)

	require.NoError(t, repo.CreateImage(ctx, &db.Image{
		ID:               imageID,
		UserID:           userID,
		OriginalFilename: "poster.png",
		StoragePath:      stored.StoragePath,
		MimeType:         stored.MimeType,
		SizeBytes:        stored.SizeBytes,
		SHA256:           stored.SHA256,
		Width:            &stored.Width,
		Height:           &stored.Height,
		CreatedAt:        time.Now().UTC(),
	}))

	job := &river.Job[GenerateImageVariantsArgs]{
		JobRow: &rivertype.JobRow{ID: 42},
		Args:   GenerateImageVariantsArgs{ImageID: imageID},
	}

	// First run creates both variants and enqueues tagging because no embedding exists yet.
	require.NoError(t, worker.Work(ctx, job))
	assert.Equal(t, []uuid.UUID{imageID}, enqueuer.ids)

	// Once tagged, regenerating variants does NOT re-enqueue tagging automatically.
	require.NoError(t, tagRepo.SaveAutoTaggingResult(ctx, db.SaveAutoTaggingParams{
		ImageID:   imageID,
		ModelID:   "pixai-test",
		Embedding: []float32{1, 0, 0},
	}))
	require.NoError(t, worker.Work(ctx, job))
	assert.Len(t, enqueuer.ids, 1)

	variants, err := repo.ListImageVariants(ctx, imageID)
	require.NoError(t, err)
	require.Len(t, variants, 2)

	byKind := make(map[string]db.ImageVariant, len(variants))
	for _, v := range variants {
		byKind[v.Kind] = v
		assert.Equal(t, "image/webp", v.MimeType)

		reader, err := store.Open(v.StoragePath)
		require.NoError(t, err)
		data, err := io.ReadAll(reader)
		require.NoError(t, err)
		require.NoError(t, reader.Close())
		mime, _, ok := imaging.DetectImage(data)
		assert.True(t, ok)
		assert.Equal(t, "image/webp", mime)
	}

	thumb := byKind[db.VariantKindThumbnail]
	assert.Equal(t, 400, thumb.Width)
	assert.Equal(t, 200, thumb.Height)

	prev := byKind[db.VariantKindPreview]
	assert.Equal(t, 1600, prev.Width)
	assert.Equal(t, 800, prev.Height)

	updatedImg, err := repo.GetImageByID(ctx, imageID)
	require.NoError(t, err)
	require.NotNil(t, updatedImg.ThumbHash)
	assert.NotEmpty(t, *updatedImg.ThumbHash)
	rawThumbHash, err := base64.StdEncoding.DecodeString(*updatedImg.ThumbHash)
	require.NoError(t, err)
	decodedThumb, err := thumbhash.DecodeImage(rawThumbHash)
	require.NoError(t, err)
	assert.Greater(t, decodedThumb.Bounds().Dx(), decodedThumb.Bounds().Dy())

	// Missing image ID should return a river.JobCancel error.
	missingID, err := uuid.NewV7()
	require.NoError(t, err)
	cancelErr := worker.Work(ctx, &river.Job[GenerateImageVariantsArgs]{
		JobRow: &rivertype.JobRow{ID: 43},
		Args:   GenerateImageVariantsArgs{ImageID: missingID},
	})
	var riverCancelErr *rivertype.JobCancelError
	require.ErrorAs(t, cancelErr, &riverCancelErr)
}
