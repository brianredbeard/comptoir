package uploads

import "os"

// EnsureDir creates the upload directory if it doesn't exist
func EnsureDir(dir string) error {
	return os.MkdirAll(dir, 0755)
}
