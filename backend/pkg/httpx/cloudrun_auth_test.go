package httpx

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func testJWTWithExp(exp time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claimsRaw, _ := json.Marshal(map[string]any{"exp": exp.Unix()})
	payload := base64.RawURLEncoding.EncodeToString(claimsRaw)
	return fmt.Sprintf("%s.%s.sig", header, payload)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func mustRoundTrip(t *testing.T, tr http.RoundTripper, req *http.Request) {
	t.Helper()
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("roundtrip failed: %v", err)
	}
	_ = resp.Body.Close()
}

func TestCloudRunTransportAttachesAndCachesIDToken(t *testing.T) {
	var metaCalls atomic.Int32
	tok := testJWTWithExp(time.Now().Add(30 * time.Minute))

	metaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Metadata-Flavor") != "Google" {
			t.Fatalf("expected Metadata-Flavor=Google, got %q", r.Header.Get("Metadata-Flavor"))
		}
		if got := r.URL.Query().Get("audience"); got != "https://khata-tenant-service-abc.a.run.app" {
			t.Fatalf("unexpected audience: %q", got)
		}
		metaCalls.Add(1)
		_, _ = w.Write([]byte(tok))
	}))
	defer metaSrv.Close()

	var seenAuths []string
	downstream := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		seenAuths = append(seenAuths, r.Header.Get(cloudRunServerlessAuthHeader))
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: make(http.Header)}, nil
	})

	tr := &CloudRunTransport{
		Base:                downstream,
		MetadataIdentityURL: metaSrv.URL,
		MetadataClient:      metaSrv.Client(),
	}

	req1, _ := http.NewRequest(http.MethodGet, "https://khata-tenant-service-abc.a.run.app/internal/v1/tenants", nil)
	req1.Header.Set("Authorization", "Bearer user-jwt")
	mustRoundTrip(t, tr, req1)

	req2, _ := http.NewRequest(http.MethodPost, "https://khata-tenant-service-abc.a.run.app/internal/v1/tenants/quota/check", nil)
	mustRoundTrip(t, tr, req2)

	if metaCalls.Load() != 1 {
		t.Fatalf("expected 1 cached metadata fetch, got %d", metaCalls.Load())
	}
	want := "Bearer " + tok
	if len(seenAuths) != 2 || seenAuths[0] != want || seenAuths[1] != want {
		t.Fatalf("unexpected X-Serverless-Authorization headers: %v", seenAuths)
	}
	if req1.Header.Get(cloudRunServerlessAuthHeader) != "" {
		t.Fatalf("expected caller request headers to remain unmutated")
	}
}

func TestCloudRunTransportSkipsNonCloudRunTargets(t *testing.T) {
	var called atomic.Bool
	tr := &CloudRunTransport{
		Base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			called.Store(true)
			if r.Header.Get(cloudRunServerlessAuthHeader) != "" {
				t.Fatalf("did not expect serverless auth header on localhost URL")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: make(http.Header)}, nil
		}),
		MetadataIdentityURL: "http://127.0.0.1:1/unreachable",
	}

	req, _ := http.NewRequest(http.MethodGet, "http://localhost:8081/internal/v1/tenants", nil)
	mustRoundTrip(t, tr, req)
	if !called.Load() {
		t.Fatalf("expected downstream transport to run")
	}
}
