package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
)

const (
	StatusPending       = "PENDING"
	StatusPublished     = "PUBLISHED"
	StatusFailed        = "FAILED"
	MaxDeliveryAttempts = 5
)

// RetryBackoff computes bounded exponential backoff between outbox retries.
func RetryBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	secs := 1 << uint(attempt)
	if secs > 60 {
		secs = 60
	}
	return time.Duration(secs) * time.Second
}

var ErrNotFound = errors.New("outbox event not found")

// Event represents a domain event persisted inside the service's ACID transaction
// before asynchronous dispatch to GCP Pub/Sub.
type Event struct {
	EventID     string          `json:"event_id" bson:"_id"`
	TenantID    string          `json:"tenant_id" bson:"tenant_id"`
	Topic       string          `json:"topic" bson:"topic"`
	EventType   string          `json:"event_type" bson:"event_type"`
	AggregateID string          `json:"aggregate_id" bson:"aggregate_id"`
	TxnID       string          `json:"txn_id" bson:"txn_id"`
	TraceID     string          `json:"trace_id" bson:"trace_id"`
	Payload     json.RawMessage `json:"payload" bson:"payload"`
	Status      string          `json:"status" bson:"status"` // PENDING | PUBLISHED | FAILED
	Attempts    int             `json:"attempts" bson:"attempts"`
	LastError   string          `json:"last_error,omitempty" bson:"last_error,omitempty"`
	NextRetryAt *time.Time      `json:"next_retry_at,omitempty" bson:"next_retry_at,omitempty"`
	CreatedAt   time.Time       `json:"created_at" bson:"created_at"`
	PublishedAt *time.Time      `json:"published_at,omitempty" bson:"published_at,omitempty"`
}

// Store abstracts transactional outbox persistence.
type Store interface {
	Append(ctx context.Context, evt Event) error
	ListPending(ctx context.Context, limit int) ([]Event, error)
	MarkPublished(ctx context.Context, eventID string) error
	MarkFailed(ctx context.Context, eventID, errMsg string) error
	CountPendingBefore(ctx context.Context, tenantID string, cutoffUTC time.Time) (int, error)
}

// BrokerPublisher dispatches outbox events to GCP Pub/Sub (or an in-memory bus).
type BrokerPublisher interface {
	Publish(ctx context.Context, evt Event) error
}

// NewEvent constructs a tenant-scoped transactional outbox record.
func NewEvent(ctx context.Context, topic, eventType, aggregateID, txnID string, payload any) (Event, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return Event{}, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return Event{}, err
	}
	return Event{
		EventID:     ulid.New(),
		TenantID:    sc.TenantID,
		Topic:       topic,
		EventType:   eventType,
		AggregateID: aggregateID,
		TxnID:       txnID,
		TraceID:     sc.TraceID,
		Payload:     raw,
		Status:      StatusPending,
		CreatedAt:   time.Now().UTC(),
	}, nil
}

// MemoryStore implements Store safely in memory for unit tests and local dev.
type MemoryStore struct {
	mu     sync.RWMutex
	events []Event
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

func (m *MemoryStore) Append(_ context.Context, evt Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if evt.Status == "" {
		evt.Status = StatusPending
	}
	m.events = append(m.events, evt)
	return nil
}

func (m *MemoryStore) ListPending(_ context.Context, limit int) ([]Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := time.Now().UTC()
	var out []Event
	for _, evt := range m.events {
		if evt.Status == StatusPending && (evt.NextRetryAt == nil || !evt.NextRetryAt.After(now)) {
			out = append(out, evt)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) MarkPublished(_ context.Context, eventID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for i := range m.events {
		if m.events[i].EventID == eventID {
			m.events[i].Status = StatusPublished
			m.events[i].PublishedAt = &now
			m.events[i].Attempts++
			return nil
		}
	}
	return ErrNotFound
}

func (m *MemoryStore) MarkFailed(_ context.Context, eventID, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.events {
		if m.events[i].EventID == eventID {
			m.events[i].Attempts++
			m.events[i].LastError = errMsg
			if m.events[i].Attempts >= MaxDeliveryAttempts {
				m.events[i].Status = StatusFailed
			} else {
				next := time.Now().UTC().Add(RetryBackoff(m.events[i].Attempts))
				m.events[i].NextRetryAt = &next
			}
			return nil
		}
	}
	return ErrNotFound
}

func (m *MemoryStore) CountPendingBefore(_ context.Context, tenantID string, cutoffUTC time.Time) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	for _, evt := range m.events {
		if evt.TenantID == tenantID && evt.Status == StatusPending && !evt.CreatedAt.After(cutoffUTC) {
			count++
		}
	}
	return count, nil
}

// All returns a snapshot of stored outbox events (useful for assertions).
func (m *MemoryStore) All() []Event {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Event, len(m.events))
	copy(out, m.events)
	return out
}

// Relay flushes pending outbox events to a BrokerPublisher.
type Relay struct {
	store     Store
	publisher BrokerPublisher
}

func NewRelay(store Store, publisher BrokerPublisher) *Relay {
	return &Relay{store: store, publisher: publisher}
}

func (r *Relay) FlushBatch(ctx context.Context, limit int) (int, error) {
	pending, err := r.store.ListPending(ctx, limit)
	if err != nil {
		return 0, err
	}
	dispatched := 0
	for _, evt := range pending {
		if err := r.publisher.Publish(ctx, evt); err != nil {
			_ = r.store.MarkFailed(ctx, evt.EventID, err.Error())
			continue
		}
		if err := r.store.MarkPublished(ctx, evt.EventID); err != nil {
			return dispatched, err
		}
		dispatched++
	}
	return dispatched, nil
}
