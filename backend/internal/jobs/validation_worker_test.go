package jobs

import (
	"context"
	"errors"
	"image"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"github.com/yasamari/tan/backend/internal/classifier"
	"github.com/yasamari/tan/backend/internal/db"
	"github.com/yasamari/tan/backend/internal/imaging"
	"github.com/yasamari/tan/backend/internal/settings"
	"github.com/yasamari/tan/backend/internal/storage"
	"github.com/yasamari/tan/backend/internal/testutil"
)

type stubClassifierPipeline struct {
	realRes      *classifier.Result
	animeRes     *classifier.Result
	realCalls    int
	animeCalls   int
	realErr      error
	animeErr     error
}

func (s *stubClassifierPipeline) ClassifyReal(_ context.Context, _ image.Image) (*classifier.Result, error) {
	s.realCalls++
	if s.realErr != nil {
		return nil, s.realErr
	}
	return s.realRes, nil
}

func (s *stubClassifierPipeline) ClassifyAnime(_ context.Context, _ image.Image) (*classifier.Result, error) {
	s.animeCalls++
	if s.animeErr != nil {
		return nil, s.animeErr
	}
	return s.animeRes, nil
}

func (s *stubClassifierPipeline) Shutdown() error { return nil }

type stubValidationSettings struct {
	val settings.ValidationSettings
}

func (s stubValidationSettings) ValidationSettings() settings.ValidationSettings {
	return s.val
}

type stubValidationRepo struct {
	saved map[uuid.UUID]*db.ImageValidation
}

func (s *stubValidationRepo) UpsertImageValidation(_ context.Context, v *db.ImageValidation) error {
	cp := *v
	s.saved[v.ImageID] = &cp
	return nil
}

func (s *stubValidationRepo) GetImageValidation(_ context.Context, id uuid.UUID) (*db.ImageValidation, error) {
	v, ok := s.saved[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	return v, nil
}

func (s *stubValidationRepo) ListImageValidationsByImageIDs(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]*db.ImageValidation, error) {
	out := make(map[uuid.UUID]*db.ImageValidation, len(ids))
	for _, id := range ids {
		if v, ok := s.saved[id]; ok {
			out[id] = v
		}
	}
	return out, nil
}

func (s *stubValidationRepo) ListImageIDsMissingValidation(_ context.Context, _ *uuid.UUID, _ int) ([]uuid.UUID, error) {
	return nil, nil
}

func (s *stubValidationRepo) ListImageIDsWithPreviewForValidation(_ context.Context, _ *uuid.UUID, _ int) ([]uuid.UUID, error) {
	return nil, nil
}

type stubTagEnqueuer struct {
	enqueued []uuid.UUID
}

func (s *stubTagEnqueuer) EnqueueTagImage(_ context.Context, imageID uuid.UUID) error {
	s.enqueued = append(s.enqueued, imageID)
	return nil
}

