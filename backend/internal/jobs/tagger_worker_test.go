package jobs

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/tagger"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type fakeTagger struct {
	result    *tagger.Result
	err       error
	lastImage []byte
}

func (f *fakeTagger) TagImage(_ context.Context, r io.Reader) (*tagger.Result, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	f.lastImage = data
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func (f *fakeTagger) ModelID() string {
	return "yasamari/pixai-tagger-v1.0-onnx"
}

func (f *fakeTagger) Shutdown() error {
	return nil
}

func TestTagImageWorker_Work_PreservesManualTagEdits(t *testing.T) {
	ctx := context.Background()

	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)

	imgRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imgRepo)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	processor := imaging.NewVipsProcessor(logger)

	imageID, err := uuid.NewV7()
	require.NoError(t, err)
	pngData := testutil.EncodePNG(t, 1200, 800)

	stored := testutil.StoreOriginal(t, store, imageID, pngData)

	require.NoError(t, imgRepo.CreateImage(ctx, &db.Image{
		ID:               imageID,
		OriginalFilename: "art.png",
		StoragePath:      stored.StoragePath,
		MimeType:         stored.MimeType,
		SizeBytes:        stored.SizeBytes,
		SHA256:           stored.SHA256,
		Width:            &stored.Width,
		Height:           &stored.Height,
		CreatedAt:        time.Now().UTC(),
	}))

	variantWorker := NewGenerateImageVariantsWorker(imgRepo, store, processor, tagRepo, &recordingTagEnqueuer{}, logger)
	require.NoError(t, variantWorker.Work(ctx, &river.Job[GenerateImageVariantsArgs]{
		JobRow: &rivertype.JobRow{ID: 1},
		Args:   GenerateImageVariantsArgs{ImageID: imageID},
	}))

	preview, err := imgRepo.GetImageVariant(ctx, imageID, db.VariantKindPreview)
	require.NoError(t, err)
	previewReader, err := store.Open(preview.StoragePath)
	require.NoError(t, err)
	expectedPreview, err := io.ReadAll(previewReader)
	require.NoError(t, err)
	require.NoError(t, previewReader.Close())

	fakeTaggerSvc := &fakeTagger{
		result: &tagger.Result{
			ModelID: "yasamari/pixai-tagger-v1.0-onnx",
			Tags: []tagger.PredictedTag{
				{Name: "1girl", Category: db.TagCategoryGeneral, Confidence: 0.95},
				{Name: "solo", Category: db.TagCategoryGeneral, Confidence: 0.88},
				{Name: "old_auto_tag", Category: db.TagCategoryGeneral, Confidence: 0.42},
			},
			Embedding: []float32{0.6, 0.8, 0},
		},
	}

	tagWorker := NewTagImageWorker(imgRepo, tagRepo, store, fakeTaggerSvc, logger)
	require.NoError(t, tagWorker.Work(ctx, &river.Job[TagImageArgs]{
		JobRow: &rivertype.JobRow{ID: 2},
		Args:   TagImageArgs{ImageID: imageID},
	}))
	assert.Equal(t, expectedPreview, fakeTaggerSvc.lastImage)

	// User manually deletes "solo" and manually adds "custom_manual_tag" (and promotes "1girl" or keeps it).
	tags, err := tagRepo.ListImageTags(ctx, imageID)
	require.NoError(t, err)
	var soloTagID int64
	for _, tag := range tags {
		if tag.Name == "solo" {
			soloTagID = tag.TagID
		}
	}
	require.NotZero(t, soloTagID)
	require.NoError(t, tagRepo.RemoveManualImageTagByID(ctx, imageID, soloTagID))
	require.NoError(t, tagRepo.AddManualImageTag(ctx, imageID, "custom_manual_tag", db.TagCategoryArtist))

	// Re-run tagger with updated predictions: "solo" still predicted, "old_auto_tag" gone, "new_auto_tag" added.
	fakeTaggerSvc.result = &tagger.Result{
		ModelID: "yasamari/pixai-tagger-v1.0-onnx",
		Tags: []tagger.PredictedTag{
			{Name: "1girl", Category: db.TagCategoryGeneral, Confidence: 0.97},
			{Name: "solo", Category: db.TagCategoryGeneral, Confidence: 0.91},
			{Name: "new_auto_tag", Category: db.TagCategoryGeneral, Confidence: 0.65},
		},
		Embedding: []float32{0, 0.6, 0.8},
	}

	require.NoError(t, tagWorker.Work(ctx, &river.Job[TagImageArgs]{
		JobRow: &rivertype.JobRow{ID: 3},
		Args:   TagImageArgs{ImageID: imageID},
	}))

	activeTags, err := tagRepo.ListImageTags(ctx, imageID)
	require.NoError(t, err)

	byName := make(map[string]db.ImageTagWithDetails, len(activeTags))
	for _, tg := range activeTags {
		byName[tg.Name] = tg
	}

	assert.Contains(t, byName, "1girl")
	assert.Contains(t, byName, "new_auto_tag")
	assert.Contains(t, byName, "custom_manual_tag")
	assert.Equal(t, db.TagSourceManualAdded, byName["custom_manual_tag"].Source)
	assert.NotContains(t, byName, "solo", "manually deleted tag must stay suppressed after regeneration")
	assert.NotContains(t, byName, "old_auto_tag", "stale auto tag must be cleaned up on regeneration")

	emb, ok := tagRepo.GetEmbedding(imageID)
	require.True(t, ok)
	assert.Equal(t, "[0,0.6,0.8]", emb.Embedding)

	// Missing image ID cancels the job cleanly.
	missingID, err := uuid.NewV7()
	require.NoError(t, err)
	cancelErr := tagWorker.Work(ctx, &river.Job[TagImageArgs]{
		JobRow: &rivertype.JobRow{ID: 4},
		Args:   TagImageArgs{ImageID: missingID},
	})
	var riverCancelErr *rivertype.JobCancelError
	require.ErrorAs(t, cancelErr, &riverCancelErr)
}

func TestTagImageWorker_MissingPreviewIsRetryable(t *testing.T) {
	ctx := context.Background()
	store, err := storage.NewLocalStorage(t.TempDir())
	require.NoError(t, err)

	imgRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imgRepo)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	imageID, err := uuid.NewV7()
	require.NoError(t, err)
	require.NoError(t, imgRepo.CreateImage(ctx, &db.Image{
		ID:               imageID,
		OriginalFilename: "pending.png",
		StoragePath:      "originals/pending.png",
		MimeType:         "image/png",
		SizeBytes:        100,
		SHA256:           "abc",
		CreatedAt:        time.Now().UTC(),
	}))

	worker := NewTagImageWorker(imgRepo, tagRepo, store, &fakeTagger{}, logger)
	err = worker.Work(ctx, &river.Job[TagImageArgs]{
		JobRow: &rivertype.JobRow{ID: 5},
		Args:   TagImageArgs{ImageID: imageID},
	})
	require.Error(t, err)
	var riverCancelErr *rivertype.JobCancelError
	assert.NotErrorAs(t, err, &riverCancelErr)
}
