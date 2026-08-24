package chat

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"log/slog"
	"net/http"
	"os"

	"golang.org/x/image/draw"
)

// maxDecodePixels caps the total pixel count (width*height) an image may declare
// before we attempt to decode it. A small, highly-compressed file can declare
// enormous dimensions and force a multi-gigabyte RGBA allocation on decode
// (decompression bomb). 40 megapixels comfortably covers legitimate uploads
// (e.g. 8K is ~33 MP) while bounding the worst-case buffer to ~160 MiB. TM-023.
const maxDecodePixels = 40 * 1000 * 1000

// ReadImageAsDataURL reads an image file, resizes if needed, and returns a base64 data URL.
// maxDim is the maximum dimension (width or height) - images larger are resized proportionally.
func ReadImageAsDataURL(filePath string, maxDim int) (string, error) {
	// Check file size
	info, err := os.Stat(filePath)
	if err != nil {
		return "", fmt.Errorf("stat file: %w", err)
	}
	if info.Size() > 20*1024*1024 {
		return "", fmt.Errorf("file too large: %d bytes (max 20MB)", info.Size())
	}

	// Read file
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("read file: %w", err)
	}

	// Detect actual MIME type (don't trust stored value)
	mimeType := http.DetectContentType(data)
	if !isImageMIME(mimeType) {
		return "", fmt.Errorf("not an image file: detected MIME %s", mimeType)
	}

	// Additional size check for GIF/WebP
	if (mimeType == "image/gif" || mimeType == "image/webp") && info.Size() > 5*1024*1024 {
		return "", fmt.Errorf("GIF/WebP file too large: %d bytes (max 5MB)", info.Size())
	}

	// Reject decompression bombs before decoding: inspect the declared pixel
	// dimensions (cheap, header-only) and refuse anything that would allocate an
	// oversized pixel buffer. TM-023.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("decode image config: %w", err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxDecodePixels {
		return "", fmt.Errorf("image dimensions too large: %dx%d (max %d pixels)", cfg.Width, cfg.Height, maxDecodePixels)
	}

	// Decode image
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("decode image: %w", err)
	}

	// Check if resize needed
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	longestSide := max(width, height)

	var resized image.Image = img
	if longestSide > maxDim {
		// Calculate new dimensions maintaining aspect ratio
		var newWidth, newHeight int
		if width > height {
			newWidth = maxDim
			newHeight = (height * maxDim) / width
		} else {
			newHeight = maxDim
			newWidth = (width * maxDim) / height
		}

		// Resize using high-quality bilinear interpolation
		dst := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))
		draw.BiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Over, nil)
		resized = dst

		// Log resize operation
		slog.Debug("resized image", "original", fmt.Sprintf("%dx%d", width, height), "resized", fmt.Sprintf("%dx%d", newWidth, newHeight), "path", filePath)
	}

	// Encode to appropriate format
	var buf bytes.Buffer
	var outputFormat string

	switch format {
	case "jpeg":
		outputFormat = "image/jpeg"
		if err := jpeg.Encode(&buf, resized, &jpeg.Options{Quality: 90}); err != nil {
			return "", fmt.Errorf("encode JPEG: %w", err)
		}
	case "png", "gif", "webp":
		// GIF and WebP decoded to static image, re-encode as PNG
		outputFormat = "image/png"
		if err := png.Encode(&buf, resized); err != nil {
			return "", fmt.Errorf("encode PNG: %w", err)
		}
	default:
		// Fallback to PNG for unknown formats
		outputFormat = "image/png"
		if err := png.Encode(&buf, resized); err != nil {
			return "", fmt.Errorf("encode PNG: %w", err)
		}
	}

	// Base64 encode
	encoded := base64.StdEncoding.EncodeToString(buf.Bytes())
	return fmt.Sprintf("data:%s;base64,%s", outputFormat, encoded), nil
}

func isImageMIME(mimeType string) bool {
	switch mimeType {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}
