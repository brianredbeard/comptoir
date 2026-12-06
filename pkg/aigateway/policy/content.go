package policy

import (
	"encoding/json"
	"strings"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// ExtractText returns the textual content of a provider message. It handles
// string content, typed content-part slices, and the generic []any/map shape
// produced by direct JSON decoding. Guardrails must inspect every role and
// every multimodal text part, not just role=="user" string messages.
func ExtractText(content any) string {
	switch v := content.(type) {
	case nil:
		return ""
	case string:
		return v
	case []providers.ContentPart:
		var b strings.Builder
		for _, p := range v {
			if p.Text != "" {
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
				b.WriteString(p.Text)
			}
		}
		return b.String()
	case []any:
		var b strings.Builder
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok && txt != "" {
					if b.Len() > 0 {
						b.WriteByte('\n')
					}
					b.WriteString(txt)
				}
			}
		}
		return b.String()
	default:
		// Last-resort structural fallback for SDK-specific content shapes.
		raw, err := json.Marshal(v)
		if err != nil {
			return ""
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			if txt, ok := m["text"].(string); ok {
				return txt
			}
		}
		return ""
	}
}
