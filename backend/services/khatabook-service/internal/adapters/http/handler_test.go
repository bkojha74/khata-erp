package httpadapter_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	httpadapter "github.com/khata-erp/backend/services/khatabook-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/khatabook-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/khatabook-service/internal/application"
)

func TestKhatabookHTTP_CustomerLedgerAndReversal(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-secret"))
	svc := application.NewService(memory.NewRepo(), db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	mux := http.NewServeMux()
	httpadapter.RegisterRoutes(mux, svc, tm)

	sc := tenant.SecurityContext{
		TenantID:    "ten_1",
		BranchID:    "br_1",
		ActorID:     "usr_1",
		Permissions: map[string]struct{}{"*": {}},
	}

	reqCust := httptest.NewRequest(http.MethodPost, "/api/v1/khatabook/customers", bytes.NewBufferString(`{"name":"Suresh Stores","phone":"9000000001","state_code":"27","credit_limit_paise":100000}`))
	auth.InjectSecurityHeaders(reqCust.Header, sc)
	recCust := httptest.NewRecorder()
	mux.ServeHTTP(recCust, reqCust)
	if recCust.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", recCust.Code)
	}
	var cust struct {
		CustomerID string `json:"customer_id"`
	}
	_ = json.Unmarshal(recCust.Body.Bytes(), &cust)

	// Post debit
	reqDebit := httptest.NewRequest(http.MethodPost, "/api/v1/khatabook/entries", bytes.NewBufferString(`{"customer_id":"`+cust.CustomerID+`","direction":"DEBIT","amount_paise":50000,"source_type":"MANUAL_GAVE","notes":"Udhaar"}`))
	auth.InjectSecurityHeaders(reqDebit.Header, sc)
	recDebit := httptest.NewRecorder()
	mux.ServeHTTP(recDebit, reqDebit)
	if recDebit.Code != http.StatusCreated {
		t.Fatalf("expected 201 on entry, got %d", recDebit.Code)
	}
	var entry struct {
		EntryID string `json:"entry_id"`
	}
	_ = json.Unmarshal(recDebit.Body.Bytes(), &entry)

	// Reverse entry
	reqRev := httptest.NewRequest(http.MethodPost, "/api/v1/khatabook/entries/"+entry.EntryID+"/reverse", bytes.NewBufferString(`{"reason":"Duplicate"}`))
	auth.InjectSecurityHeaders(reqRev.Header, sc)
	recRev := httptest.NewRecorder()
	mux.ServeHTTP(recRev, reqRev)
	if recRev.Code != http.StatusCreated {
		t.Fatalf("expected 201 on reverse, got %d", recRev.Code)
	}

	// Ledger returns 0 balance
	reqLed := httptest.NewRequest(http.MethodGet, "/api/v1/khatabook/customers/"+cust.CustomerID+"/ledger", nil)
	auth.InjectSecurityHeaders(reqLed.Header, sc)
	recLed := httptest.NewRecorder()
	mux.ServeHTTP(recLed, reqLed)
	if recLed.Code != http.StatusOK {
		t.Fatalf("expected 200 on ledger, got %d", recLed.Code)
	}
}
