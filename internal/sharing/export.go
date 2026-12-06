package sharing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jung-kurt/gofpdf"
	"github.com/redhat/chatplatform/pkg/models"
)

// ExportMarkdown converts a conversation to Markdown format
func ExportMarkdown(conv *models.Conversation, messages []*models.Message) (string, error) {
	var b strings.Builder

	b.WriteString("# ")
	b.WriteString(conv.Title)
	b.WriteString("\n\n")

	for _, msg := range messages {
		// Role header
		role := msg.Role
		if msg.Role == "assistant" && msg.ModelID != "" {
			role = fmt.Sprintf("AI (%s)", msg.ModelID)
		} else if msg.Role == "user" {
			role = "User"
		} else if msg.Role == "system" {
			role = "System"
		}

		b.WriteString("## ")
		b.WriteString(role)
		b.WriteString("\n\n")

		// Content
		b.WriteString(msg.Content)
		b.WriteString("\n\n---\n\n")
	}

	return b.String(), nil
}

// ExportJSON converts a conversation to JSON format
func ExportJSON(conv *models.Conversation, messages []*models.Message) (string, error) {
	data := map[string]interface{}{
		// Reuse the share projection: exports must not reintroduce the system
		// prompt, tenant IDs, or arbitrary metadata that the share views exclude.
		"conversation": newSharedConversationView(conv),
		"messages":     messages,
	}

	bytes, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshaling JSON: %w", err)
	}

	return string(bytes), nil
}

// ExportPDF converts a conversation to PDF format
func ExportPDF(conv *models.Conversation, messages []*models.Message) ([]byte, error) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.AddPage()
	pdf.SetFont("Arial", "B", 16)

	// Title
	pdf.Cell(0, 10, conv.Title)
	pdf.Ln(12)

	pdf.SetFont("Arial", "", 11)

	for _, msg := range messages {
		// Role header
		pdf.SetFont("Arial", "B", 12)
		role := msg.Role
		if msg.Role == "assistant" && msg.ModelID != "" {
			role = fmt.Sprintf("AI (%s)", msg.ModelID)
		} else if msg.Role == "user" {
			role = "User"
		} else if msg.Role == "system" {
			role = "System"
		}

		pdf.Cell(0, 8, role)
		pdf.Ln(10)

		// Content
		pdf.SetFont("Arial", "", 11)
		pdf.MultiCell(0, 5, msg.Content, "", "", false)
		pdf.Ln(8)

		// Separator
		pdf.SetDrawColor(200, 200, 200)
		pdf.Line(10, pdf.GetY(), 200, pdf.GetY())
		pdf.Ln(8)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("generating PDF: %w", err)
	}

	return buf.Bytes(), nil
}
