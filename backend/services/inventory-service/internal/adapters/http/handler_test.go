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
	httpadapter "github.com/khata-erp/backend/services/inventory-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/inventory-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/inventory-service/internal/application"
)

func TestInventoryHTTP_CreateReserveAndConfirm(t *testing.T) {
	tm := auth.NewTokenManager([]byte("test-secret"))
	svc := application.NewService(memory.NewRepo(), db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	mux := http.NewServeMux()
	httpadapter.RegisterRoutes(mux, svc, tm)

	sc := tenant.SecurityContext{
		TenantID:    "ten_1",
		BranchID:    "br_1",
		ActorID:     "usr_mgr",
		Permissions: map[string]struct{}{"*": {}},
	}

	reqItem := httptest.NewRequest(http.MethodPost, "/api/v1/inventory/items", bytes.NewBufferString(`{"sku":"OIL-1L","name":"Mustard Oil 1L","hsn_code":"1514","gst_rate_bps":500,"opening_stock_milli":5000,"opening_cost_paise":12000,"selling_price_paise":16000}`))
	auth.InjectSecurityHeaders(reqItem.Header, sc)
	recItem := httptest.NewRecorder()
	mux.ServeHTTP(recItem, reqItem)
	if recItem.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", recItem.Code)
	}
	var item struct {
		ItemID string `json:"item_id"`
	}
	_ = json.Unmarshal(recItem.Body.Bytes(), &item)

	// Reserve more than stock under BLOCK -> 409
	reqFail := httptest.NewRequest(http.MethodPost, "/internal/v1/inventory/reservations", bytes.NewBufferString(`{"txn_id":"txn_fail","negative_stock_policy":"BLOCK","lines":[{"item_id":"`+item.ItemID+`","qty_milli":9000}]}`))
	auth.InjectSecurityHeaders(reqFail.Header, sc)
	recFail := httptest.NewRecorder()
	mux.ServeHTTP(recFail, reqFail)
	if recFail.Code != http.StatusConflict {
		t.Fatalf("expected 409 on insufficient stock, got %d", recFail.Code)
	}

	// Reserve valid qty and confirm
	reqRes := httptest.NewRequest(http.MethodPost, "/internal/v1/inventory/reservations", bytes.NewBufferString(`{"txn_id":"txn_ok","negative_stock_policy":"BLOCK","lines":[{"item_id":"`+item.ItemID+`","qty_milli":2000}]}`))
	auth.InjectSecurityHeaders(reqRes.Header, sc)
	recRes := httptest.NewRecorder()
	mux.ServeHTTP(recRes, reqRes)
	if recRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 on reserve, got %d", recRes.Code)
	}

	reqConf := httptest.NewRequest(http.MethodPost, "/internal/v1/inventory/reservations/txn_ok/confirm", nil)
	auth.InjectSecurityHeaders(reqConf.Header, sc)
	recConf := httptest.NewRecorder()
	mux.ServeHTTP(recConf, reqConf)
	if recConf.Code != http.StatusOK {
		t.Fatalf("expected 200 on confirm, got %d", recConf.Code)
	}

	// Inter-branch transfer lifecycle over HTTP
	reqTr := httptest.NewRequest(http.MethodPost, "/api/v1/inventory/transfers", bytes.NewBufferString(`{"to_branch_id":"br_2","notes":"Evening replenishment","lines":[{"item_id":"`+item.ItemID+`","qty_milli":1000}]}`))
	auth.InjectSecurityHeaders(reqTr.Header, sc)
	recTr := httptest.NewRecorder()
	mux.ServeHTTP(recTr, reqTr)
	if recTr.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create transfer, got %d body=%s", recTr.Code, recTr.Body.String())
	}
	var createdTr struct {
		TransferID string `json:"transfer_id"`
		Status     string `json:"status"`
	}
	_ = json.Unmarshal(recTr.Body.Bytes(), &createdTr)
	if createdTr.TransferID == "" || createdTr.Status != "IN_TRANSIT" {
		t.Fatalf("unexpected created transfer: %s", recTr.Body.String())
	}

	scDest := tenant.SecurityContext{
		TenantID:    "ten_1",
		BranchID:    "br_2",
		ActorID:     "usr_dest",
		Permissions: map[string]struct{}{"inventory:stock:in": {}, "inventory:item:read": {}},
	}
	reqRecv := httptest.NewRequest(http.MethodPost, "/api/v1/inventory/transfers/"+createdTr.TransferID+"/receive", nil)
	auth.InjectSecurityHeaders(reqRecv.Header, scDest)
	recRecv := httptest.NewRecorder()
	mux.ServeHTTP(recRecv, reqRecv)
	if recRecv.Code != http.StatusOK || !bytes.Contains(recRecv.Body.Bytes(), []byte(`"RECEIVED"`)) {
		t.Fatalf("expected 200 RECEIVED on transfer receive, got %d body=%s", recRecv.Code, recRecv.Body.String())
	}

	reqListTr := httptest.NewRequest(http.MethodGet, "/api/v1/inventory/transfers", nil)
	auth.InjectSecurityHeaders(reqListTr.Header, scDest)
	recListTr := httptest.NewRecorder()
	mux.ServeHTTP(recListTr, reqListTr)
	if recListTr.Code != http.StatusOK || !bytes.Contains(recListTr.Body.Bytes(), []byte(createdTr.TransferID)) {
		t.Fatalf("expected transfer in destination list, got %d body=%s", recListTr.Code, recListTr.Body.String())
	}
}
