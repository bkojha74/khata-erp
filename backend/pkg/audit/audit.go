package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
)

var ErrBrokenHashChain = errors.New("audit hash chain verification failed")

// Event represents an immutable, hash-chained, tamper-evident audit trail record.
type Event struct {
	AuditID        string    `json:"audit_id" bson:"_id"`
	TenantID       string    `json:"tenant_id" bson:"tenant_id"`
	BranchID       string    `json:"branch_id,omitempty" bson:"branch_id,omitempty"`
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
	PrevAuditHash  string    `json:"prev_audit_hash,omitempty" bson:"prev_audit_hash,omitempty"`
	IntegrityHash  string    `json:"integrity_hash" bson:"integrity_hash"`
	IPAddress      string    `json:"ip_address,omitempty" bson:"ip_address,omitempty"`
	UserAgent      string    `json:"user_agent,omitempty" bson:"user_agent,omitempty"`
	DeviceID       string    `json:"device_id,omitempty" bson:"device_id,omitempty"`
	TimestampUTC   time.Time `json:"timestamp_utc" bson:"timestamp_utc"`
}

// Publisher persists or emits audit events to the Audit Service / WORM store.
type Publisher interface {
	Publish(ctx context.Context, evt Event) error
}

// BuildEvent creates a sealed Audit Event anchored to the verified SecurityContext.
func BuildEvent(ctx context.Context, action, entityType, entityID, txnID string, before, after any) (Event, error) {
	return BuildChainedEvent(ctx, "", action, entityType, entityID, txnID, before, after)
}

// BuildChainedEvent creates a sealed Audit Event linked to the previous per-tenant hash.
func BuildChainedEvent(ctx context.Context, prevHash, action, entityType, entityID, txnID string, before, after any) (Event, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return Event{}, err
	}
	evt := Event{
		AuditID:        ulid.New(),
		TenantID:       sc.TenantID,
		BranchID:       sc.BranchID,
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
		PrevAuditHash:  prevHash,
		TimestampUTC:   time.Now().UTC().Truncate(time.Millisecond),
	}
	evt.IntegrityHash = ComputeHash(evt)
	return evt, nil
}

func canonicalizeState(v any) any {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return v
	}
	return normalized
}

// ComputeHash deterministically hashes the canonical event payload (ignoring IntegrityHash itself).
func ComputeHash(evt Event) string {
	evt.IntegrityHash = ""
	evt.TimestampUTC = evt.TimestampUTC.UTC().Truncate(time.Millisecond)
	evt.BeforeState = canonicalizeState(evt.BeforeState)
	evt.AfterState = canonicalizeState(evt.AfterState)
	raw, _ := json.Marshal(evt)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// VerifyEventIntegrity verifies that an event's IntegrityHash matches its payload.
func VerifyEventIntegrity(evt Event) bool {
	if evt.IntegrityHash == "" {
		return false
	}
	return ComputeHash(evt) == evt.IntegrityHash
}

// VerifyChain validates integrity and per-tenant prev_audit_hash linkage across an ordered slice.
func VerifyChain(events []Event) error {
	var expectedPrev string
	for i, evt := range events {
		if !VerifyEventIntegrity(evt) {
			return fmt.Errorf("%w: tampered event at index %d (%s)", ErrBrokenHashChain, i, evt.AuditID)
		}
		if i > 0 && evt.PrevAuditHash != expectedPrev {
			return fmt.Errorf("%w: broken prev_audit_hash at index %d (%s)", ErrBrokenHashChain, i, evt.AuditID)
		}
		expectedPrev = evt.IntegrityHash
	}
	return nil
}

// MemoryPublisher records sealed, hash-chained audit events in memory for tests & local dev.
type MemoryPublisher struct {
	mu       sync.RWMutex
	byTenant map[string][]Event
}

func NewMemoryPublisher() *MemoryPublisher {
	return &MemoryPublisher{byTenant: make(map[string][]Event)}
}

func (p *MemoryPublisher) Publish(_ context.Context, evt Event) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := p.byTenant[evt.TenantID]
	if len(list) > 0 && evt.PrevAuditHash == "" {
		evt.PrevAuditHash = list[len(list)-1].IntegrityHash
		evt.IntegrityHash = ComputeHash(evt)
	} else if evt.IntegrityHash == "" {
		evt.IntegrityHash = ComputeHash(evt)
	}
	p.byTenant[evt.TenantID] = append(list, evt)
	return nil
}

func (p *MemoryPublisher) ListByTenant(tenantID string) []Event {
	p.mu.RLock()
	defer p.mu.RUnlock()
	src := p.byTenant[tenantID]
	out := make([]Event, len(src))
	copy(out, src)
	return out
}

// HTTPPublisher forwards sealed audit events to audit-service over internal HTTP.
type HTTPPublisher struct {
	BaseURL        string
	InternalSecret []byte
	Client         *http.Client
}

func (h *HTTPPublisher) Publish(ctx context.Context, evt Event) error {
	if h.Client == nil {
		h.Client = httpx.NewCloudRunClient(3 * time.Second)
	}
	raw, err := json.Marshal(evt)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.BaseURL+"/internal/v1/audit/events", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if sc, err := tenant.FromContext(ctx); err == nil {
		auth.InjectSignedSecurityHeaders(req.Header, sc, h.InternalSecret)
	} else if evt.TenantID != "" && len(h.InternalSecret) > 0 {
		sc := tenant.SecurityContext{
			TenantID:       evt.TenantID,
			BranchID:       evt.BranchID,
			ActorID:        evt.ActorID,
			ImpersonatorID: evt.ImpersonatorID,
			TraceID:        evt.TraceID,
		}
		auth.InjectSignedSecurityHeaders(req.Header, sc, h.InternalSecret)
	}
	if tc, ok := telemetry.TraceFromContext(ctx); ok && tc.TraceID != "" {
		req.Header.Set(telemetry.TraceparentHeader, fmt.Sprintf("00-%s-%s-01", tc.TraceID, tc.SpanID))
	}
	resp, err := h.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("audit-service returned status %d", resp.StatusCode)
	}
	return nil
}
