package httpadapter_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	httpadapter "github.com/khata-erp/backend/services/sales-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/sales-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/sales-service/internal/application"
)

type mockInvClient struct{}

func (mockInvClient) ReserveStock(_ context.Context, _, _ string, lines []application.ReserveLineReq) ([]application.ReservedLine, error) {
	out := make([]application.ReservedLine, len(lines))
	for i, l := range lines {
		out[i] = application.ReservedLine{ItemID: l.ItemID, SKU: "SKU1", Name: "Item 1", UnitWACPaise: 30000}
	}
	return out, nil
}
func (mockInvClient) ConfirmReservation(_ context.Context, _ string) error { return nil }
func (mockInvClient) ReleaseReservation(_ context.Context, _ string) error { return nil }
func (mockInvClient) RestoreReturnStock(_ context.Context, _ string, _ []application.ReturnStockReq) error {
	return nil
}

type mockKhaClient struct{}

func (mockKhaClient) PostSaleCredit(_ context.Context, _, _, _ string, _ int64, _ bool) error {
	return nil
}
func (mockKhaClient) ReverseByTxn(_ context.Context, _, _, _ string) error { return nil }
func (mockKhaClient) PostReturnCredit(_ context.Context, _, _, _ string, _ int64, _ string) error {
	return nil
}

func TestSalesHTTP_IdempotencyHeaderAndOfflineConflict(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-secret"))
	svc := application.NewService(memory.NewRepo(), mockInvClient{}, mockKhaClient{}, db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	mux := http.NewServeMux()
	httpadapter.RegisterRoutes(mux, svc, tm, idempotency.NewMemoryStore())

	sc := tenant.SecurityContext{
		TenantID:    "ten_1",
		BranchID:    "br_1",
		ActorID:     "usr_cash",
		Permissions: map[string]struct{}{"*": {}},
	}

	// Missing Idempotency-Key -> 400
	reqNoKey := httptest.NewRequest(http.MethodPost, "/api/v1/sales", bytes.NewBufferString(`{}`))
	auth.InjectSecurityHeaders(reqNoKey.Header, sc)
	recNoKey := httptest.NewRecorder()
	mux.ServeHTTP(recNoKey, reqNoKey)
	if recNoKey.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without Idempotency-Key, got %d", recNoKey.Code)
	}

	// Offline origin with BLOCK policy quarantines into offline_conflicts
	reqOff := httptest.NewRequest(http.MethodPost, "/api/v1/sales", bytes.NewBufferString(`{"negative_stock_policy":"BLOCK","seller_state_code":"27","lines":[{"item_id":"itm_1","qty_milli":1000,"unit_price_paise":50000,"gst_rate_bps":0}],"payments":{"cash_paise":50000}}`))
	auth.InjectSecurityHeaders(reqOff.Header, sc)
	reqOff.Header.Set("Idempotency-Key", "off-1")
	reqOff.Header.Set("X-Offline-Origin", "true")
	recOff := httptest.NewRecorder()
	mux.ServeHTTP(recOff, reqOff)
	if recOff.Code != http.StatusCreated {
		t.Fatalf("expected 201 for offline sale quarantine, got %d body=%s", recOff.Code, recOff.Body.String())
	}

	reqConf := httptest.NewRequest(http.MethodGet, "/api/v1/sales/offline-conflicts", nil)
	auth.InjectSecurityHeaders(reqConf.Header, sc)
	recConf := httptest.NewRecorder()
	mux.ServeHTTP(recConf, reqConf)
	if recConf.Code != http.StatusOK || !bytes.Contains(recConf.Body.Bytes(), []byte("OFFLINE_REPLAY_REQUIRES_STOCK_CHECK")) {
		t.Fatalf("expected open conflict in list, got %d body=%s", recConf.Code, recConf.Body.String())
	}

	// Open shift then list shifts via GET /api/v1/sales/shifts
	reqOpen := httptest.NewRequest(http.MethodPost, "/api/v1/sales/shifts/open", bytes.NewBufferString(`{"opening_float_paise":250000}`))
	auth.InjectSecurityHeaders(reqOpen.Header, sc)
	recOpen := httptest.NewRecorder()
	mux.ServeHTTP(recOpen, reqOpen)
	if recOpen.Code != http.StatusCreated {
		t.Fatalf("expected 201 opening shift, got %d body=%s", recOpen.Code, recOpen.Body.String())
	}

	reqShifts := httptest.NewRequest(http.MethodGet, "/api/v1/sales/shifts", nil)
	auth.InjectSecurityHeaders(reqShifts.Header, sc)
	recShifts := httptest.NewRecorder()
	mux.ServeHTTP(recShifts, reqShifts)
	if recShifts.Code != http.StatusOK || !bytes.Contains(recShifts.Body.Bytes(), []byte(`"opening_float_paise":250000`)) {
		t.Fatalf("expected 200 and open shift from GET /api/v1/sales/shifts, got %d body=%s", recShifts.Code, recShifts.Body.String())
	}
}
