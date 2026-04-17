package audit

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"go.opentelemetry.io/otel/trace"
)

var (
	eventsDropped = promauto.NewCounter(prometheus.CounterOpts{
		Name: "chatplatform_audit_events_dropped_total",
		Help: "Total audit events dropped due to full buffer",
	})
)

// Logger provides async, fire-and-forget audit logging
type Logger struct {
	store   *Store
	eventCh chan *Event
	done    chan struct{}
}

// NewLogger creates a new audit logger with async background writer
func NewLogger(store *Store, bufferSize int) *Logger {
	if bufferSize <= 0 {
		bufferSize = 1000
	}

	l := &Logger{
		store:   store,
		eventCh: make(chan *Event, bufferSize),
		done:    make(chan struct{}),
	}

	go l.processEvents()
	return l
}

// Log records an audit event asynchronously (non-blocking)
func (l *Logger) Log(ctx context.Context, event *Event) {
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now()
	}

	// Extract OTLP trace ID from context
	if spanCtx := trace.SpanFromContext(ctx).SpanContext(); spanCtx.HasTraceID() {
		event.TraceID = spanCtx.TraceID().String()
	}

	select {
	case l.eventCh <- event:
	default:
		eventsDropped.Inc()
		slog.Warn("audit event dropped (buffer full)", "action", event.Action)
	}
}

// Close drains the buffer and stops the background writer
func (l *Logger) Close() {
	close(l.eventCh)
	select {
	case <-l.done:
	case <-time.After(5 * time.Second):
		slog.Warn("audit logger shutdown timed out, some events may be lost")
	}
}

func (l *Logger) processEvents() {
	defer close(l.done)

	batch := make([]*Event, 0, 100)
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case event, ok := <-l.eventCh:
			if !ok {
				// Channel closed — flush remaining
				if len(batch) > 0 {
					l.flush(batch)
				}
				return
			}
			batch = append(batch, event)
			if len(batch) >= 100 {
				l.flush(batch)
				batch = batch[:0]
			}

		case <-ticker.C:
			if len(batch) > 0 {
				l.flush(batch)
				batch = batch[:0]
			}
		}
	}
}

func (l *Logger) flush(events []*Event) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := l.store.BatchInsert(ctx, events); err != nil {
		slog.Error("audit batch insert failed, retrying", "error", err, "count", len(events))
		// Retry once
		if err := l.store.BatchInsert(ctx, events); err != nil {
			slog.Error("audit batch insert retry failed, events lost", "error", err, "count", len(events))
		}
	}
}
