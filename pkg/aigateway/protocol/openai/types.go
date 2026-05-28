package openai

// Model represents an OpenAI-compatible model in the /v1/models endpoint.
type Model struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

// ModelListResponse is the envelope for GET /openai/v1/models.
type ModelListResponse struct {
	Object string  `json:"object"`
	Data   []Model `json:"data"`
}

// ModelCapabilities represents a model's feature support.
type ModelCapabilities struct {
	SupportsTools    bool `json:"supports_tools"`
	MaxContextTokens int  `json:"max_context_tokens,omitempty"`
}

// ModelDetailResponse is the response for GET /openai/v1/models/{id}.
// Extends the standard Model format with capability metadata.
type ModelDetailResponse struct {
	ID           string            `json:"id"`
	Object       string            `json:"object"`
	Created      int64             `json:"created"`
	OwnedBy      string            `json:"owned_by"`
	Capabilities ModelCapabilities `json:"capabilities"`
}

// Error represents an OpenAI-format error response.
// See: https://platform.openai.com/docs/guides/error-codes
type Error struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail contains the error details.
type ErrorDetail struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Param   *string `json:"param"`
	Code    *string `json:"code"`
}
