package cache

import (
	"context"
	"errors"
	"sync"
	"time"
)

var ErrCacheMiss = errors.New("cache key not found")

// Store defines a unified distributed cache contract (Memorystore Redis in GCP, MemoryStore locally).
type Store interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
	// IncrWithTTL atomically increments a counter and sets ttl when the key is newly created.
	IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (count int64, resetAt time.Time, err error)
	Ping(ctx context.Context) error
}

type memEntry struct {
	val       []byte
	counter   int64
	isCounter bool
	expiresAt time.Time
}

// MemoryStore is a concurrency-safe TTL cache implementation for local dev and unit tests.
type MemoryStore struct {
	mu   sync.Mutex
	data map[string]memEntry
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{data: make(map[string]memEntry)}
}

func (m *MemoryStore) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.data[key]
	if !ok {
		return nil, ErrCacheMiss
	}
	if !e.expiresAt.IsZero() && time.Now().UTC().After(e.expiresAt) {
		delete(m.data, key)
		return nil, ErrCacheMiss
	}
	out := make([]byte, len(e.val))
	copy(out, e.val)
	return out, nil
}

func (m *MemoryStore) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var exp time.Time
	if ttl > 0 {
		exp = time.Now().UTC().Add(ttl)
	}
	cp := make([]byte, len(val))
	copy(cp, val)
	m.data[key] = memEntry{val: cp, expiresAt: exp}
	return nil
}

func (m *MemoryStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *MemoryStore) IncrWithTTL(_ context.Context, key string, ttl time.Duration) (int64, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	e, ok := m.data[key]
	if !ok || (!e.expiresAt.IsZero() && now.After(e.expiresAt)) {
		exp := now.Add(ttl)
		m.data[key] = memEntry{counter: 1, isCounter: true, expiresAt: exp}
		return 1, exp, nil
	}
	e.counter++
	m.data[key] = e
	return e.counter, e.expiresAt, nil
}

func (m *MemoryStore) Ping(_ context.Context) error {
	return nil
}
