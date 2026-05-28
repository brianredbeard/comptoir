package openaicompat

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
)

// buildGatewayContext constructs a GatewayContext from request components.
// Determines RequestMode from principal type and workspace presence.
// Phase 8: Extracts X-Chargeback-Tags header for supplemental cost attribution.
func buildGatewayContext(r *http.Request, principal core.Principal, workspaceID *uuid.UUID, endpointID uuid.UUID) (core.GatewayContext, error) {
	var mode core.RequestMode
	switch {
	case principal.SubjectType == core.SubjectTypeServiceAccount:
		mode = core.ModeServiceAccount
	case workspaceID != nil:
		mode = core.ModeWorkspaceScoped
	default:
		mode = core.ModeUserPersonal
	}

	// Extract and validate chargeback tags from header
	var chargebackTags []string
	if tagHeader := r.Header.Get("X-Chargeback-Tags"); tagHeader != "" {
		// Split by comma
		rawTags := strings.Split(tagHeader, ",")
		for _, tag := range rawTags {
			tag = strings.TrimSpace(tag)
			if tag != "" {
				chargebackTags = append(chargebackTags, tag)
			}
		}

		// Validate tags (reject with 400 on invalid)
		if err := core.ValidateChargebackTags(chargebackTags); err != nil {
			return core.GatewayContext{}, err
		}
	}

	// Extract gateway key ID for integration-key budget enforcement
	var integrationKeyID *uuid.UUID
	if pc := auth.PrincipalFromContext(r.Context()); pc != nil && pc.GatewayKeyID != nil {
		integrationKeyID = pc.GatewayKeyID
	}

	return core.GatewayContext{
		RequestMode:      mode,
		EndpointID:       &endpointID,
		WorkspaceID:      workspaceID,
		IntegrationKeyID: integrationKeyID,
		ChargebackTags:   chargebackTags,
	}, nil
}
