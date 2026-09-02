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
	// DefaultImageConstraints.MaxPixels is 40_000_000 (40MP)
	// Try 8000x6000 = 48_000_000 pixels (exceeds 40MP)
	data := generateTestPNG(8000, 6000)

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
	// Invalid/incomplete image data for a known format is allowed through
	// (byte cap 32MB still protects against DoS)
	data := []byte{0x89, 0x50, 0x4E, 0x47} // PNG header but incomplete

	err := ValidateImageDimensions(data, "image/png")
	if err != nil {
		t.Errorf("Expected no error for incomplete known format (byte cap protects DoS), got: %v", err)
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

func TestValidateImageDimensions_UnregisteredFormat(t *testing.T) {
	// Unregistered formats (HEIC, TIFF, BMP, AVIF, SVG, ICO) are allowed through
	// to avoid breaking legitimate uploads. The 32MB byte cap still protects DoS.
	data := []byte("HEIC_NOT_REAL_DATA")

	err := ValidateImageDimensions(data, "image/heic")
	if err != nil {
		t.Errorf("Expected no error for unregistered format, got: %v", err)
	}
}
