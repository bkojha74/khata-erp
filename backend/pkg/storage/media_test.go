package storage_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/khata-erp/backend/pkg/storage"
)

var tinyPNG = []byte{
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

func TestValidateImageUpload_RejectsSVGAndEmpty(t *testing.T) {
	if _, _, err := storage.ValidateImageUpload(nil); err == nil {
		t.Fatalf("expected error on empty payload")
	}
	if _, _, err := storage.ValidateImageUpload([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)); err == nil {
		t.Fatalf("expected SVG/HTML payload to be rejected")
	}
	ct, ext, err := storage.ValidateImageUpload(tinyPNG)
	if err != nil || ct != "image/png" || ext != ".png" {
		t.Fatalf("expected valid PNG detection, got ct=%q ext=%q err=%v", ct, ext, err)
	}
}

func TestMultiMediaStore_LocalFallbackAndGCSCDN(t *testing.T) {
	tmpDir := t.TempDir()
	localStore := &storage.MultiMediaStore{LocalDir: tmpDir}
	res, err := localStore.Upload(context.Background(), "tenants/t1/items/img1.png", "image/png", tinyPNG, "http://localhost:8080/api/v1/media")
	if err != nil {
		t.Fatalf("local upload failed: %v", err)
	}
	if res.Provider != "local" || res.URL != "http://localhost:8080/api/v1/media/tenants/t1/items/img1.png" {
		t.Fatalf("unexpected local result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "tenants", "t1", "items", "img1.png")); err != nil {
		t.Fatalf("expected local file written: %v", err)
	}
	gotData, gotCT, err := localStore.OpenLocal("tenants/t1/items/img1.png")
	if err != nil || gotCT != "image/png" || len(gotData) != len(tinyPNG) {
		t.Fatalf("open local mismatch: ct=%q len=%d err=%v", gotCT, len(gotData), err)
	}

	var gotPath string
	gcsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))
	defer gcsSrv.Close()

	cdnStore := &storage.MultiMediaStore{
		GCSBucket:  "khata-media",
		GCSClient:  &storage.GCSHTTPClient{EndpointBase: gcsSrv.URL},
		CDNBaseURL: "https://cdn.khataerp.example/media",
	}
	cdnRes, err := cdnStore.Upload(context.Background(), "tenants/t1/shop/store.png", "image/png", tinyPNG, "")
	if err != nil {
		t.Fatalf("gcs cdn upload failed: %v", err)
	}
	if cdnRes.Provider != "gcs-cdn" || cdnRes.URL != "https://cdn.khataerp.example/media/tenants/t1/shop/store.png" {
		t.Fatalf("unexpected cdn result: %+v", cdnRes)
	}
	if !strings.Contains(gotPath, "name=media%2Ftenants%2Ft1%2Fshop%2Fstore.png") {
		t.Fatalf("expected GCS object under media/ prefix, got query %q", gotPath)
	}
}
