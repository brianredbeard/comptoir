package chat

import (
	"bytes"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/ledongthuc/pdf"
)

// DetectCategory maps MIME type and filename to a category
func DetectCategory(mimeType, filename string) string {
	// Check MIME type first
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case mimeType == "application/pdf":
		return "pdf"
	case isCodeMIME(mimeType):
		return "code"
	case isTextMIME(mimeType):
		return "text"
	}

	// Fallback to extension when MIME is generic
	if mimeType == "application/octet-stream" || mimeType == "" {
		ext := strings.ToLower(filepath.Ext(filename))
		if isCodeExtension(ext) {
			return "code"
		}
		if isTextExtension(ext) {
			return "text"
		}
	}

	return "file"
}

func isCodeMIME(mimeType string) bool {
	codeMIMEs := []string{
		"text/x-python",
		"text/x-python-script",
		"application/x-python",
		"application/javascript",
		"text/javascript",
		"text/x-typescript",
		"application/json",
		"text/x-go",
		"text/x-c",
		"text/x-c++",
		"text/x-csrc",
		"text/x-java",
		"text/x-java-source",
		"text/x-ruby",
		"text/x-rust",
		"text/x-rustsrc",
		"application/x-yaml",
		"text/yaml",
		"text/x-shellscript",
		"application/x-sh",
		"application/x-shellscript",
		"text/x-script.python",
		"application/toml",
		"text/x-toml",
	}
	for _, mime := range codeMIMEs {
		if mimeType == mime {
			return true
		}
	}
	return false
}

func isTextMIME(mimeType string) bool {
	textMIMEs := []string{
		"text/plain",
		"text/markdown",
		"text/csv",
		"text/html",
		"text/xml",
	}
	for _, mime := range textMIMEs {
		if mimeType == mime {
			return true
		}
	}
	return false
}

func isCodeExtension(ext string) bool {
	codeExts := map[string]bool{
		".py":   true,
		".js":   true,
		".ts":   true,
		".tsx":  true,
		".jsx":  true,
		".go":   true,
		".rs":   true,
		".java": true,
		".rb":   true,
		".c":    true,
		".cpp":  true,
		".h":    true,
		".sh":   true,
		".bash": true,
		".json": true,
		".yaml": true,
		".yml":  true,
		".toml": true,
	}
	return codeExts[ext]
}

func isTextExtension(ext string) bool {
	textExts := map[string]bool{
		".txt": true,
		".md":  true,
		".csv": true,
	}
	return textExts[ext]
}

// DetectLanguage returns the language identifier for syntax highlighting
func DetectLanguage(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	langMap := map[string]string{
		".py":   "python",
		".js":   "javascript",
		".ts":   "typescript",
		".tsx":  "typescript",
		".jsx":  "javascript",
		".go":   "go",
		".rs":   "rust",
		".java": "java",
		".rb":   "ruby",
		".c":    "c",
		".cpp":  "cpp",
		".h":    "c",
		".sh":   "bash",
		".bash": "bash",
		".json": "json",
		".yaml": "yaml",
		".yml":  "yaml",
		".toml": "toml",
	}
	return langMap[ext]
}

// ExtractText extracts text content from a file and optionally wraps it in markdown
func ExtractText(category, filename string, content []byte) (extracted string, language string) {
	if category != "text" && category != "code" {
		return "", ""
	}

	text := string(content)

	if category == "code" {
		lang := DetectLanguage(filename)
		if lang != "" {
			return fmt.Sprintf("```%s\n%s\n```", lang, text), lang
		}
		return fmt.Sprintf("```\n%s\n```", text), ""
	}

	// Plain text
	return text, ""
}

// DetermineMode decides whether to use full or rag mode based on extracted text size
func DetermineMode(category string, extractedText string) string {
	// Images are always full mode (no text extraction)
	if category == "image" {
		return "full"
	}

	// For text/code/pdf, check extracted text size threshold
	const threshold = 50 * 1024 // 50KB
	if len(extractedText) > threshold {
		return "rag"
	}
	return "full"
}

// ExtractPDFText extracts text content from a PDF file
func ExtractPDFText(content []byte) (text string, pageCount int, err error) {
	reader := bytes.NewReader(content)
	pdfReader, err := pdf.NewReader(reader, int64(len(content)))
	if err != nil {
		// Not a valid PDF or encrypted — gracefully degrade
		slog.Warn("PDF parsing failed", "error", err)
		return "", 0, nil
	}

	numPages := pdfReader.NumPage()
	var textParts []string

	for i := 1; i <= numPages; i++ {
		page := pdfReader.Page(i)
		if page.V.IsNull() {
			continue
		}

		pageText, err := page.GetPlainText(nil)
		if err != nil {
			slog.Warn("extract PDF page text failed", "page", i, "error", err)
			continue
		}

		if pageText != "" {
			textParts = append(textParts, pageText)
		}
	}

	if len(textParts) == 0 {
		return "", numPages, nil
	}

	return strings.Join(textParts, "\n---\n"), numPages, nil
}
