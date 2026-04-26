package policy

import "errors"

// ErrPolicyDenied indicates a policy stage denied the request.
// Handlers map this to HTTP 403 (distinct from core.ErrUnauthorized which is 401).
var ErrPolicyDenied = errors.New("policy denied")
