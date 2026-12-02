package httpadapter_test

import (
	"bytes"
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
}
