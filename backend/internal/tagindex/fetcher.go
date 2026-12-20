package tagindex

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// DefaultBundleURL is the upstream danbooru-tag-index binary bundle endpoint.
	DefaultBundleURL = "https://di.jannchie.com/index_bundle.bin"
	// MaxBundleBytes bounds the downloaded bundle size to protect worker memory.
	MaxBundleBytes = 128 * 1024 * 1024
)

// FetchOptions configures conditional HTTP fetching of index_bundle.bin.
type FetchOptions struct {
	URL          string
	ETag         string
	LastModified string
	Force        bool
}

// FetchResult holds the outcome of fetching a tag index bundle.
type FetchResult struct {
	NotModified  bool
	Data         []byte
	ETag         string
	LastModified string
}

// Fetcher downloads index_bundle.bin with optional HTTP conditional headers.
type Fetcher struct {
	client *http.Client
}

// NewFetcher constructs a Fetcher using the supplied HTTP client (or a sensible default).
func NewFetcher(client *http.Client) *Fetcher {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	return &Fetcher{client: client}
}

// Fetch retrieves the bundle from opts.URL, returning NotModified=true on HTTP 304 when !opts.Force.
func (f *Fetcher) Fetch(ctx context.Context, opts FetchOptions) (*FetchResult, error) {
	url := strings.TrimSpace(opts.URL)
	if url == "" {
		url = DefaultBundleURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create bundle request: %w", err)
	}
	if !opts.Force {
		if etag := strings.TrimSpace(opts.ETag); etag != "" {
			req.Header.Set("If-None-Match", etag)
		} else if lm := strings.TrimSpace(opts.LastModified); lm != "" {
			req.Header.Set("If-Modified-Since", lm)
		}
	}

	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download bundle %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		return &FetchResult{
			NotModified:  true,
			ETag:         resp.Header.Get("ETag"),
			LastModified: resp.Header.Get("Last-Modified"),
		}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download bundle %s: unexpected HTTP status %d", url, resp.StatusCode)
	}

	limited := io.LimitReader(resp.Body, MaxBundleBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read bundle body: %w", err)
	}
	if len(data) > MaxBundleBytes {
		return nil, fmt.Errorf("bundle exceeds maximum allowed size (%d bytes)", MaxBundleBytes)
	}

	return &FetchResult{
		Data:         data,
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
	}, nil
}
