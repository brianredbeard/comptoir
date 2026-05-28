package openaicompat

import "github.com/redhat/chatplatform/pkg/aigateway/core"

// Re-export well-known endpoint IDs from core for handler convenience.
var (
	EndpointChatCompletions = core.EndpointChatCompletions
	EndpointResponses       = core.EndpointResponses
	EndpointModelList       = core.EndpointModelList
	EndpointModelDetail     = core.EndpointModelDetail
)
