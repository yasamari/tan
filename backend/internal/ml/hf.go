package ml

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/gomlx/go-huggingface/hub"
)

// ModelRef identifies a Hugging Face repository and revision.
type ModelRef struct {
	RepoID   string
	Revision string
}

// HubClient downloads model assets from Hugging Face using shared cache and auth settings.
type HubClient struct {
	cacheDir string
	token    string
}

// NewHubClient constructs a HubClient with optional cache directory and auth token.
func NewHubClient(cacheDir, token string) *HubClient {
	return &HubClient{
		cacheDir: strings.TrimSpace(cacheDir),
		token:    strings.TrimSpace(token),
	}
}

// DownloadFiles fetches the requested files from Hugging Face and returns their local cached paths.
func (c *HubClient) DownloadFiles(ctx context.Context, ref ModelRef, files ...string) ([]string, error) {
	if strings.TrimSpace(ref.RepoID) == "" {
		return nil, fmt.Errorf("huggingface repo id must not be empty")
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("at least one file must be requested")
	}

	repo := hub.New(strings.TrimSpace(ref.RepoID)).WithProgressBar(false)
	if rev := strings.TrimSpace(ref.Revision); rev != "" {
		repo = repo.WithRevision(rev)
	}
	if c.cacheDir != "" {
		if err := os.MkdirAll(c.cacheDir, 0o750); err != nil {
			return nil, fmt.Errorf("create model cache dir %q: %w", c.cacheDir, err)
		}
		repo = repo.WithCacheDir(c.cacheDir)
	}
	if c.token != "" {
		repo = repo.WithAuth(c.token)
	}

	paths, err := repo.DownloadFilesCtx(ctx, files...)
	if err != nil {
		return nil, err
	}
	if len(paths) != len(files) {
		return nil, fmt.Errorf("expected %d downloaded model files, got %d", len(files), len(paths))
	}
	return paths, nil
}
