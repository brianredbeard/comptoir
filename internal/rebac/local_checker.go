package rebac

import "context"

// LocalChecker implements owner-all authorization for single-user LOCAL mode
// The single authenticated user is implicitly the owner of all resources
type LocalChecker struct {
	userID string
}

// NewLocalChecker creates a local authorization checker for a single user
func NewLocalChecker(userID string) *LocalChecker {
	return &LocalChecker{userID: userID}
}

// Check grants all permissions to the authenticated user, denies others
func (c *LocalChecker) Check(ctx context.Context, req CheckRequest) (bool, error) {
	// Single-user mode: the authenticated user owns everything
	return req.SubjectID == c.userID, nil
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

// LookupSubjects returns the single user for all resources
func (c *LocalChecker) LookupSubjects(ctx context.Context, req LookupRequest) ([]string, error) {
	// Single-user mode: only one subject exists
	return []string{c.userID}, nil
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
