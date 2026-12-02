package idempotency

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/tenant"
)

const (
	HeaderKey           = "Idempotency-Key"
	OfflineOriginHeader = "X-Offline-Origin"
)

// IsOfflineOrigin returns true when the request originated from an offline mobile sync queue.
func IsOfflineOrigin(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get(OfflineOriginHeader)), "true")
}

// Record stores a completed idempotent HTTP response scoped by tenant_id + key.
type Record struct {
	TenantID   string
	Key        string
	StatusCode int
	Body       []byte
	CreatedAt  time.Time
}

// Store defines the persistence contract (MongoDB TTL collection in production,
// in-memory store for tests and local scaffolding).
type Store interface {
	Get(ctx context.Context, tenantID, key string) (Record, bool, error)
	Save(ctx context.Context, rec Record) error
}

// MemoryStore is a concurrency-safe Store implementation for local dev & unit tests.
type MemoryStore struct {
	mu   sync.RWMutex
	data map[string]Record
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{data: make(map[string]Record)}
}

func (m *MemoryStore) Get(_ context.Context, tenantID, key string) (Record, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.data[tenantID+":"+key]
	return rec, ok, nil
}

func (m *MemoryStore) Save(_ context.Context, rec Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[rec.TenantID+":"+rec.Key] = rec
	return nil
}

// CacheStore persists idempotency records in a distributed cache.Store (e.g. Memorystore Redis) with a 24h TTL.
type CacheStore struct {
	store cache.Store
	ttl   time.Duration
}

func NewCacheStore(store cache.Store, ttl time.Duration) *CacheStore {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &CacheStore{store: store, ttl: ttl}
}

func (c *CacheStore) Get(ctx context.Context, tenantID, key string) (Record, bool, error) {
	raw, err := c.store.Get(ctx, "idem:"+tenantID+":"+key)
	if err != nil {
		return Record{}, false, nil
	}
	var rec Record
	if err := json.Unmarshal(raw, &rec); err != nil {
		return Record{}, false, err
	}
	return rec, true, nil
}

func (c *CacheStore) Save(ctx context.Context, rec Record) error {
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	return c.store.Set(ctx, "idem:"+rec.TenantID+":"+rec.Key, raw, c.ttl)
}

// Middleware enforces safe idempotent retries on mutating requests.
func Middleware(store Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		key := r.Header.Get(HeaderKey)
		if key == "" {
			http.Error(w, `{"code":"IDEMPOTENCY_KEY_REQUIRED","message":"Idempotency-Key header is required for mutations"}`, http.StatusBadRequest)
			return
		}
		tenantID, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"TENANT_REQUIRED","message":"tenant context missing"}`, http.StatusUnauthorized)
			return
		}
		if rec, found, err := store.Get(r.Context(), tenantID, key); err == nil && found {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Idempotent-Replay", "true")
			w.WriteHeader(rec.StatusCode)
			_, _ = w.Write(rec.Body)
			return
		}

		capW := &responseCapture{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(capW, r)

		if capW.statusCode >= 200 && capW.statusCode < 300 {
			_ = store.Save(r.Context(), Record{
				TenantID:   tenantID,
				Key:        key,
				StatusCode: capW.statusCode,
				Body:       bytes.Clone(capW.buf.Bytes()),
				CreatedAt:  time.Now().UTC(),
			})
		}
	})
}

type responseCapture struct {
	http.ResponseWriter
	statusCode int
	buf        bytes.Buffer
}

func (rc *responseCapture) WriteHeader(code int) {
	rc.statusCode = code
	rc.ResponseWriter.WriteHeader(code)
}

func (rc *responseCapture) Write(p []byte) (int, error) {
	rc.buf.Write(p)
	return rc.ResponseWriter.Write(p)
}
