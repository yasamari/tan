package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

func newSPAHandler(staticDir string) http.Handler {
	cleanRoot := filepath.Clean(staticDir)
	indexPath := filepath.Join(cleanRoot, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
			writeProblemNotFound(w)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeProblemNotFound(w)
			return
		}

		cleaned := path.Clean("/" + r.URL.Path)
		if cleaned == "/index.html" {
			w.Header().Set("Cache-Control", "no-cache")
			http.Redirect(w, r, "/", http.StatusMovedPermanently)
			return
		}

		rel := strings.TrimPrefix(cleaned, "/")
		if rel != "" {
			candidate := filepath.Join(cleanRoot, filepath.FromSlash(rel))
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				if strings.HasPrefix(cleaned, "/_app/immutable/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					http.ServeFile(w, r, candidate)
					return
				}
				if cleaned == "/manifest.webmanifest" {
					w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
				}
				w.Header().Set("Cache-Control", "no-cache")
				serveStaticWithETag(w, r, candidate)
				return
			}
		}

		w.Header().Set("Cache-Control", "no-cache")
		serveStaticWithETag(w, r, indexPath)
	})
}

// serveStaticWithETag serves a static file using a content-hash ETag and zero ModTime.
// This avoids false 304 Not Modified responses when files come from Nix store paths
// whose mtime is pinned to the Unix epoch (1970-01-01 00:00:01 UTC).
func serveStaticWithETag(w http.ResponseWriter, r *http.Request, filePath string) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(data)
	w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:16])+`"`)
	http.ServeContent(w, r, filepath.Base(filePath), time.Time{}, bytes.NewReader(data))
}

func writeProblemNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusNotFound)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"title":  http.StatusText(http.StatusNotFound),
		"status": http.StatusNotFound,
		"detail": "Not found",
	})
}