func seedPreviewImage(t *testing.T, imgRepo *testutil.MemoryImageRepo, store storage.Store, img *db.Image) {
	t.Helper()
	if err := imgRepo.CreateImage(context.Background(), img); err != nil {
		t.Fatal(err)
	}
	webpBytes := testutil.EncodeWebP(t, 16, 16)
	previewKey, sizeBytes := testutil.StoreVariant(t, store, imaging.VariantKindPreview, img.SHA256, webpBytes)
	if err := imgRepo.UpsertImageVariant(context.Background(), &db.ImageVariant{
		ID:          uuid.New(),
		ImageID:     img.ID,
		Kind:        db.VariantKindPreview,
		StoragePath: previewKey,
		MimeType:    "image/webp",
		SizeBytes:   sizeBytes,
		Width:       16,
		Height:      16,
		CreatedAt:   time.Now().UTC(),
		UpdatedAt:   time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
}

func newTestLocalStore(t *testing.T) storage.Store {
	t.Helper()
	st, err := storage.NewLocalStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestValidateImageWorkerRejectsRealPhotoAndSkipsDownstream(t *testing.T) {
	imgRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imgRepo)
	store := newTestLocalStore(t)
	valRepo := &stubValidationRepo{saved: map[uuid.UUID]*db.ImageValidation{}}
	tagEnq := &stubTagEnqueuer{}
	pipe := &stubClassifierPipeline{
		realRes: &classifier.Result{
			ModelID:  "deepghs/anime_real_cls/mobilenetv3_v1.4_dist",
			TopLabel: "real",
			TopScore: 0.92,
			Scores:   map[string]float32{"anime": 0.08, "real": 0.92},
		},
		animeRes: &classifier.Result{
			ModelID:  "deepghs/anime_classification/mobilenetv3_v1.5_dist",
			TopLabel: "illustration",
			TopScore: 0.95,
			Scores:   map[string]float32{"illustration": 0.95, "not_painting": 0.01},
		},
	}

	imgID := uuid.New()
	seedPreviewImage(t, imgRepo, store, &db.Image{
		ID:               imgID,
		OriginalFilename: "photo.jpg",
		StoragePath:      "originals/aa/bb/photo.jpg",
		MimeType:         "image/jpeg",
		SizeBytes:        100,
		SHA256:           "deadbeef",
		CreatedAt:        time.Now().UTC(),
	})

	worker := NewValidateImageWorker(
		imgRepo, tagRepo, valRepo, store, pipe,
		stubValidationSettings{val: settings.DefaultValidationSettings()},
		tagEnq, nil,
	)

	err := worker.Work(context.Background(), &river.Job[ValidateImageArgs]{
		Args: ValidateImageArgs{ImageID: imgID, EnqueueTagging: true},
	})
	if err != nil {
		t.Fatalf("expected clean nil return on rejection, got: %v", err)
	}
	if pipe.realCalls != 1 || pipe.animeCalls != 0 {
		t.Fatalf("expected real=1, anime=0 (short-circuited), got real=%d anime=%d", pipe.realCalls, pipe.animeCalls)
	}
	if len(tagEnq.enqueued) != 0 {
		t.Fatalf("expected tagging NOT to be enqueued, got %v", tagEnq.enqueued)
	}
	gotImg, _ := imgRepo.GetImageByID(context.Background(), imgID)
	if gotImg.DeletedAt == nil || gotImg.DeletedReason == nil || *gotImg.DeletedReason != db.DeletedReasonValidationReal {
		t.Fatalf("expected image trashed with validation_real, got %+v", gotImg)
	}
}

func TestValidateImageWorkerRespectsPerImageRealClsOverrideAndSavesClassificationTag(t *testing.T) {
	imgRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imgRepo)
	store := newTestLocalStore(t)
	valRepo := &stubValidationRepo{saved: map[uuid.UUID]*db.ImageValidation{}}
	tagEnq := &stubTagEnqueuer{}
	pipe := &stubClassifierPipeline{
		animeRes: &classifier.Result{
			ModelID:  "deepghs/anime_classification/mobilenetv3_v1.5_dist",
			TopLabel: "illustration",
			TopScore: 0.97,
			Scores:   map[string]float32{"illustration": 0.97, "not_painting": 0.01},
		},
	}

	skipReal := false
	imgID := uuid.New()
	seedPreviewImage(t, imgRepo, store, &db.Image{
		ID:               imgID,
		OriginalFilename: "art.png",
		StoragePath:      "originals/aa/bb/art.png",
		MimeType:         "image/png",
		SizeBytes:        100,
		SHA256:           "cafebabe",
		EnableRealCls:    &skipReal,
		CreatedAt:        time.Now().UTC(),
	})

	worker := NewValidateImageWorker(
		imgRepo, tagRepo, valRepo, store, pipe,
		stubValidationSettings{val: settings.DefaultValidationSettings()},
		tagEnq, nil,
	)

	if err := worker.Work(context.Background(), &river.Job[ValidateImageArgs]{
		Args: ValidateImageArgs{ImageID: imgID, EnqueueTagging: true},
	}); err != nil {
		t.Fatalf("Work failed: %v", err)
	}
	if pipe.realCalls != 0 || pipe.animeCalls != 1 {
		t.Fatalf("expected real=0 (override false), anime=1, got real=%d anime=%d", pipe.realCalls, pipe.animeCalls)
	}
	if len(tagEnq.enqueued) != 1 || tagEnq.enqueued[0] != imgID {
		t.Fatalf("expected tagging enqueued for %s, got %v", imgID, tagEnq.enqueued)
	}
	tags, _ := tagRepo.ListImageTags(context.Background(), imgID)
	if len(tags) != 1 || tags[0].Name != "cls:illustration" || tags[0].Category != db.TagCategoryMeta || tags[0].Source != db.TagSourceClassifier {
		t.Fatalf("unexpected classification tags: %+v", tags)
	}
}

func TestValidateImageWorkerNotPaintingTrashAndRestoreOverrideNoLoop(t *testing.T) {
	imgRepo := testutil.NewMemoryImageRepo()
	tagRepo := testutil.NewMemoryTagRepo(imgRepo)
	store := newTestLocalStore(t)
	valRepo := &stubValidationRepo{saved: map[uuid.UUID]*db.ImageValidation{}}
	tagEnq := &stubTagEnqueuer{}
	pipe := &stubClassifierPipeline{
		realRes: &classifier.Result{
			ModelID:  "real",
			TopLabel: "anime",
			TopScore: 0.99,
			Scores:   map[string]float32{"anime": 0.99, "real": 0.01},
		},
		animeRes: &classifier.Result{
			ModelID:  "cls",
			TopLabel: "not_painting",
			TopScore: 0.88,
			Scores:   map[string]float32{"not_painting": 0.88, "illustration": 0.12},
		},
	}

	imgID := uuid.New()
	seedPreviewImage(t, imgRepo, store, &db.Image{
		ID:               imgID,
		OriginalFilename: "game_ss.png",
		StoragePath:      "originals/aa/bb/game_ss.png",
		MimeType:         "image/png",
		SizeBytes:        100,
		SHA256:           "12345678",
		CreatedAt:        time.Now().UTC(),
	})

	worker := NewValidateImageWorker(
		imgRepo, tagRepo, valRepo, store, pipe,
		stubValidationSettings{val: settings.DefaultValidationSettings()},
		tagEnq, nil,
	)

	// First run: rejected as not_painting and trashed.
	if err := worker.Work(context.Background(), &river.Job[ValidateImageArgs]{
		Args: ValidateImageArgs{ImageID: imgID, EnqueueTagging: true},
	}); err != nil {
		t.Fatalf("first Work failed: %v", err)
	}
	if len(tagEnq.enqueued) != 0 {
		t.Fatalf("tagging must not be enqueued when rejected")
	}

	// Simulate manual restore from trash -> sets validation_override = true.
	prevReason, err := imgRepo.RestoreImageWithReason(context.Background(), imgID)
	if err != nil {
		t.Fatalf("RestoreImageWithReason failed: %v", err)
	}
	if prevReason != db.DeletedReasonValidationNotPainting {
		t.Fatalf("expected prevReason validation_not_painting, got %q", prevReason)
	}

	// Second run after restore: MUST NOT re-trash, MUST attach factual cls:not_painting tag, and MUST enqueue tagging.
	if err := worker.Work(context.Background(), &river.Job[ValidateImageArgs]{
		Args: ValidateImageArgs{ImageID: imgID, EnqueueTagging: true},
	}); err != nil {
		t.Fatalf("post-restore Work failed: %v", err)
	}
	gotImg, _ := imgRepo.GetImageByID(context.Background(), imgID)
	if gotImg.DeletedAt != nil {
		t.Fatalf("restored image with validation_override must not be re-trashed")
	}
	if len(tagEnq.enqueued) != 1 || tagEnq.enqueued[0] != imgID {
		t.Fatalf("expected tagging enqueued after restore override, got %v", tagEnq.enqueued)
	}
	tags, _ := tagRepo.ListImageTags(context.Background(), imgID)
	if len(tags) != 1 || tags[0].Name != "cls:not_painting" || tags[0].Source != db.TagSourceClassifier {
		t.Fatalf("expected factual cls:not_painting tag preserved on restored image, got %+v", tags)
	}
}

func TestValidateImageWorkerCancelsAlreadyTrashedImage(t *testing.T) {
	imgRepo := testutil.NewMemoryImageRepo()
	store := newTestLocalStore(t)
	now := time.Now().UTC()
	imgID := uuid.New()
	seedPreviewImage(t, imgRepo, store, &db.Image{
		ID:               imgID,
		OriginalFilename: "trashed.png",
		StoragePath:      "originals/aa/bb/trashed.png",
		MimeType:         "image/png",
		SizeBytes:        100,
		SHA256:           "abcdef01",
		CreatedAt:        now,
		DeletedAt:        &now,
	})
	worker := NewValidateImageWorker(imgRepo, nil, nil, store, &stubClassifierPipeline{}, nil, nil, nil)
	err := worker.Work(context.Background(), &river.Job[ValidateImageArgs]{
		Args: ValidateImageArgs{ImageID: imgID},
	})
	var cancelErr *river.JobCancelError
	if !errors.As(err, &cancelErr) {
		t.Fatalf("expected JobCancelError for trashed image, got %v", err)
	}
}
