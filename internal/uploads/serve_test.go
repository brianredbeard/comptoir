package uploads

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureDir(t *testing.T) {
	tmpDir := t.TempDir()
	uploadDir := filepath.Join(tmpDir, "uploads", "nested")

	err := EnsureDir(uploadDir)
	require.NoError(t, err)

	// Verify directory was created
	stat, err := os.Stat(uploadDir)
	require.NoError(t, err)
	assert.True(t, stat.IsDir())
}
