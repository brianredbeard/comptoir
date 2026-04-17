package rebac

// CheckRequest represents a permission check against SpiceDB
type CheckRequest struct {
	ResourceType string
	ResourceID   string
	Permission   string
	SubjectType  string
	SubjectID    string
}

// LookupRequest represents a resource or subject lookup
type LookupRequest struct {
	ResourceType string
	Permission   string
	SubjectType  string
	SubjectID    string
	Limit        int32
	Cursor       string
}

// LookupResult holds paginated lookup results
type LookupResult struct {
	ResourceIDs []string
	Cursor      string
}

// RelationshipUpdate represents a tuple write or delete
type RelationshipUpdate struct {
	Operation    RelationshipOp
	ResourceType string
	ResourceID   string
	Relation     string
	SubjectType  string
	SubjectID    string
}

// RelationshipOp is the operation type for relationship updates
type RelationshipOp int

const (
	RelationshipCreate RelationshipOp = iota
	RelationshipDelete
)
