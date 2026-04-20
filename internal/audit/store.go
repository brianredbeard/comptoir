package audit

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolInterface abstracts pgxpool for testing
type PoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Store handles audit log persistence
type Store struct {
	pool PoolInterface
}

// NewStore creates a new audit store
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Insert writes an audit event to the database
func (s *Store) Insert(ctx context.Context, event *Event) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO audit_log (timestamp, actor_id, actor_type, action, resource_type, resource_id, detail, ip_address, trace_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, event.Timestamp, event.ActorID, event.ActorType, event.Action,
		event.ResourceType, event.ResourceID, event.Detail, event.IPAddress, event.TraceID)
	if err != nil {
		return fmt.Errorf("insert audit event: %w", err)
	}
	return nil
}

// BatchInsert writes multiple events in a single statement
func (s *Store) BatchInsert(ctx context.Context, events []*Event) error {
	if len(events) == 0 {
		return nil
	}

	// Build batch insert
	values := make([]string, 0, len(events))
	args := make([]interface{}, 0, len(events)*9)

	for i, e := range events {
		offset := i * 9
		values = append(values, fmt.Sprintf(
			"($%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d, $%d)",
			offset+1, offset+2, offset+3, offset+4, offset+5, offset+6, offset+7, offset+8, offset+9,
		))
		args = append(args, e.Timestamp, e.ActorID, e.ActorType, e.Action,
			e.ResourceType, e.ResourceID, e.Detail, e.IPAddress, e.TraceID)
	}

	query := fmt.Sprintf(`
		INSERT INTO audit_log (timestamp, actor_id, actor_type, action, resource_type, resource_id, detail, ip_address, trace_id)
		VALUES %s
	`, strings.Join(values, ", "))

	_, err := s.pool.Exec(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("batch insert audit events: %w", err)
	}
	return nil
}

// Query retrieves audit events with optional filters
func (s *Store) Query(ctx context.Context, filter QueryFilter) ([]*Event, error) {
	if filter.Limit <= 0 || filter.Limit > 200 {
		filter.Limit = 50
	}

	conditions := []string{"1=1"}
	args := []interface{}{}
	argIdx := 1

	if filter.ActorID != "" {
		conditions = append(conditions, fmt.Sprintf("actor_id = $%d", argIdx))
		args = append(args, filter.ActorID)
		argIdx++
	}
	if filter.Action != "" {
		conditions = append(conditions, fmt.Sprintf("action = $%d", argIdx))
		args = append(args, filter.Action)
		argIdx++
	}
	if filter.ResourceType != "" {
		conditions = append(conditions, fmt.Sprintf("resource_type = $%d", argIdx))
		args = append(args, filter.ResourceType)
		argIdx++
	}
	if filter.ResourceID != "" {
		conditions = append(conditions, fmt.Sprintf("resource_id = $%d", argIdx))
		args = append(args, filter.ResourceID)
		argIdx++
	}
	if filter.From != nil {
		conditions = append(conditions, fmt.Sprintf("timestamp >= $%d", argIdx))
		args = append(args, *filter.From)
		argIdx++
	}
	if filter.To != nil {
		conditions = append(conditions, fmt.Sprintf("timestamp <= $%d", argIdx))
		args = append(args, *filter.To)
		argIdx++
	}

	query := fmt.Sprintf(`
		SELECT timestamp, actor_id, actor_type, action, resource_type, resource_id, detail, ip_address, trace_id
		FROM audit_log
		WHERE %s
		ORDER BY timestamp DESC
		LIMIT $%d OFFSET $%d
	`, strings.Join(conditions, " AND "), argIdx, argIdx+1)

	args = append(args, filter.Limit, filter.Offset)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query audit log: %w", err)
	}
	defer rows.Close()

	var events []*Event
	for rows.Next() {
		e := &Event{}
		if err := rows.Scan(
			&e.Timestamp, &e.ActorID, &e.ActorType, &e.Action,
			&e.ResourceType, &e.ResourceID, &e.Detail, &e.IPAddress, &e.TraceID,
		); err != nil {
			return nil, fmt.Errorf("scan audit event: %w", err)
		}
		events = append(events, e)
	}

	return events, rows.Err()
}
