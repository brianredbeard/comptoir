package uploads

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Handler returns an HTTP handler that serves files from the upload directory
// with security headers that prevent stored XSS.
func Handler(uploadDir string) http.Handler {
	absPath, err := filepath.Abs(uploadDir)
	if err != nil {
		absPath = uploadDir
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Security: prevent directory traversal
		cleanPath := filepath.Clean(r.URL.Path)
		if cleanPath != r.URL.Path {
			http.Error(w, "Invalid path", http.StatusBadRequest)
			return
		}

		fullPath := filepath.Join(absPath, filepath.FromSlash(cleanPath))

		// Verify the resolved path is still within the upload directory
		if !strings.HasPrefix(fullPath, absPath+string(filepath.Separator)) && fullPath != absPath {
			http.Error(w, "Invalid path", http.StatusBadRequest)
			return
		}

		// Force download — never allow the browser to render uploaded content
		// in the application origin (prevents stored XSS via .html/.svg uploads)
		w.Header().Set("Content-Disposition", "attachment")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "public, max-age=86400")

		http.ServeFile(w, r, fullPath)
	})
}

// EnsureDir creates the upload directory if it doesn't exist
func EnsureDir(dir string) error {
	return os.MkdirAll(dir, 0755)
}
