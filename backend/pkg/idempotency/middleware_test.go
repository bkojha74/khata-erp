package idempotency_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/tenant"
)

func TestMiddleware_ReplaysWithoutReexecuting(t *testing.T) {
	store := idempotency.NewMemoryStore()
	var calls atomic.Int32

	handler := idempotency.Middleware(store, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"txn_id":"01JTEST"}`))
	}))

	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_01",
		ActorID:  "usr_01",
	})

	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sales", nil).WithContext(ctx)
		req.Header.Set(idempotency.HeaderKey, "idem-abc-123")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("call %d: got status %d, want 201", i, rec.Code)
		}
	}

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected underlying handler to execute once, executed %d times", got)
	}
}
