package classifier

import (
	"context"
	"image"
)

// ModelConfig identifies a DeepGHS ONNX classification model stored in a Hugging Face repo subfolder.
type ModelConfig struct {
	RepoID   string
	Revision string
	Variant  string
}

// Equal reports whether two ModelConfig values point to the same model artifact.
func (c ModelConfig) Equal(other ModelConfig) bool {
	return c.RepoID == other.RepoID &&
		c.Revision == other.Revision &&
		c.Variant == other.Variant
}

// FullID returns a stable human-readable identifier "<repo_id>/<variant>".
func (c ModelConfig) FullID() string {
	if c.Variant == "" {
		return c.RepoID
	}
	return c.RepoID + "/" + c.Variant
}

// Result holds normalized class probabilities and top prediction for a single image.
type Result struct {
	ModelID  string
	TopLabel string
	TopScore float32
	Scores   map[string]float32
}

// Classifier runs multi-class image classification on a decoded image.
type Classifier interface {
	Classify(ctx context.Context, img image.Image) (*Result, error)
	ModelID() string
	Shutdown() error
}

// Pipeline abstracts the two pre-stage classifiers (anime_real_cls and anime_classification).
type Pipeline interface {
	ClassifyReal(ctx context.Context, img image.Image) (*Result, error)
	ClassifyAnime(ctx context.Context, img image.Image) (*Result, error)
	Shutdown() error
}
