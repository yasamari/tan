package tagger

import (
	"context"
	"io"
)

// PredictedTag represents a single Danbooru tag predicted by the tagger model.
type PredictedTag struct {
	Name       string
	Category   string
	Confidence float32
}

// Result contains the predicted tags and normalized embedding vector produced for an image.
type Result struct {
	ModelID   string
	Tags      []PredictedTag
	Embedding []float32
}

// Tagger generates Danbooru tags and a visual embedding vector for a WebP image stream.
type Tagger interface {
	TagImage(ctx context.Context, r io.Reader) (*Result, error)
	ModelID() string
	Shutdown() error
}
