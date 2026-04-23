package chat

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadImageAsDataURL_SmallPNG(t *testing.T) {
	// Create a real 10x10 PNG for testing
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "test.png")

	// Generate a 10x10 solid color image
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			img.Set(x, y, image.White)
		}
	}

	f, err := os.Create(imgPath)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, img))
	require.NoError(t, f.Close())

	dataURL, err := ReadImageAsDataURL(imgPath, 2048)
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(dataURL, "data:image/png;base64,"))
	assert.Greater(t, len(dataURL), 50, "data URL should contain base64 data")
}

func TestReadImageAsDataURL_FileTooLarge(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "huge.png")

	// Create a 25MB file
	largeData := make([]byte, 25*1024*1024)
	require.NoError(t, os.WriteFile(imgPath, largeData, 0644))

	_, err := ReadImageAsDataURL(imgPath, 2048)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "too large")
}

func TestReadImageAsDataURL_FileNotFound(t *testing.T) {
	_, err := ReadImageAsDataURL("/nonexistent/path.png", 2048)
	require.Error(t, err)
}

func TestReadImageAsDataURL_ResizeLargeImage(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "large.png")

	// Create a 3000x2000 image
	img := image.NewRGBA(image.Rect(0, 0, 3000, 2000))
	for y := 0; y < 2000; y++ {
		for x := 0; x < 3000; x++ {
			img.Set(x, y, image.White)
		}
	}

	f, err := os.Create(imgPath)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, img))
	require.NoError(t, f.Close())

	dataURL, err := ReadImageAsDataURL(imgPath, 2048)
	require.NoError(t, err)

	// Decode the result to verify dimensions
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, "data:image/png;base64,"))
	require.NoError(t, err)

	resized, _, err := image.Decode(bytes.NewReader(decoded))
	require.NoError(t, err)

	bounds := resized.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()

	// Original: 3000x2000 → resized to 2048x1365 (proportional, longest side = 2048)
	assert.Equal(t, 2048, width, "width should be 2048")
	assert.Equal(t, 1365, height, "height should be 1365 (proportional)")
}

func TestReadImageAsDataURL_JPEG(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "test.jpg")

	// Create a small JPEG
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	f, err := os.Create(imgPath)
	require.NoError(t, err)
	require.NoError(t, jpeg.Encode(f, img, &jpeg.Options{Quality: 90}))
	require.NoError(t, f.Close())

	dataURL, err := ReadImageAsDataURL(imgPath, 2048)
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(dataURL, "data:image/jpeg;base64,"))
}

