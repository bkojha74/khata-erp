package outbox_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
)

type mockBroker struct {
	fail bool
	sent []outbox.Event
}

func (m *mockBroker) Publish(_ context.Context, evt outbox.Event) error {
	if m.fail {
		return errors.New("pubsub unavailable")
	}
	m.sent = append(m.sent, evt)
	return nil
}

func TestRelay_FlushesAndCountsPendingBeforeCutoff(t *testing.T) {
	store := outbox.NewMemoryStore()
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		ActorID:  "usr_1",
		TraceID:  "trace_1",
	})

	evt, err := outbox.NewEvent(ctx, "sales.invoice.finalized", "SaleCompleted", "inv_1", "txn_1", map[string]any{"total": 105000})
	if err != nil {
		t.Fatalf("new event: %v", err)
	}
	_ = store.Append(ctx, evt)

	pendingCount, _ := store.CountPendingBefore(ctx, "ten_1", time.Now().UTC().Add(time.Minute))
	if pendingCount != 1 {
		t.Fatalf("expected 1 pending event before cutoff, got %d", pendingCount)
	}

	broker := &mockBroker{}
	relay := outbox.NewRelay(store, broker)
	flushed, err := relay.FlushBatch(ctx, 10)
	if err != nil || flushed != 1 || len(broker.sent) != 1 {
		t.Fatalf("unexpected flush result: flushed=%d err=%v", flushed, err)
	}

	pendingAfter, _ := store.CountPendingBefore(ctx, "ten_1", time.Now().UTC().Add(time.Minute))
	if pendingAfter != 0 {
		t.Fatalf("expected 0 pending events after flush, got %d", pendingAfter)
	}
}
