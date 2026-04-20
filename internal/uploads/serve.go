package uploads

import (
	"net/http"
	"os"
	"path/filepath"
)

// Handler returns an HTTP handler that serves files from the upload directory
// with appropriate cache headers.
func Handler(uploadDir string) http.Handler {
	absPath, err := filepath.Abs(uploadDir)
	if err != nil {
		absPath = uploadDir
	}

	fileServer := http.FileServer(http.Dir(absPath))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Security: prevent directory traversal
		cleanPath := filepath.Clean(r.URL.Path)
		if cleanPath != r.URL.Path {
			http.Error(w, "Invalid path", http.StatusBadRequest)
			return
		}

		// Set cache headers for uploaded files
		w.Header().Set("Cache-Control", "public, max-age=86400")

		fileServer.ServeHTTP(w, r)
	})
}

// EnsureDir creates the upload directory if it doesn't exist
func EnsureDir(dir string) error {
	return os.MkdirAll(dir, 0755)
}
