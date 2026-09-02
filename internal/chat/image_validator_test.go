package chat

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

// generateTestPNG creates a simple PNG image with the given width and height
func generateTestPNG(width, height int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	buf := new(bytes.Buffer)
	png.Encode(buf, img)
	return buf.Bytes()
}

func TestValidateImageDimensions_ValidImage(t *testing.T) {
	// Create a small valid PNG (100x100)
	data := generateTestPNG(100, 100)

	err := ValidateImageDimensions(data, "image/png")
	if err != nil {
		t.Errorf("Expected no error for valid image, got: %v", err)
	}
}

func TestValidateImageDimensions_ExcessivePixels(t *testing.T) {
	// Create an image that exceeds the pixel limit
	// DefaultImageConstraints.MaxPixels is 24_000_000
	// Try 6000x5000 = 30_000_000 pixels
	data := generateTestPNG(6000, 5000)

	err := ValidateImageDimensions(data, "image/png")
	if err == nil {
		t.Error("Expected error for image exceeding pixel limit, got nil")
	}
	if !bytes.Contains([]byte(err.Error()), []byte("exceed maximum")) {
		t.Errorf("Expected 'exceed maximum' in error message, got: %v", err)
	}
}

func TestValidateImageDimensions_ExcessiveWidth(t *testing.T) {
	// DefaultImageConstraints.MaxWidth is 10000
	// Try 11000x100 = 1_100_000 pixels (under pixel limit but width exceeds)
	data := generateTestPNG(11000, 100)

	err := ValidateImageDimensions(data, "image/png")
	if err == nil {
		t.Error("Expected error for image exceeding width limit, got nil")
	}
	if !bytes.Contains([]byte(err.Error()), []byte("width")) {
		t.Errorf("Expected 'width' in error message, got: %v", err)
	}
}

func TestValidateImageDimensions_NonImageContentType(t *testing.T) {
	// Non-image files should be skipped
	data := []byte("this is not an image")

	err := ValidateImageDimensions(data, "application/json")
	if err != nil {
		t.Errorf("Expected no error for non-image content type, got: %v", err)
	}
}

func TestValidateImageDimensions_InvalidImageData(t *testing.T) {
	// Invalid image data should return an error
	data := []byte{0x89, 0x50, 0x4E, 0x47} // PNG header but incomplete

	err := ValidateImageDimensions(data, "image/png")
	if err == nil {
		t.Error("Expected error for invalid image data, got nil")
	}
}

func TestValidateImageDimensions_NoContentType(t *testing.T) {
	// Empty content type should skip validation
	data := generateTestPNG(100, 100)

	err := ValidateImageDimensions(data, "")
	if err != nil {
		t.Errorf("Expected no error for empty content type, got: %v", err)
	}
}

func TestValidateImageDimensions_WebP(t *testing.T) {
	// Ensure webp is registered (even though we won't test actual webp encoding)
	// The decoder should be available but won't decode our test data
	data := []byte("RIFF____WEBP") // Minimal webp-like header

	err := ValidateImageDimensions(data, "image/webp")
	// We expect an error here because the data is not a real webp
	if err == nil {
		t.Error("Expected error for malformed webp data, got nil")
	}
}
