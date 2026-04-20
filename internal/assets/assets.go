package assets

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// Handler returns an HTTP handler that serves the embedded React build.
// Non-file paths (SPA routes) serve index.html.
// Accepts optional fs.FS for testing — if not provided, uses the embedded distFS.
func Handler(fsys ...fs.FS) http.Handler {
	var sourceFS fs.FS
	if len(fsys) > 0 {
		sourceFS = fsys[0]
	} else {
		var err error
		sourceFS, err = fs.Sub(distFS, "dist")
		if err != nil {
			panic("embedded dist directory not found: " + err.Error())
		}
	}

	fileServer := http.FileServer(http.FS(sourceFS))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Skip API routes, health checks, metrics
		if strings.HasPrefix(path, "/api/") || path == "/healthz" || path == "/readyz" || path == "/metrics" {
			http.NotFound(w, r)
			return
		}

		// Try to serve the file directly
		if path != "/" {
			// Check if file exists in embedded FS
			cleanPath := strings.TrimPrefix(path, "/")
			if _, err := fs.Stat(sourceFS, cleanPath); err == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		// SPA fallback: serve index.html for all other paths
		r.URL.Path = "/"
		fileServer.ServeHTTP(w, r)
	})
}
