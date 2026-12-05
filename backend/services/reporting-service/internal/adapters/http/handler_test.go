package httpadapter_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	httpadapter "github.com/khata-erp/backend/services/reporting-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/reporting-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/reporting-service/internal/application"
)

func TestReportingHTTP_EODCloseAndCSVExport(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-secret"))
	svc := application.NewService(memory.NewRepo(), outbox.NewMemoryStore(), audit.NewMemoryPublisher())
	mux := http.NewServeMux()
	httpadapter.RegisterRoutes(mux, svc, tm)

	sc := tenant.SecurityContext{
		TenantID:    "ten_1",
		BranchID:    "br_1",
		ActorID:     "usr_acct",
		Permissions: map[string]struct{}{"*": {}},
	}

	reqClose := httptest.NewRequest(http.MethodPost, "/api/v1/reports/eod/close", bytes.NewBufferString(`{"business_date":"2026-12-02","sales_summary":{"invoice_count":1,"gross_sales_paise":105000,"net_sales_paise":105000,"tax_collected_paise":5000,"cash_paise":105000},"cogs_paise":70000,"inventory_snapshot":[{"sku":"RICE-5KG","name":"Basmati Rice","opening_milli":10000,"closing_milli":8000,"closing_value_paise":280000}]}`))
	auth.InjectSecurityHeaders(reqClose.Header, sc)
	recClose := httptest.NewRecorder()
	mux.ServeHTTP(recClose, reqClose)
	if recClose.Code != http.StatusCreated {
		t.Fatalf("expected 201 on EOD close, got %d body=%s", recClose.Code, recClose.Body.String())
	}

	reqCSV := httptest.NewRequest(http.MethodGet, "/api/v1/reports/e2e-missing", nil)
	_ = reqCSV
	reqExport := httptest.NewRequest(http.MethodGet, "/api/v1/reports/eod/export.csv?business_date=2026-12-02", nil)
	auth.InjectSecurityHeaders(reqExport.Header, sc)
	recExport := httptest.NewRecorder()
	mux.ServeHTTP(recExport, reqExport)
	if recExport.Code != http.StatusOK || !bytes.Contains(recExport.Body.Bytes(), []byte("RICE-5KG")) {
		t.Fatalf("expected CSV export with RICE-5KG, got %d body=%s", recExport.Code, recExport.Body.String())
	}

	// PDF & XLSX exports
	reqPDF := httptest.NewRequest(http.MethodGet, "/api/v1/reports/eod/export.pdf?business_date=2026-12-02", nil)
	auth.InjectSecurityHeaders(reqPDF.Header, sc)
	recPDF := httptest.NewRecorder()
	mux.ServeHTTP(recPDF, reqPDF)
	if recPDF.Code != http.StatusOK || !bytes.HasPrefix(recPDF.Body.Bytes(), []byte("%PDF-1.4")) {
		t.Fatalf("expected PDF export, got %d len=%d", recPDF.Code, recPDF.Body.Len())
	}

	reqXLSX := httptest.NewRequest(http.MethodGet, "/api/v1/reports/eod/export.xlsx?business_date=2026-12-02", nil)
	auth.InjectSecurityHeaders(reqXLSX.Header, sc)
	recXLSX := httptest.NewRecorder()
	mux.ServeHTTP(recXLSX, reqXLSX)
	if recXLSX.Code != http.StatusOK || !bytes.HasPrefix(recXLSX.Body.Bytes(), []byte("PK")) {
		t.Fatalf("expected ZIP-backed XLSX export, got %d len=%d", recXLSX.Code, recXLSX.Body.Len())
	}

	// Pub/Sub SaleCompleted projection -> GSTR & Profit Breakdown
	saleEvent := map[string]any{
		"tenant_id": "ten_1", "event_type": "SaleCompleted", "aggregate_id": "inv_1",
		"payload": map[string]any{
			"invoice_id": "inv_1", "tenant_id": "ten_1", "branch_id": "br_1",
			"business_date": "2026-12-02", "customer_gstin": "27AABCS1429B1ZS",
			"cashier_id": "usr_cash1", "status": "FINALIZED",
			"taxable_total_paise": 100000, "tax_total_paise": 5000, "grand_total_paise": 105000, "cogs_total_paise": 70000,
			"payments": map[string]any{"cash_paise": 105000},
			"lines":    []map[string]any{{"item_id": "itm_1", "sku": "RICE-5KG", "name": "Basmati Rice", "tax_category": "GRAINS", "taxable_paise": 100000, "gst_rate_bps": 500, "cgst_paise": 2500, "sgst_paise": 2500, "line_cogs_paise": 70000}},
		},
	}
	evtRaw, _ := json.Marshal(saleEvent)
	envelope, _ := json.Marshal(map[string]any{"message": map[string]any{"data": base64.StdEncoding.EncodeToString(evtRaw)}})
	reqPS := httptest.NewRequest(http.MethodPost, "/internal/v1/events/pubsub", bytes.NewReader(envelope))
	recPS := httptest.NewRecorder()
	mux.ServeHTTP(recPS, reqPS)
	if recPS.Code != http.StatusNoContent {
		t.Fatalf("expected 204 from pubsub push, got %d body=%s", recPS.Code, recPS.Body.String())
	}

	reqGSTR := httptest.NewRequest(http.MethodGet, "/api/v1/reports/gstr?business_date=2026-12-02", nil)
	auth.InjectSecurityHeaders(reqGSTR.Header, sc)
	recGSTR := httptest.NewRecorder()
	mux.ServeHTTP(recGSTR, reqGSTR)
	if recGSTR.Code != http.StatusOK || !bytes.Contains(recGSTR.Body.Bytes(), []byte(`"b2b_count":1`)) {
		t.Fatalf("expected GSTR B2B summary, got %d body=%s", recGSTR.Code, recGSTR.Body.String())
	}

	reqProfit := httptest.NewRequest(http.MethodGet, "/api/v1/reports/profit?business_date=2026-12-02", nil)
	auth.InjectSecurityHeaders(reqProfit.Header, sc)
	recProfit := httptest.NewRecorder()
	mux.ServeHTTP(recProfit, reqProfit)
	if recProfit.Code != http.StatusOK || !bytes.Contains(recProfit.Body.Bytes(), []byte(`"by_item"`)) {
		t.Fatalf("expected multi-dimensional profit report, got %d body=%s", recProfit.Code, recProfit.Body.String())
	}
}
