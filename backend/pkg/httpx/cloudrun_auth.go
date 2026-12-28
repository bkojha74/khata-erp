package httpx

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/telemetry"
)

const (
	cloudRunServerlessAuthHeader = "X-Serverless-Authorization"
	defaultMetadataIdentityURL   = "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/identity"
)

type cachedIDToken struct {
	token  string
	expiry time.Time
}

// CloudRunTransport attaches GCP metadata OIDC ID tokens to outbound requests targeting
// Cloud Run (*.run.app) HTTPS endpoints so internal services enforce Cloud Run IAM.
type CloudRunTransport struct {
	Base                http.RoundTripper
	MetadataIdentityURL string
	MetadataClient      *http.Client

	mu    sync.RWMutex
	cache map[string]cachedIDToken
}

// NewCloudRunTransport wraps base with automatic Cloud Run OIDC ID-token injection.
func NewCloudRunTransport(base http.RoundTripper) *CloudRunTransport {
	return &CloudRunTransport{
		Base:                base,
		MetadataIdentityURL: defaultMetadataIdentityURL,
		MetadataClient:      &http.Client{Timeout: 2 * time.Second},
		cache:               make(map[string]cachedIDToken),
	}
}

// NewCloudRunClient returns an *http.Client configured with Cloud Run IAM token injection.
func NewCloudRunClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: NewCloudRunTransport(nil),
	}
}

func (t *CloudRunTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}

	outReq := req
	if outReq != nil {
		clone := outReq.Clone(outReq.Context())
		telemetry.InjectTraceHeader(outReq.Context(), clone.Header)
		if shouldAttachCloudRunIDToken(clone) {
			audience := clone.URL.Scheme + "://" + clone.URL.Host
			if tok := t.getIDToken(clone.Context(), audience); tok != "" {
				clone.Header.Set(cloudRunServerlessAuthHeader, "Bearer "+tok)
			}
		}
		outReq = clone
	}

	return base.RoundTrip(outReq)
}

func shouldAttachCloudRunIDToken(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	if !strings.EqualFold(req.URL.Scheme, "https") {
		return false
	}
	if req.Header.Get(cloudRunServerlessAuthHeader) != "" {
		return false
	}
	host := strings.ToLower(req.URL.Hostname())
	return strings.HasSuffix(host, ".run.app")
}

func (t *CloudRunTransport) getIDToken(ctx context.Context, audience string) string {
	now := time.Now()
	t.mu.RLock()
	entry, ok := t.cache[audience]
	t.mu.RUnlock()
	if ok && entry.token != "" && now.Add(60*time.Second).Before(entry.expiry) {
		return entry.token
	}

	tok, exp := t.fetchIDToken(ctx, audience)
	if tok == "" {
		return ""
	}

	t.mu.Lock()
	if t.cache == nil {
		t.cache = make(map[string]cachedIDToken)
	}
	t.cache[audience] = cachedIDToken{token: tok, expiry: exp}
	t.mu.Unlock()
	return tok
}

func (t *CloudRunTransport) fetchIDToken(ctx context.Context, audience string) (string, time.Time) {
	metaURL := t.MetadataIdentityURL
	if metaURL == "" {
		metaURL = defaultMetadataIdentityURL
	}
	u, err := url.Parse(metaURL)
	if err != nil {
		return "", time.Time{}
	}
	q := u.Query()
	q.Set("audience", audience)
	q.Set("format", "full")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", time.Time{}
	}
	req.Header.Set("Metadata-Flavor", "Google")

	client := t.MetadataClient
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", time.Time{}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if err != nil {
		return "", time.Time{}
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		return "", time.Time{}
	}
	return tok, parseJWTExpiry(tok, time.Now().Add(50*time.Minute))
}

func parseJWTExpiry(jwt string, fallback time.Time) time.Time {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return fallback
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return fallback
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return fallback
	}
	return time.Unix(claims.Exp, 0)
}
