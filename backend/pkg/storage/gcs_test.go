package storage_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/khata-erp/backend/pkg/storage"
)

func TestGCSHTTPClient_UploadObject(t *testing.T) {
	var gotPath, gotQuery, gotBody, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotAuth = r.Header.Get("Authorization")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"name":"audit/ten_1/batch.ndjson"}`))
	}))
	defer srv.Close()

	c := &storage.GCSHTTPClient{
		EndpointBase:  srv.URL,
		MetadataToken: "tok-123",
	}
	uri, err := c.UploadObject(context.Background(), "khata-worm-bucket", "audit/ten_1/batch.ndjson", "application/x-ndjson", []byte(`{"id":"1"}`))
	if err != nil {
		t.Fatalf("upload failed: %v", err)
	}
	if uri != "gs://khata-worm-bucket/audit/ten_1/batch.ndjson" {
		t.Fatalf("unexpected gs uri: %s", uri)
	}
	if gotPath != "/upload/storage/v1/b/khata-worm-bucket/o" || gotBody != `{"id":"1"}` || gotAuth != "Bearer tok-123" || gotQuery == "" {
		t.Fatalf("unexpected HTTP request: path=%s query=%s auth=%s body=%s", gotPath, gotQuery, gotAuth, gotBody)
	}
}
