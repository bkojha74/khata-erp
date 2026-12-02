package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
)

// Event represents an immutable, tamper-evident audit trail record.
type Event struct {
	AuditID        string    `json:"audit_id" bson:"_id"`
	TenantID       string    `json:"tenant_id" bson:"tenant_id"`
	ActorID        string    `json:"actor_id" bson:"actor_id"`
	ImpersonatorID string    `json:"impersonator_id,omitempty" bson:"impersonator_id,omitempty"`
	RoleName       string    `json:"role_name" bson:"role_name"`
	Action         string    `json:"action" bson:"action"`
	EntityType     string    `json:"entity_type" bson:"entity_type"`
	EntityID       string    `json:"entity_id" bson:"entity_id"`
	TxnID          string    `json:"txn_id,omitempty" bson:"txn_id,omitempty"`
	TraceID        string    `json:"trace_id" bson:"trace_id"`
	BeforeState    any       `json:"before_state,omitempty" bson:"before_state,omitempty"`
	AfterState     any       `json:"after_state,omitempty" bson:"after_state,omitempty"`
	IntegrityHash  string    `json:"integrity_hash" bson:"integrity_hash"`
	TimestampUTC   time.Time `json:"timestamp_utc" bson:"timestamp_utc"`
}

// Publisher persists or emits audit events to the Audit Service / WORM store.
type Publisher interface {
	Publish(ctx context.Context, evt Event) error
}

// BuildEvent creates a sealed Audit Event anchored to the verified SecurityContext.
func BuildEvent(ctx context.Context, action, entityType, entityID, txnID string, before, after any) (Event, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return Event{}, err
	}
	evt := Event{
		AuditID:        ulid.New(),
		TenantID:       sc.TenantID,
		ActorID:        sc.ActorID,
		ImpersonatorID: sc.ImpersonatorID,
		RoleName:       sc.RoleName,
		Action:         action,
		EntityType:     entityType,
		EntityID:       entityID,
		TxnID:          txnID,
		TraceID:        sc.TraceID,
		BeforeState:    before,
		AfterState:     after,
		TimestampUTC:   time.Now().UTC(),
	}
	evt.IntegrityHash = computeHash(evt)
	return evt, nil
}

func computeHash(evt Event) string {
	raw, _ := json.Marshal(evt)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
