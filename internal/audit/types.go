package audit

import (
	"encoding/json"
	"net"
	"time"
)

// Event represents an audit log entry
type Event struct {
	Timestamp    time.Time       `json:"timestamp" db:"timestamp"`
	ActorID      string          `json:"actor_id" db:"actor_id"`
	ActorType    string          `json:"actor_type" db:"actor_type"`
	Action       string          `json:"action" db:"action"`
	ResourceType string          `json:"resource_type" db:"resource_type"`
	ResourceID   string          `json:"resource_id" db:"resource_id"`
	Detail       json.RawMessage `json:"detail,omitempty" db:"detail"`
	IPAddress    net.IP          `json:"ip_address,omitempty" db:"ip_address"`
	TraceID      string          `json:"trace_id,omitempty" db:"trace_id"`
}

// QueryFilter defines filters for querying audit log
type QueryFilter struct {
	ActorID      string
	Action       string
	ResourceType string
	ResourceID   string
	From         *time.Time
	To           *time.Time
	Limit        int
	Offset       int
}
