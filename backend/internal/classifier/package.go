package classifier

import (
	"context"
	"image"
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/ml"
	"github.com/yasamari/tan/backend/internal/settings"
)

var (
	_ Pipeline               = (*Service)(nil)
	_ do.ShutdownerWithError = (*Service)(nil)
)

// Package provides the pre-stage validation/classification pipeline backed by ml.ModelSlot.
var Package = do.Package(
	do.Lazy(provideService),
	do.Bind[*Service, Pipeline](),
)

// Service manages hot-swappable ModelSlots for deepghs/anime_real_cls and deepghs/anime_classification.
type Service struct {
	realSlot  *ml.ModelSlot[Classifier, ModelConfig]
	animeSlot *ml.ModelSlot[Classifier, ModelConfig]
}

// NewService constructs a Service driven by runtime, hub, and settingsSvc.
func NewService(
	runtime *ml.Runtime,
	hub *ml.HubClient,
	settingsSvc *settings.Service,
	logger *slog.Logger,
) *Service {
	if logger == nil {
		logger = slog.Default()
	}

	initial := settings.DefaultValidationSettings()
	if settingsSvc != nil {
		initial = settingsSvc.ValidationSettings()
	}

	newSlot := func(cfg ModelConfig) *ml.ModelSlot[Classifier, ModelConfig] {
		return ml.NewModelSlot(cfg, ml.SlotOptions[Classifier, ModelConfig]{
			Factory: func(c ModelConfig) Classifier {
				return NewDeepGHSClassifier(runtime, hub, c, logger)
			},
			NeedsReload: func(prev, next ModelConfig) bool {
				return !prev.Equal(next)
			},
			Logger: logger,
		})
	}

	realSlot := newSlot(ModelConfig{
		RepoID:   initial.RealCls.ModelID,
		Revision: initial.RealCls.ModelRevision,
		Variant:  initial.RealCls.ModelVariant,
	})
	animeSlot := newSlot(ModelConfig{
		RepoID:   initial.Classification.ModelID,
		Revision: initial.Classification.ModelRevision,
		Variant:  initial.Classification.ModelVariant,
	})

	if settingsSvc != nil {
		settingsSvc.OnChange(func(snap settings.Snapshot) {
			v := snap.Validation.Normalize()
			if err := v.Validate(); err != nil {
				logger.Warn("ignoring invalid validation settings update", "error", err)
				return
			}
			realSlot.Update(ModelConfig{
				RepoID:   v.RealCls.ModelID,
				Revision: v.RealCls.ModelRevision,
				Variant:  v.RealCls.ModelVariant,
			})
			animeSlot.Update(ModelConfig{
				RepoID:   v.Classification.ModelID,
				Revision: v.Classification.ModelRevision,
				Variant:  v.Classification.ModelVariant,
			})
		})
	}

	return &Service{
		realSlot:  realSlot,
		animeSlot: animeSlot,
	}
}

func (s *Service) ClassifyReal(ctx context.Context, img image.Image) (*Result, error) {
	c, err := s.realSlot.Acquire()
	if err != nil {
		return nil, err
	}
	return c.Classify(ctx, img)
}

func (s *Service) ClassifyAnime(ctx context.Context, img image.Image) (*Result, error) {
	c, err := s.animeSlot.Acquire()
	if err != nil {
		return nil, err
	}
	return c.Classify(ctx, img)
}

func (s *Service) Shutdown() error {
	err1 := s.realSlot.Shutdown()
	err2 := s.animeSlot.Shutdown()
	if err1 != nil {
		return err1
	}
	return err2
}

func provideService(i do.Injector) (*Service, error) {
	runtime := do.MustInvoke[*ml.Runtime](i)
	hub := do.MustInvoke[*ml.HubClient](i)
	settingsSvc := do.MustInvoke[*settings.Service](i)
	logger := do.MustInvoke[*slog.Logger](i)
	return NewService(runtime, hub, settingsSvc, logger), nil
}
