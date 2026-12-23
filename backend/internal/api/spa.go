package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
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
		rel := strings.TrimPrefix(cleaned, "/")
		if rel != "" {
			candidate := filepath.Join(cleanRoot, filepath.FromSlash(rel))
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				switch {
				case strings.HasPrefix(cleaned, "/_app/immutable/"):
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				case cleaned == "/service-worker.js":
					w.Header().Set("Cache-Control", "no-cache")
				case cleaned == "/manifest.webmanifest":
					w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
					w.Header().Set("Cache-Control", "no-cache")
				default:
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFile(w, r, candidate)
				return
			}
		}

		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, indexPath)
	})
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
