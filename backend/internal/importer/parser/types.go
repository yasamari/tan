package parser

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yasamari/tan/backend/internal/db"
)

const maxRawMetadataBytes = 64 * 1024

// AuthorMetadata captures normalized uploader/artist identity across sites.
type AuthorMetadata struct {
	ID     string
	Name   string
	Handle string
	URL    string
}

// MetadataTag represents a normalized tag derived from external site metadata.
type MetadataTag struct {
	Name     string
	Category string
}

// NormalizedMetadata is the site-agnostic representation of a gallery-dl sidecar JSON.
type NormalizedMetadata struct {
	Site       string
	ExternalID string
	PageIndex  int
	PageCount  int
	SourceURL  string
	MediaURL   string
	Filename   string
	Title      string
	Caption    string
	Author     *AuthorMetadata
	PostedAt   *time.Time
	Tags       []MetadataTag
	ArchiveKey string
	Raw        json.RawMessage
}

// SiteParser normalizes a specific site's gallery-dl metadata JSON.
type SiteParser interface {
	Site() string
	Match(category string) bool
	Parse(raw map[string]any, rawBytes []byte) (*NormalizedMetadata, error)
}

// Registry dispatches sidecar JSON payloads to the matching SiteParser.
type Registry struct {
	parsers  []SiteParser
	fallback SiteParser
}

// DefaultRegistry returns a Registry preloaded with twitter, pixiv, and generic parsers.
func DefaultRegistry() *Registry {
	return &Registry{
		parsers: []SiteParser{
			&TwitterParser{},
			&PixivParser{},
		},
		fallback: &GenericParser{},
	}
}

// Parse decodes rawJSON and routes it to the matching SiteParser based on gallery-dl's "category" field.
func (r *Registry) Parse(rawJSON []byte) (*NormalizedMetadata, error) {
	dec := json.NewDecoder(bytes.NewReader(rawJSON))
	dec.UseNumber()
	var raw map[string]any
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("decode sidecar metadata json: %w", err)
	}

	archiveKey := strings.TrimSpace(stringField(raw, "tan_archive_key"))
	if strings.EqualFold(archiveKey, "none") {
		archiveKey = ""
	}
	cleanBytes := rawJSON
	if _, hadKey := raw["tan_archive_key"]; hadKey {
		delete(raw, "tan_archive_key")
		if reencoded, err := json.Marshal(raw); err == nil {
			cleanBytes = reencoded
		}
	}

	category := strings.ToLower(strings.TrimSpace(stringField(raw, "category")))
	var (
		meta *NormalizedMetadata
		err  error
	)
	for _, p := range r.parsers {
		if p.Match(category) {
			meta, err = p.Parse(raw, cleanBytes)
			break
		}
	}
	if meta == nil && err == nil {
		meta, err = r.fallback.Parse(raw, cleanBytes)
	}
	if err != nil {
		return nil, err
	}
	meta.ArchiveKey = archiveKey
	return meta, nil
}

// DetectSiteFromURL infers a normalized gallery-dl site key from an import URL (falls back to "generic").
func DetectSiteFromURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "generic"
	}
	host := strings.ToLower(u.Hostname())
	switch {
	case host == "x.com" || strings.HasSuffix(host, ".x.com") ||
		host == "twitter.com" || strings.HasSuffix(host, ".twitter.com"):
		return "twitter"
	case host == "pixiv.net" || strings.HasSuffix(host, ".pixiv.net"):
		return "pixiv"
	case host == "bsky.app" || strings.HasSuffix(host, ".bsky.app"):
		return "bluesky"
	case host == "misskey.io" || strings.HasSuffix(host, ".misskey.io"):
		return "misskey"
	case host == "seiga.nicovideo.jp":
		return "seiga"
	case host == "nijie.info" || strings.HasSuffix(host, ".nijie.info"):
		return "nijie"
	case host == "fanbox.cc" || strings.HasSuffix(host, ".fanbox.cc"):
		return "fanbox"
	case host == "fantia.jp" || strings.HasSuffix(host, ".fantia.jp"):
		return "fantia"
	case host == "patreon.com" || strings.HasSuffix(host, ".patreon.com"):
		return "patreon"
	default:
		return "generic"
	}
}

func buildPrefixedArtistTag(site, handle string) *MetadataTag {
	normSite := db.NormalizeTagName(site)
	normHandle := db.NormalizeTagName(strings.TrimPrefix(strings.TrimSpace(handle), "@"))
	if normSite == "" || normHandle == "" {
		return nil
	}
	return &MetadataTag{
		Name:     normSite + ":" + normHandle,
		Category: db.TagCategoryArtist,
	}
}

func sanitizeRawJSON(rawBytes []byte) json.RawMessage {
	if len(rawBytes) == 0 || len(rawBytes) > maxRawMetadataBytes || !json.Valid(rawBytes) {
		return json.RawMessage("{}")
	}
	cp := make([]byte, len(rawBytes))
	copy(cp, rawBytes)
	return json.RawMessage(cp)
}

func stringField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch typed := v.(type) {
		case string:
			if s := strings.TrimSpace(typed); s != "" {
				return s
			}
		case float64:
			return strconv.FormatInt(int64(typed), 10)
		case json.Number:
			return typed.String()
		}
	}
	return ""
}

func intField(m map[string]any, keys ...string) (int, bool) {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch typed := v.(type) {
		case json.Number:
			if n, err := typed.Int64(); err == nil {
				return int(n), true
			}
			if f, err := typed.Float64(); err == nil {
				return int(f), true
			}
		case float64:
			return int(typed), true
		case int:
			return typed, true
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(typed)); err == nil {
				return n, true
			}
		}
	}
	return 0, false
}

func mapField(m map[string]any, keys ...string) map[string]any {
	for _, k := range keys {
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		if sub, ok := v.(map[string]any); ok {
			return sub
		}
	}
	return nil
}

func parseTimeField(m map[string]any, keys ...string) *time.Time {
	raw := stringField(m, keys...)
	if raw == "" {
		return nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}

func hashFallbackID(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:24]
}

var htmlTagRe = regexp.MustCompile(`<[^>]+>`)
var htmlBreakRe = regexp.MustCompile(`(?i)<br\s*/?>`)

func stripHTML(raw string) string {
	if raw == "" {
		return ""
	}
	withBreaks := htmlBreakRe.ReplaceAllString(raw, "\n")
	stripped := htmlTagRe.ReplaceAllString(withBreaks, "")
	return strings.TrimSpace(html.UnescapeString(stripped))
}
