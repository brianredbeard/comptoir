package chat

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"

	_ "golang.org/x/image/webp"
)

// ImageDimensionConstraints defines the maximum allowed image dimensions
type ImageDimensionConstraints struct {
	MaxPixels int64 // Maximum pixel count (width * height)
	MaxWidth  int   // Maximum width in pixels
	MaxHeight int   // Maximum height in pixels
}

// DefaultImageConstraints provides sensible defaults for image uploads
// 24MP limit (6000x4000 or 8000x3000, etc.) prevents decompression bombs
var DefaultImageConstraints = ImageDimensionConstraints{
	MaxPixels: 24_000_000, // ~24MP
	MaxWidth:  10000,      // 10k pixels max in either dimension
	MaxHeight: 10000,
}

// ValidateImageDimensions reads the image header and validates dimensions without decoding the full image.
// Returns an error if dimensions cannot be read for an image content-type, or if they exceed constraints.
func ValidateImageDimensions(data []byte, contentType string) error {
	// Only validate for known image types
	if !isImageContentType(contentType) {
		return nil // Not an image, skip validation
	}

	// Decode just the header (DecodeConfig only reads headers)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("invalid image: failed to read dimensions: %w", err)
	}

	return validateDimensions(cfg.Width, cfg.Height, DefaultImageConstraints)
}

// validateImageDimensionsWithReader reads from an io.Reader (e.g., a file stream)
// and validates dimensions without decoding the full image.
func validateImageDimensionsWithReader(r io.Reader, contentType string) error {
	if !isImageContentType(contentType) {
		return nil // Not an image, skip validation
	}

	// Read and buffer the data to allow multiple reads
	data, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("failed to read image data: %w", err)
	}

	return ValidateImageDimensions(data, contentType)
}

// isImageContentType checks if the content type is a known image type
func isImageContentType(contentType string) bool {
	if contentType == "" {
		return false
	}
	// Extract mime type (before any charset or other params)
	mimeType := strings.Split(contentType, ";")[0]
	mimeType = strings.TrimSpace(mimeType)
	return strings.HasPrefix(mimeType, "image/")
}

// validateDimensions checks if the given width and height meet constraints
func validateDimensions(width, height int, constraints ImageDimensionConstraints) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("invalid image dimensions: %dx%d", width, height)
	}

	if constraints.MaxWidth > 0 && width > constraints.MaxWidth {
		return fmt.Errorf("image width %d exceeds maximum %d pixels", width, constraints.MaxWidth)
	}

	if constraints.MaxHeight > 0 && height > constraints.MaxHeight {
		return fmt.Errorf("image height %d exceeds maximum %d pixels", height, constraints.MaxHeight)
	}

	totalPixels := int64(width) * int64(height)
	if constraints.MaxPixels > 0 && totalPixels > constraints.MaxPixels {
		return fmt.Errorf("image dimensions (%dx%d = %d pixels) exceed maximum %d pixels", width, height, totalPixels, constraints.MaxPixels)
	}

	return nil
}
