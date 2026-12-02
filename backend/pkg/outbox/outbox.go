package outbox

import (
	"context"
	"encoding/json"
	"time"

	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
)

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
	Status      string          `json:"status" bson:"status"` // PENDING | PUBLISHED
	CreatedAt   time.Time       `json:"created_at" bson:"created_at"`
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
		Status:      "PENDING",
		CreatedAt:   time.Now().UTC(),
	}, nil
}
