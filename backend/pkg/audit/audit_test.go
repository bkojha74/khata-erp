package audit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/tenant"
)

func TestMemoryPublisher_HashChainVerification(t *testing.T) {
	pub := audit.NewMemoryPublisher()
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		BranchID: "br_1",
		ActorID:  "usr_1",
		RoleName: "TENANT_ADMIN",
		TraceID:  "trace_abc",
	})

	e1, err := audit.BuildEvent(ctx, "ITEM_CREATED", "item", "itm_1", "txn_1", nil, map[string]any{"sku": "RICE-5KG"})
	if err != nil {
		t.Fatalf("build e1: %v", err)
	}
	e2, err := audit.BuildEvent(ctx, "PRICE_UPDATED", "item", "itm_1", "txn_2", map[string]any{"price": 50000}, map[string]any{"price": 55000})
	if err != nil {
		t.Fatalf("build e2: %v", err)
	}

	_ = pub.Publish(ctx, e1)
	_ = pub.Publish(ctx, e2)

	events := pub.ListByTenant("ten_1")
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[1].PrevAuditHash != events[0].IntegrityHash {
		t.Fatalf("expected hash chain link, got prev=%s want=%s", events[1].PrevAuditHash, events[0].IntegrityHash)
	}
	if err := audit.VerifyChain(events); err != nil {
		t.Fatalf("verify chain failed: %v", err)
	}

	// Tamper with payload and verify detection
	events[0].Action = "TAMPERED"
	if err := audit.VerifyChain(events); !errors.Is(err, audit.ErrBrokenHashChain) {
		t.Fatalf("expected ErrBrokenHashChain on tampered event, got %v", err)
	}
}
