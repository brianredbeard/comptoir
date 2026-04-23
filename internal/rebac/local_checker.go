package rebac

import "context"

// LocalChecker implements owner-all authorization for single-user LOCAL mode.
// Any authenticated request is granted — there is only one user.
type LocalChecker struct{}

// NewLocalChecker creates a local authorization checker for single-user mode
func NewLocalChecker(userID string) *LocalChecker {
	return &LocalChecker{}
}

// Check grants all permissions to any subject with a non-empty ID (authenticated)
func (c *LocalChecker) Check(ctx context.Context, req CheckRequest) (bool, error) {
	// Single-user LOCAL: any authenticated user (non-empty subject) owns everything
	return req.SubjectID != "", nil
}

// LookupResources returns all resources (no filtering in single-user mode)
func (c *LocalChecker) LookupResources(ctx context.Context, req LookupRequest) (*LookupResult, error) {
	// In single-user LOCAL mode, the user owns all resources
	// The actual resource list comes from the database query, not from authz
	// This is a pass-through that signals "no filtering needed"
	return &LookupResult{
		ResourceIDs: []string{}, // Empty signals "no authz filtering - check DB directly"
		Cursor:      "",
	}, nil
}

// LookupSubjects returns the requesting subject (single-user mode)
func (c *LocalChecker) LookupSubjects(ctx context.Context, req LookupRequest) ([]string, error) {
	return []string{req.SubjectID}, nil
}

// WriteRelationships is a no-op in single-user mode
func (c *LocalChecker) WriteRelationships(ctx context.Context, updates []RelationshipUpdate) error {
	// No relationships to manage in single-user mode
	return nil
}

// ReadRelationships returns empty in single-user mode
func (c *LocalChecker) ReadRelationships(ctx context.Context, req ReadRelationshipsRequest) ([]Relationship, error) {
	// No relationships to read in single-user mode
	return []Relationship{}, nil
}
