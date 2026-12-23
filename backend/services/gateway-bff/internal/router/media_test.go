package router_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/storage"
	"github.com/khata-erp/backend/services/gateway-bff/internal/router"
)

var pngSample = []byte{
	0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
	0x89, 0x00, 0x00, 0x00, 0x0A, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9C, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0D, 0x0A, 0x2D, 0xB4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4E, 0x44, 0xAE,
	0x42, 0x60, 0x82,
}

func TestGatewayMediaUploadAndServe(t *testing.T) {
	tm := auth.NewTokenManager([]byte("gateway-test-jwt-secret-32chars!"))
	store := &storage.MultiMediaStore{LocalDir: t.TempDir()}
	dummy := "http://127.0.0.1:65500"
	h, err := router.NewGatewayHandler(router.Config{
		TenantURL:      dummy,
		IAMURL:         dummy,
		InventoryURL:   dummy,
		SalesURL:       dummy,
		KhatabookURL:   dummy,
		ReportingURL:   dummy,
		AuditURL:       dummy,
		InternalSecret: []byte("internal-test-secret-32bytes!!!!"),
		MediaStore:     store,
	}, tm, auth.NewMemoryRevocationChecker(), idempotency.NewMemoryStore())
	if err != nil {
		t.Fatalf("NewGatewayHandler failed: %v", err)
	}

	// 1. Public onboarding multipart upload
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "shop.png")
	_, _ = part.Write(pngSample)
	_ = mw.WriteField("scope", "shop")
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/auth/onboard-media", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on onboard media upload, got %d %s", rec.Code, rec.Body.String())
	}
	var upRes storage.MediaUploadResult
	_ = json.Unmarshal(rec.Body.Bytes(), &upRes)
	if !strings.Contains(upRes.URL, "/api/v1/media/shop/") {
		t.Fatalf("unexpected onboard media URL: %+v", upRes)
	}

	// 2. Serve back the uploaded media with public cache headers
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/media/"+upRes.ObjectKey, nil)
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK || !bytes.Equal(getRec.Body.Bytes(), pngSample) {
		t.Fatalf("expected served image bytes, got code=%d len=%d", getRec.Code, getRec.Body.Len())
	}
	if !strings.Contains(getRec.Header().Get("Cache-Control"), "public") {
		t.Fatalf("expected public Cache-Control on served media, got %q", getRec.Header().Get("Cache-Control"))
	}

	// 3. Authenticated upload using JSON data URL + reject unauthenticated upload
	b64Body, _ := json.Marshal(map[string]any{
		"data_url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngSample),
		"scope":    "items",
	})
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/v1/media/upload", bytes.NewReader(b64Body))
	unauthReq.Header.Set("Content-Type", "application/json")
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without JWT on /api/v1/media/upload, got %d", unauthRec.Code)
	}

	tok, _ := tm.Sign(auth.Claims{
		Subject: "u1", TenantID: "ten_1", TenantCode: "shop-1", BranchID: "b1", RoleName: "TENANT_ADMIN",
		Permissions: []string{"*"}, IssuedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(time.Hour).Unix(),
	})
	authReq := httptest.NewRequest(http.MethodPost, "http://localhost:8080/api/v1/media/upload", bytes.NewReader(b64Body))
	authReq.Header.Set("Content-Type", "application/json")
	authReq.Header.Set("Authorization", "Bearer "+tok)
	authRec := httptest.NewRecorder()
	h.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on authenticated upload, got %d %s", authRec.Code, authRec.Body.String())
	}
	var itemRes storage.MediaUploadResult
	_ = json.Unmarshal(authRec.Body.Bytes(), &itemRes)
	if !strings.HasPrefix(itemRes.ObjectKey, "tenants/ten_1/items/") {
		t.Fatalf("expected tenant-scoped object key, got %q", itemRes.ObjectKey)
	}
}
