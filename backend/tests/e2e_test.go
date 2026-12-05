package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to reserve ephemeral port: %v", err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

func startServiceProcess(t *testing.T, backendDir, binDir, name string, port int, extraEnv []string) string {
	t.Helper()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	binPath := filepath.Join(binDir, name+ext)
	buildCmd := exec.Command("go", "build", "-o", binPath, "./services/"+name+"/cmd/server")
	buildCmd.Dir = backendDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s failed: %v\n%s", name, err, string(out))
	}

	cmd := exec.Command(binPath)
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("PORT=%d", port),
		"ENV=production",
		"JWT_SECRET=integration-test-jwt-secret-32chars!",
		"INTERNAL_AUTH_SECRET=integration-test-hmac-secret-32ch!",
	)
	cmd.Env = append(cmd.Env, extraEnv...)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s failed: %v", name, err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	})

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(baseURL + "/healthz")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return baseURL
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("service %s did not become healthy at %s", name, baseURL)
	return ""
}

func doReq(t *testing.T, method, url string, headers map[string]string, body any) (int, http.Header, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	rawResp, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, rawResp
}

func TestFullStack_MultiServiceIntegration(t *testing.T) {
	backendDir, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	binDir := t.TempDir()

	invGRPCPort := freePort(t)
	khaGRPCPort := freePort(t)

	audURL := startServiceProcess(t, backendDir, binDir, "audit-service", freePort(t), nil)
	tenURL := startServiceProcess(t, backendDir, binDir, "tenant-service", freePort(t), []string{
		"AUDIT_SERVICE_URL=" + audURL,
	})
	iamURL := startServiceProcess(t, backendDir, binDir, "iam-service", freePort(t), []string{
		"AUDIT_SERVICE_URL=" + audURL,
	})
	invURL := startServiceProcess(t, backendDir, binDir, "inventory-service", freePort(t), []string{
		fmt.Sprintf("GRPC_PORT=%d", invGRPCPort),
		"AUDIT_SERVICE_URL=" + audURL,
	})
	khaURL := startServiceProcess(t, backendDir, binDir, "khatabook-service", freePort(t), []string{
		fmt.Sprintf("GRPC_PORT=%d", khaGRPCPort),
		"AUDIT_SERVICE_URL=" + audURL,
	})
	salURL := startServiceProcess(t, backendDir, binDir, "sales-service", freePort(t), []string{
		"INVENTORY_SERVICE_URL=" + invURL,
		"KHATABOOK_SERVICE_URL=" + khaURL,
		fmt.Sprintf("INVENTORY_GRPC_ADDR=127.0.0.1:%d", invGRPCPort),
		fmt.Sprintf("KHATABOOK_GRPC_ADDR=127.0.0.1:%d", khaGRPCPort),
		"AUDIT_SERVICE_URL=" + audURL,
	})
	rptURL := startServiceProcess(t, backendDir, binDir, "reporting-service", freePort(t), []string{
		"AUDIT_SERVICE_URL=" + audURL,
	})
	gwURL := startServiceProcess(t, backendDir, binDir, "gateway-bff", freePort(t), []string{
		"TENANT_SERVICE_URL=" + tenURL,
		"IAM_SERVICE_URL=" + iamURL,
		"INVENTORY_SERVICE_URL=" + invURL,
		"SALES_SERVICE_URL=" + salURL,
		"KHATABOOK_SERVICE_URL=" + khaURL,
		"REPORTING_SERVICE_URL=" + rptURL,
		"AUDIT_SERVICE_URL=" + audURL,
	})

	tm := auth.NewTokenManager([]byte("integration-test-jwt-secret-32chars!"))

	// 0. Forged unsigned X-Khata-* headers directly on internal service must fail with 401
	code, _, _ := doReq(t, http.MethodGet, invURL+"/api/v1/inventory/items", map[string]string{
		auth.HeaderTenantID:    "ten_forged",
		auth.HeaderPermissions: "*",
	}, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for forged unsigned internal headers, got %d", code)
	}

	// 1. Register user via Gateway & onboard two identically named tenants ("Sharma Traders")
	code, _, body := doReq(t, http.MethodPost, gwURL+"/api/v1/auth/register", nil, map[string]any{
		"email": "owner@sharma.in", "phone": "9876543210", "password": "StrongPassword#1",
	})
	if code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", code, body)
	}
	var reg struct {
		UserID string `json:"user_id"`
	}
	_ = json.Unmarshal(body, &reg)

	smTok, _ := tm.Sign(auth.Claims{
		Subject: "sm_1", TenantID: "platform", PlatformRole: "SOFTWARE_MANAGER", RoleName: "SOFTWARE_MANAGER",
		Permissions: []string{"*"}, IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix(),
	})

	onboard := func() (string, string) {
		c, _, b := doReq(t, http.MethodPost, gwURL+"/api/v1/platform/tenants", map[string]string{
			"Authorization": "Bearer " + smTok,
		}, map[string]any{"company_name": "Sharma Traders", "state_code": "27"})
		if c != http.StatusCreated {
			t.Fatalf("onboard failed: %d %s", c, b)
		}
		var out struct {
			TenantID   string `json:"tenant_id"`
			TenantCode string `json:"tenant_code"`
		}
		_ = json.Unmarshal(b, &out)
		return out.TenantID, out.TenantCode
	}
	tenAID, tenACode := onboard()
	tenBID, tenBCode := onboard()

	// Link user to both workspaces via Gateway using signed TENANT_ADMIN bootstrap JWT
	for _, pair := range [][2]string{{tenAID, tenACode}, {tenBID, tenBCode}} {
		adminTok, _ := tm.Sign(auth.Claims{
			Subject: "bootstrap", TenantID: pair[0], TenantCode: pair[1], BranchID: "default", RoleName: "TENANT_ADMIN",
			Permissions: []string{"*"}, IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix(),
		})
		c, _, b := doReq(t, http.MethodPost, gwURL+"/api/v1/iam/members", map[string]string{
			"Authorization": "Bearer " + adminTok,
		}, map[string]any{"user_id": reg.UserID, "company_name": "Sharma Traders", "role_name": "TENANT_ADMIN", "branch_ids": []string{"*"}})
		if c != http.StatusCreated {
			t.Fatalf("add member failed: %d %s", c, b)
		}
	}

	login := func(tcode string) string {
		c, hdr, b := doReq(t, http.MethodPost, gwURL+"/api/v1/auth/login", nil, map[string]any{
			"identifier": "owner@sharma.in", "password": "StrongPassword#1", "tenant_code": tcode, "device_id": "e2e-go",
		})
		if c != http.StatusOK || hdr.Get("X-RateLimit-Limit") == "" {
			t.Fatalf("login failed: %d %s", c, b)
		}
		var out struct {
			AccessToken string `json:"access_token"`
		}
		_ = json.Unmarshal(b, &out)
		return out.AccessToken
	}
	tokA := login(tenACode)
	tokB := login(tenBCode)
	authA := map[string]string{"Authorization": "Bearer " + tokA}

	// 2. Create Item & Customer in Tenant A
	code, _, body = doReq(t, http.MethodPost, gwURL+"/api/v1/inventory/items", authA, map[string]any{
		"sku": "RICE-5KG", "name": "Basmati Rice 5kg", "hsn_code": "1006", "gst_rate_bps": 500,
		"opening_stock_milli": 10000, "opening_cost_paise": 38000, "selling_price_paise": 50000,
	})
	if code != http.StatusCreated {
		t.Fatalf("create item failed: %d %s", code, body)
	}
	var item struct {
		ItemID string `json:"item_id"`
	}
	_ = json.Unmarshal(body, &item)

	code, _, body = doReq(t, http.MethodPost, gwURL+"/api/v1/khatabook/customers", authA, map[string]any{
		"name": "Ramesh Kirana", "phone": "9876500001", "state_code": "27", "credit_limit_paise": 100000,
	})
	if code != http.StatusCreated {
		t.Fatalf("create customer failed: %d %s", code, body)
	}
	var cust struct {
		CustomerID string `json:"customer_id"`
	}
	_ = json.Unmarshal(body, &cust)

	// 3. Real Saga Compensation Test: credit exceeds limit -> sales-service rolls back inventory reservation
	hdrFail := map[string]string{"Authorization": "Bearer " + tokA, "Idempotency-Key": "e2e-fail-1"}
	code, _, _ = doReq(t, http.MethodPost, gwURL+"/api/v1/sales", hdrFail, map[string]any{
		"customer_id": cust.CustomerID, "seller_state_code": "27", "enforce_credit_limit": true,
		"lines":    []map[string]any{{"item_id": item.ItemID, "qty_milli": 3000, "unit_price_paise": 50000, "gst_rate_bps": 500}},
		"payments": map[string]any{"credit_to_khata_paise": 157500},
	})
	if code != http.StatusConflict {
		t.Fatalf("expected 409 when credit limit exceeded, got %d", code)
	}
	// Stock must remain untouched at 10000 milli after compensating release
	_, _, itemsBody := doReq(t, http.MethodGet, gwURL+"/api/v1/inventory/items", authA, nil)
	if !strings.Contains(string(itemsBody), `"current_stock_milli":10000`) {
		t.Fatalf("expected stock compensated back to 10000, got %s", itemsBody)
	}

	// 4. Real Split-Payment Sale Saga + Idempotent Replay
	saleHdr := map[string]string{"Authorization": "Bearer " + tokA, "Idempotency-Key": "e2e-sale-1"}
	saleReq := map[string]any{
		"customer_id": cust.CustomerID, "seller_state_code": "27", "enforce_credit_limit": true,
		"lines":    []map[string]any{{"item_id": item.ItemID, "qty_milli": 2000, "unit_price_paise": 50000, "gst_rate_bps": 500}},
		"payments": map[string]any{"cash_paise": 50000, "credit_to_khata_paise": 55000},
	}
	code, _, saleBody := doReq(t, http.MethodPost, gwURL+"/api/v1/sales", saleHdr, saleReq)
	if code != http.StatusCreated {
		t.Fatalf("sale failed: %d %s", code, saleBody)
	}
	var inv struct {
		InvoiceID string `json:"invoice_id"`
	}
	_ = json.Unmarshal(saleBody, &inv)

	code, repHdr, _ := doReq(t, http.MethodPost, gwURL+"/api/v1/sales", saleHdr, saleReq)
	if code != http.StatusCreated || repHdr.Get("X-Idempotent-Replay") != "true" {
		t.Fatalf("expected idempotent replay, got code=%d replay=%q", code, repHdr.Get("X-Idempotent-Replay"))
	}

	// 5. Partial Return (1 bag = ₹525) restores stock to 9000 and reduces Khata from 55000 to 2500
	retHdr := map[string]string{"Authorization": "Bearer " + tokA, "Idempotency-Key": "e2e-return-1"}
	code, _, retBody := doReq(t, http.MethodPost, gwURL+"/api/v1/sales/returns", retHdr, map[string]any{
		"original_invoice_id": inv.InvoiceID, "return_type": "PARTIAL_RETURN", "reason_code": "RETURN",
		"lines": []map[string]any{{"item_id": item.ItemID, "qty_milli": 1000}},
	})
	if code != http.StatusCreated {
		t.Fatalf("partial return failed: %d %s", code, retBody)
	}
	_, _, itemsAfterRet := doReq(t, http.MethodGet, gwURL+"/api/v1/inventory/items", authA, nil)
	if !strings.Contains(string(itemsAfterRet), `"current_stock_milli":9000`) {
		t.Fatalf("expected stock 9000 after partial return, got %s", itemsAfterRet)
	}
	_, _, ledgerBody := doReq(t, http.MethodGet, gwURL+"/api/v1/khatabook/customers/"+cust.CustomerID+"/ledger", authA, nil)
	if !strings.Contains(string(ledgerBody), `"current_balance_paise":2500`) {
		t.Fatalf("expected Khata balance 2500 after KHATA_FIRST return, got %s", ledgerBody)
	}

	// 6. Zero Cross-Tenant Leakage: Tenant B ("Sharma Traders") sees 0 items & 0 customers
	authB := map[string]string{"Authorization": "Bearer " + tokB}
	_, _, itemsB := doReq(t, http.MethodGet, gwURL+"/api/v1/inventory/items", authB, nil)
	if strings.Contains(string(itemsB), item.ItemID) {
		t.Fatalf("cross-tenant item leakage to Tenant B: %s", itemsB)
	}
	_, _, custsB := doReq(t, http.MethodGet, gwURL+"/api/v1/khatabook/customers", authB, nil)
	if strings.Contains(string(custsB), cust.CustomerID) {
		t.Fatalf("cross-tenant customer leakage to Tenant B: %s", custsB)
	}

	// 7. EOD Close & CSV Export
	code, _, eodBody := doReq(t, http.MethodPost, gwURL+"/api/v1/reports/eod/close", authA, map[string]any{
		"business_date": "2026-12-02",
		"sales_summary": map[string]any{"invoice_count": 1, "gross_sales_paise": 105000, "returns_paise": 52500, "net_sales_paise": 52500, "tax_collected_paise": 2500, "cash_paise": 50000, "credit_to_khata_paise": 2500},
		"cogs_paise":    38000,
		"inventory_snapshot": []map[string]any{
			{"item_id": item.ItemID, "sku": "RICE-5KG", "name": "Basmati Rice 5kg", "opening_milli": 10000, "sold_out_milli": 1000, "closing_milli": 9000, "closing_value_paise": 342000},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("eod close failed: %d %s", code, eodBody)
	}
	code, _, csvBody := doReq(t, http.MethodGet, gwURL+"/api/v1/reports/eod/export.csv?business_date=2026-12-02", authA, nil)
	if code != http.StatusOK || !strings.Contains(string(csvBody), "RICE-5KG") {
		t.Fatalf("eod csv failed: %d %s", code, csvBody)
	}

	// 8. Live cross-service HTTP Audit hash-chain verification
	code, _, auditVerifyBody := doReq(t, http.MethodGet, gwURL+"/api/v1/audit/verify", authA, nil)
	if code != http.StatusOK || !strings.Contains(string(auditVerifyBody), `"valid":true`) {
		t.Fatalf("audit chain verify failed: %d %s", code, auditVerifyBody)
	}

	// 9. Phase 1 V1 completion routes: branches, PDF/XLSX exports, GSTR, profit, statement.pdf, notifications
	code, _, branchesBody := doReq(t, http.MethodGet, gwURL+"/api/v1/tenant/branches", authA, nil)
	if code != http.StatusOK || !strings.Contains(string(branchesBody), `"branches"`) {
		t.Fatalf("tenant branches failed: %d %s", code, branchesBody)
	}
	code, _, pdfBody := doReq(t, http.MethodGet, gwURL+"/api/v1/reports/eod/export.pdf?business_date=2026-12-02", authA, nil)
	if code != http.StatusOK || !bytes.HasPrefix(pdfBody, []byte("%PDF-1.4")) {
		t.Fatalf("eod pdf failed: %d", code)
	}
	code, _, xlsxBody := doReq(t, http.MethodGet, gwURL+"/api/v1/reports/eod/export.xlsx?business_date=2026-12-02", authA, nil)
	if code != http.StatusOK || !bytes.HasPrefix(xlsxBody, []byte("PK")) {
		t.Fatalf("eod xlsx failed: %d", code)
	}
	code, _, stmtPDF := doReq(t, http.MethodGet, gwURL+"/api/v1/khatabook/customers/"+cust.CustomerID+"/statement.pdf", authA, nil)
	if code != http.StatusOK || !bytes.HasPrefix(stmtPDF, []byte("%PDF-1.4")) {
		t.Fatalf("khatabook statement pdf failed: %d", code)
	}
	code, _, gstrBody := doReq(t, http.MethodGet, gwURL+"/api/v1/reports/gstr?business_date=2026-12-02", authA, nil)
	if code != http.StatusOK || !strings.Contains(string(gstrBody), `"rate_breakdown"`) {
		t.Fatalf("gstr report failed: %d %s", code, gstrBody)
	}
	code, _, profitBody := doReq(t, http.MethodGet, gwURL+"/api/v1/reports/profit?business_date=2026-12-02", authA, nil)
	if code != http.StatusOK || !strings.Contains(string(profitBody), `"by_payment_mode"`) {
		t.Fatalf("profit breakdown failed: %d %s", code, profitBody)
	}
	code, _, remBody := doReq(t, http.MethodPost, gwURL+"/api/v1/notifications/reminders", authA, map[string]any{
		"channel": "WHATSAPP", "recipient": "9876543210", "customer_id": cust.CustomerID, "message": "Balance due Rs 25",
	})
	if code != http.StatusAccepted {
		t.Fatalf("reminder failed: %d %s", code, remBody)
	}
	code, _, notifList := doReq(t, http.MethodGet, gwURL+"/api/v1/notifications", authA, nil)
	if code != http.StatusOK || !strings.Contains(string(notifList), cust.CustomerID) {
		t.Fatalf("notifications list failed: %d %s", code, notifList)
	}
}
