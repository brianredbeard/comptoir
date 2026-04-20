package chat

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDetectCategory(t *testing.T) {
	tests := []struct {
		mimeType string
		filename string
		expected string
	}{
		{"image/png", "photo.png", "image"},
		{"image/jpeg", "photo.jpg", "image"},
		{"image/gif", "animation.gif", "image"},
		{"image/webp", "photo.webp", "image"},
		{"text/x-python", "script.py", "code"},
		{"application/javascript", "app.js", "code"},
		{"text/x-go", "main.go", "code"},
		{"application/json", "data.json", "code"},
		{"text/plain", "notes.txt", "text"},
		{"text/markdown", "readme.md", "text"},
		{"application/pdf", "document.pdf", "pdf"},
		{"text/x-python-script", "script.py", "code"},      // Browser variant
		{"application/octet-stream", "script.py", "code"},   // Fallback to extension
		{"application/octet-stream", "app.ts", "code"},
		{"application/octet-stream", "unknown.bin", "file"},
	}

	for _, tt := range tests {
		t.Run(tt.mimeType+"_"+tt.filename, func(t *testing.T) {
			category := DetectCategory(tt.mimeType, tt.filename)
			assert.Equal(t, tt.expected, category)
		})
	}
}

func TestDetectLanguage(t *testing.T) {
	tests := []struct {
		filename string
		expected string
	}{
		{"script.py", "python"},
		{"app.js", "javascript"},
		{"app.ts", "typescript"},
		{"main.go", "go"},
		{"lib.rs", "rust"},
		{"Main.java", "java"},
		{"app.rb", "ruby"},
		{"script.sh", "bash"},
		{"config.json", "json"},
		{"config.yaml", "yaml"},
		{"config.yml", "yaml"},
		{"Cargo.toml", "toml"},
		{"file.c", "c"},
		{"file.cpp", "cpp"},
		{"notes.txt", ""},
	}

	for _, tt := range tests {
		t.Run(tt.filename, func(t *testing.T) {
			lang := DetectLanguage(tt.filename)
			assert.Equal(t, tt.expected, lang)
		})
	}
}

func TestExtractText(t *testing.T) {
	t.Run("extracts plain text", func(t *testing.T) {
		content := []byte("Hello world\nThis is a test")
		extracted, lang := ExtractText("text", "test.txt", content)
		assert.Equal(t, "Hello world\nThis is a test", extracted)
		assert.Empty(t, lang)
	})

	t.Run("wraps code in markdown block", func(t *testing.T) {
		content := []byte("def hello():\n    print('world')")
		extracted, lang := ExtractText("code", "script.py", content)
		assert.Contains(t, extracted, "```python")
		assert.Contains(t, extracted, "def hello():")
		assert.Contains(t, extracted, "```")
		assert.Equal(t, "python", lang)
	})

	t.Run("returns empty for non-text categories", func(t *testing.T) {
		content := []byte("binary data")
		extracted, lang := ExtractText("image", "photo.png", content)
		assert.Empty(t, extracted)
		assert.Empty(t, lang)
	})
}

func TestDetermineMode(t *testing.T) {
	t.Run("small text defaults to full", func(t *testing.T) {
		extracted := string(make([]byte, 1000)) // 1KB
		mode := DetermineMode("text", extracted)
		assert.Equal(t, "full", mode)
	})

	t.Run("large text defaults to rag", func(t *testing.T) {
		extracted := string(make([]byte, 60000)) // 60KB
		mode := DetermineMode("text", extracted)
		assert.Equal(t, "rag", mode)
	})

	t.Run("images always full", func(t *testing.T) {
		mode := DetermineMode("image", "")
		assert.Equal(t, "full", mode)
	})
}

func TestExtractPDFText(t *testing.T) {
	t.Run("returns empty for unparseable PDF", func(t *testing.T) {
		invalidPDF := []byte("not a real pdf")
		text, pageCount, err := ExtractPDFText(invalidPDF)
		assert.NoError(t, err) // Should not error, just return empty
		assert.Empty(t, text)
		assert.Zero(t, pageCount)
	})

	t.Run("extracts text from simple PDF", func(t *testing.T) {
		// Minimal valid PDF with text
		// This is a simplified test — real integration test will use actual PDF files
		t.Skip("Requires actual PDF test file — verify during integration")
	})
}
