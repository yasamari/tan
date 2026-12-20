package tagger

import (
	"context"
	"io"
	"log/slog"

	"github.com/samber/do/v2"

	"github.com/yasamari/tan/backend/internal/ml"
	"github.com/yasamari/tan/backend/internal/settings"
)

var (
	_ Tagger                 = (*slotTagger)(nil)
	_ do.ShutdownerWithError = (*slotTagger)(nil)
)

// Package provides the tagger service backed by a generic ml.ModelSlot.
var Package = do.Package(
	do.Lazy(provideTagger),
	do.Bind[*slotTagger, Tagger](),
)

type slotTagger struct {
	slot *ml.ModelSlot[Tagger, settings.TaggerSettings]
}

func (s *slotTagger) TagImage(ctx context.Context, r io.Reader) (*Result, error) {
	active, err := s.slot.Acquire()
	if err != nil {
		return nil, err
	}
	return active.TagImage(ctx, r)
}

func (s *slotTagger) ModelID() string {
	return s.slot.Config().ModelID
}

func (s *slotTagger) Shutdown() error {
	return s.slot.Shutdown()
}

func provideTagger(i do.Injector) (*slotTagger, error) {
	runtime := do.MustInvoke[*ml.Runtime](i)
	hub := do.MustInvoke[*ml.HubClient](i)
	settingsSvc := do.MustInvoke[*settings.Service](i)
	logger := do.MustInvoke[*slog.Logger](i)

	slot := ml.NewModelSlot(settingsSvc.TaggerSettings(), ml.SlotOptions[Tagger, settings.TaggerSettings]{
		Factory: func(ts settings.TaggerSettings) Tagger {
			return NewPixAIV1Tagger(runtime, hub, PixAIV1ModelConfig{
				ModelID:       ts.ModelID,
				ModelRevision: ts.ModelRevision,
				ModelFile:     ts.ModelFile,
				Thresholds:    thresholdOverridesFromSettings(ts.Thresholds),
			}, logger)
		},
		NeedsReload: func(prev, next settings.TaggerSettings) bool {
			return !prev.ModelEqual(next)
		},
		TryUpdate: func(active Tagger, next settings.TaggerSettings) error {
			if p, ok := active.(*PixAIV1Tagger); ok {
				return p.UpdateThresholds(thresholdOverridesFromSettings(next.Thresholds))
			}
			return nil
		},
		Logger: logger,
	})
	settingsSvc.OnChange(func(snap settings.Snapshot) {
		if err := snap.Tagger.Validate(); err != nil {
			logger.Warn("ignoring invalid tagger settings update", "error", err)
			return
		}
		slot.Update(snap.Tagger.Normalize())
	})
	return &slotTagger{slot: slot}, nil
}

func thresholdOverridesFromSettings(th settings.TaggerThresholds) ThresholdOverrides {
	return ThresholdOverrides{
		General:   th.General,
		Character: th.Character,
		Copyright: th.Copyright,
		Style:     th.Style,
		Meta:      th.Meta,
		Rating:    th.Rating,
	}
}
