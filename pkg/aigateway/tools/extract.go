package tools

import (
	"fmt"

	"github.com/mozilla-ai/any-llm-go/providers"
)

// MaxToolsPerRequest is the maximum number of tools allowed per request.
// Prevents unbounded SpiceDB lookups and potential cache pollution.
const MaxToolsPerRequest = 50

// ErrTooManyTools is returned when a request exceeds MaxToolsPerRequest.
var ErrTooManyTools = fmt.Errorf("request exceeds maximum of %d tools", MaxToolsPerRequest)

// ErrEmptyToolName is returned when a tool declaration has an empty function name.
var ErrEmptyToolName = fmt.Errorf("tool declaration has empty function name")

// ExtractToolIDsFromParams extracts and normalizes tool IDs from CompletionParams.Tools.
// Returns ErrTooManyTools if the request exceeds MaxToolsPerRequest (50).
// Returns nil, nil for empty or nil tool slices.
func ExtractToolIDsFromParams(tools []providers.Tool) ([]string, error) {
	if len(tools) == 0 {
		return nil, nil
	}

	if len(tools) > MaxToolsPerRequest {
		return nil, ErrTooManyTools
	}

	ids := make([]string, 0, len(tools))
	for i, tool := range tools {
		toolName := tool.Function.Name
		if toolName == "" {
			return nil, fmt.Errorf("tool[%d]: %w", i, ErrEmptyToolName)
		}
		ids = append(ids, NormalizeToolID(toolName))
	}

	return ids, nil
}
