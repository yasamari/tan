package tagger

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"sort"

	"github.com/yasamari/tan/backend/internal/db"
)

const (
	defaultImageSize       = 1008
	defaultEmbedDim        = 1024
	defaultFallbackThresh  = 0.2
	minEmbeddingNormSquare = 1e-24
)

// TagCategorySplit defines a contiguous slice of tags belonging to one category in config.json.
type TagCategorySplit struct {
	Category string
	Count    int
}

// UnmarshalJSON parses a two-element JSON array [category, count] from tags_split.
func (s *TagCategorySplit) UnmarshalJSON(data []byte) error {
	var raw [2]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("invalid tags_split entry: %w", err)
	}
	if err := json.Unmarshal(raw[0], &s.Category); err != nil {
		return fmt.Errorf("invalid tags_split category: %w", err)
	}
	if err := json.Unmarshal(raw[1], &s.Count); err != nil {
		return fmt.Errorf("invalid tags_split count: %w", err)
	}
	if s.Count < 0 {
		return fmt.Errorf("negative tags_split count %d for %q", s.Count, s.Category)
	}
	return nil
}

// ThresholdOverrides allows per-category threshold overrides via configuration.
type ThresholdOverrides struct {
	General   *float64
	Character *float64
	Copyright *float64
	Style     *float64
	Meta      *float64
	Rating    *float64
}

func (o ThresholdOverrides) forCategory(category string) *float64 {
	switch category {
	case db.TagCategoryGeneral:
		return o.General
	case db.TagCategoryCharacter:
		return o.Character
	case db.TagCategoryCopyright:
		return o.Copyright
	case db.TagCategoryStyle:
		return o.Style
	case db.TagCategoryMeta:
		return o.Meta
	case db.TagCategoryRating:
		return o.Rating
	default:
		return nil
	}
}

type rawModelConfig struct {
	Tags                  []string           `json:"tags"`
	TagsSplit             []TagCategorySplit `json:"tags_split"`
	CategoryBestThreshold map[string]float64 `json:"category_best_threshold"`
	TagsBestThreshold     []float64          `json:"tags_best_threshold"`
	ImgSize               int                `json:"img_size"`
	EmbedDim              int                `json:"embed_dim"`
	NumClasses            int                `json:"num_classes"`
}

type rawPreprocessorConfig struct {
	Size int `json:"size"`
}

// PixAIV1Metadata captures PixAI Tagger v1.0 vocabulary, category splits, official thresholds, and tensor dimensions.
type PixAIV1Metadata struct {
	Tags                  []string
	TagsSplit             []TagCategorySplit
	CategoryBestThreshold map[string]float64
	TagsBestThreshold     []float64
	ImageSize             int
	EmbedDim              int
}

// LoadPixAIV1Metadata reads and validates config.json and preprocessor_config.json for PixAI Tagger v1.0.
func LoadPixAIV1Metadata(configPath, preprocessorPath string) (*PixAIV1Metadata, error) {
	cfgBytes, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("read model config %q: %w", configPath, err)
	}
	var rawCfg rawModelConfig
	if err := json.Unmarshal(cfgBytes, &rawCfg); err != nil {
		return nil, fmt.Errorf("parse model config %q: %w", configPath, err)
	}
	if len(rawCfg.Tags) == 0 {
		return nil, errors.New("model config contains no tags")
	}
	if rawCfg.NumClasses > 0 && rawCfg.NumClasses != len(rawCfg.Tags) {
		return nil, fmt.Errorf("model config num_classes (%d) does not match len(tags) (%d)", rawCfg.NumClasses, len(rawCfg.Tags))
	}

	splitTotal := 0
	for _, split := range rawCfg.TagsSplit {
		if !db.IsValidTagCategory(split.Category) {
			return nil, fmt.Errorf("unsupported tag category %q in tags_split", split.Category)
		}
		splitTotal += split.Count
	}
	if len(rawCfg.TagsSplit) == 0 {
		rawCfg.TagsSplit = []TagCategorySplit{{Category: db.TagCategoryGeneral, Count: len(rawCfg.Tags)}}
		splitTotal = len(rawCfg.Tags)
	}
	if splitTotal != len(rawCfg.Tags) {
		return nil, fmt.Errorf("tags_split sum (%d) does not match len(tags) (%d)", splitTotal, len(rawCfg.Tags))
	}
	if len(rawCfg.TagsBestThreshold) > 0 && len(rawCfg.TagsBestThreshold) != len(rawCfg.Tags) {
		return nil, fmt.Errorf("tags_best_threshold length (%d) does not match len(tags) (%d)", len(rawCfg.TagsBestThreshold), len(rawCfg.Tags))
	}

	imgSize := rawCfg.ImgSize
	if preprocessorPath != "" {
		ppBytes, err := os.ReadFile(preprocessorPath)
		if err != nil {
			return nil, fmt.Errorf("read preprocessor config %q: %w", preprocessorPath, err)
		}
		var rawPP rawPreprocessorConfig
		if err := json.Unmarshal(ppBytes, &rawPP); err != nil {
			return nil, fmt.Errorf("parse preprocessor config %q: %w", preprocessorPath, err)
		}
		if rawPP.Size > 0 {
			imgSize = rawPP.Size
		}
	}
	if imgSize <= 0 {
		imgSize = defaultImageSize
	}

	embedDim := rawCfg.EmbedDim
	if embedDim <= 0 {
		embedDim = defaultEmbedDim
	}

	return &PixAIV1Metadata{
		Tags:                  rawCfg.Tags,
		TagsSplit:             rawCfg.TagsSplit,
		CategoryBestThreshold: rawCfg.CategoryBestThreshold,
		TagsBestThreshold:     rawCfg.TagsBestThreshold,
		ImageSize:             imgSize,
		EmbedDim:              embedDim,
	}, nil
}

