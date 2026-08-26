package rebac

// CheckRequest represents a permission check against SpiceDB
type CheckRequest struct {
	ResourceType    string
	ResourceID      string
	Permission      string
	SubjectType     string
	SubjectID       string
	SubjectRelation string // optional subject relation (e.g. "member" for team#member); "" = none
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
	Operation       RelationshipOp
	ResourceType    string
	ResourceID      string
	Relation        string
	SubjectType     string
	SubjectID       string
	SubjectRelation string // optional subject relation (e.g. "member" for team#member); "" = none
}

// RelationshipOp is the operation type for relationship updates
type RelationshipOp int

const (
	RelationshipCreate RelationshipOp = iota
	RelationshipDelete
)

// ReadRelationshipsRequest represents a request to read relationships on a resource
type ReadRelationshipsRequest struct {
	ResourceType string
	ResourceID   string
	Relation     string // optional filter — if empty, returns all relations
}

// Relationship represents a single relationship tuple from SpiceDB
type Relationship struct {
	ResourceType string
	ResourceID   string
	Relation     string
	SubjectType  string
	SubjectID    string
}
