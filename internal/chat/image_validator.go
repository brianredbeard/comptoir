package chat

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	_ "golang.org/x/image/webp"
)

// ImageDimensionConstraints defines the maximum allowed image dimensions
type ImageDimensionConstraints struct {
	MaxPixels int64 // Maximum pixel count (width * height)
	MaxWidth  int   // Maximum width in pixels
	MaxHeight int   // Maximum height in pixels
}

// DefaultImageConstraints provides sensible defaults for image uploads.
// Shared with ReadImageAsDataURL to ensure consistent protection (TM-023).
// 40MP comfortably covers legitimate uploads (e.g. 8K is ~33 MP) while bounding decompression bombs.
var DefaultImageConstraints = ImageDimensionConstraints{
	MaxPixels: 40 * 1000 * 1000, // 40MP (shared with ReadImageAsDataURL)
	MaxWidth:  10000,            // 10k pixels max in either dimension
	MaxHeight: 10000,
}

// ValidateImageDimensions reads the image header and validates dimensions without decoding the full image.
// For registered image formats (JPEG, PNG, GIF, WebP), returns an error if dimensions exceed constraints.
// For unregistered formats (HEIC, TIFF, BMP, AVIF, SVG, ICO, etc.), allows through — the 32MB
// byte cap still protects DoS, and we can't validate dimensions for formats we can't decode.
// Returns an error only if dimensions are successfully read AND exceed constraints.
func ValidateImageDimensions(data []byte, contentType string) error {
	// Only validate for image content types
	if !isImageContentType(contentType) {
		return nil // Not an image, skip validation
	}

	// Decode just the header (DecodeConfig only reads headers)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// Unknown format or corrupt data: allow through if it's a format we don't recognize
		// (byte cap still applies). Only reject if it's a format we CAN decode but data is corrupt.
		// image.ErrFormat is returned for unregistered formats; for registered formats,
		// other errors (like "unexpected EOF") indicate corruption of a known format.
		// We can't cleanly distinguish, so err toward ALLOW (byte cap is the safety net).
		// This prevents breaking legitimate uploads of HEIC, TIFF, BMP, AVIF, SVG, ICO, etc.
		return nil // Allow through; byte cap (32MB) still protects against DoS
	}

	return validateDimensions(cfg.Width, cfg.Height, DefaultImageConstraints)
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