// BuildThresholds constructs the per-tag probability threshold vector following PixAI Tagger v1.0 defaults
// and optional per-category overrides.
func (m *PixAIV1Metadata) BuildThresholds(overrides ThresholdOverrides) ([]float32, error) {
	if m == nil || len(m.Tags) == 0 {
		return nil, errors.New("model metadata is not initialized")
	}

	thresholds := make([]float32, len(m.Tags))
	switch {
	case len(m.TagsBestThreshold) == len(m.Tags):
		for i, v := range m.TagsBestThreshold {
			thresholds[i] = float32(v)
		}
	case len(m.CategoryBestThreshold) > 0:
		offset := 0
		for _, split := range m.TagsSplit {
			val, ok := m.CategoryBestThreshold[split.Category]
			if !ok {
				val = defaultFallbackThresh
			}
			for i := 0; i < split.Count; i++ {
				thresholds[offset+i] = float32(val)
			}
			offset += split.Count
		}
	default:
		for i := range thresholds {
			thresholds[i] = defaultFallbackThresh
		}
	}

	offset := 0
	for _, split := range m.TagsSplit {
		if override := overrides.forCategory(split.Category); override != nil {
			v := float32(*override)
			for i := 0; i < split.Count; i++ {
				thresholds[offset+i] = v
			}
		}
		offset += split.Count
	}

	return thresholds, nil
}

// DecodeOutputs converts raw model logits and embedding vector into filtered tags and an L2-normalized embedding.
func (m *PixAIV1Metadata) DecodeOutputs(logits, embedding, thresholds []float32) ([]PredictedTag, []float32, error) {
	if m == nil {
		return nil, nil, errors.New("model metadata is not initialized")
	}
	if len(logits) != len(m.Tags) {
		return nil, nil, fmt.Errorf("logits length %d does not match tag vocabulary length %d", len(logits), len(m.Tags))
	}
	if len(thresholds) != len(m.Tags) {
		return nil, nil, fmt.Errorf("thresholds length %d does not match tag vocabulary length %d", len(thresholds), len(m.Tags))
	}
	if len(embedding) != m.EmbedDim {
		return nil, nil, fmt.Errorf("embedding length %d does not match expected embed_dim %d", len(embedding), m.EmbedDim)
	}

	var predicted []PredictedTag
	offset := 0
	for _, split := range m.TagsSplit {
		for i := 0; i < split.Count; i++ {
			idx := offset + i
			logit := logits[idx]
			if math.IsNaN(float64(logit)) || math.IsInf(float64(logit), 0) {
				return nil, nil, fmt.Errorf("non-finite logit at index %d", idx)
			}
			prob := float32(1.0 / (1.0 + math.Exp(-float64(logit))))
			if prob > thresholds[idx] {
				predicted = append(predicted, PredictedTag{
					Name:       m.Tags[idx],
					Category:   split.Category,
					Confidence: prob,
				})
			}
		}
		offset += split.Count
	}

	sort.Slice(predicted, func(i, j int) bool {
		if predicted[i].Confidence != predicted[j].Confidence {
			return predicted[i].Confidence > predicted[j].Confidence
		}
		return predicted[i].Name < predicted[j].Name
	})

	normVec, err := normalizeEmbedding(embedding)
	if err != nil {
		return nil, nil, err
	}

	return predicted, normVec, nil
}

func normalizeEmbedding(embedding []float32) ([]float32, error) {
	var sumSq float64
	for i, v := range embedding {
		fv := float64(v)
		if math.IsNaN(fv) || math.IsInf(fv, 0) {
			return nil, fmt.Errorf("non-finite embedding value at index %d", i)
		}
		sumSq += fv * fv
	}

	out := make([]float32, len(embedding))
	if sumSq <= minEmbeddingNormSquare {
		copy(out, embedding)
		return out, nil
	}

	invNorm := 1.0 / math.Sqrt(sumSq)
	for i, v := range embedding {
		out[i] = float32(float64(v) * invNorm)
	}
	return out, nil
}
