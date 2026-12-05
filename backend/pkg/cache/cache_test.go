package cache_test

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/cache"
)

func TestMemoryStore_TTLAndIncr(t *testing.T) {
	ctx := context.Background()
	st := cache.NewMemoryStore()

	_ = st.Set(ctx, "k1", []byte("v1"), 40*time.Millisecond)
	got, err := st.Get(ctx, "k1")
	if err != nil || string(got) != "v1" {
		t.Fatalf("expected v1, got %q err=%v", got, err)
	}
	time.Sleep(60 * time.Millisecond)
	if _, err := st.Get(ctx, "k1"); !errors.Is(err, cache.ErrCacheMiss) {
		t.Fatalf("expected ErrCacheMiss after TTL expiry, got %v", err)
	}

	c1, _, _ := st.IncrWithTTL(ctx, "rl:ip1", time.Minute)
	c2, _, _ := st.IncrWithTTL(ctx, "rl:ip1", time.Minute)
	if c1 != 1 || c2 != 2 {
		t.Fatalf("expected 1 then 2, got %d then %d", c1, c2)
	}
}

func TestRedisStore_RESP2Protocol(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	defer func() { _ = ln.Close() }()

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		r := bufio.NewReader(conn)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(line, "*") {
				// Read the command lines quickly
				var parts []string
				n := int(line[1] - '0')
				for i := 0; i < n; i++ {
					_, _ = r.ReadString('\n') // $len
					arg, _ := r.ReadString('\n')
					parts = append(parts, strings.TrimSpace(arg))
				}
				switch parts[0] {
				case "PING":
					_, _ = conn.Write([]byte("+PONG\r\n"))
				case "SET":
					_, _ = conn.Write([]byte("+OK\r\n"))
				case "GET":
					_, _ = conn.Write([]byte("$5\r\nhello\r\n"))
				case "INCR":
					_, _ = conn.Write([]byte(":1\r\n"))
				case "EXPIRE":
					_, _ = conn.Write([]byte(":1\r\n"))
				case "TTL":
					_, _ = conn.Write([]byte(":10\r\n"))
				}
			}
		}
	}()

	rs := cache.NewRedisStore(cache.RedisConfig{Addr: ln.Addr().String()})
	ctx := context.Background()
	if err := rs.Ping(ctx); err != nil {
		t.Fatalf("ping failed: %v", err)
	}
	if err := rs.Set(ctx, "foo", []byte("hello"), 10*time.Second); err != nil {
		t.Fatalf("set failed: %v", err)
	}
	v, err := rs.Get(ctx, "foo")
	if err != nil || string(v) != "hello" {
		t.Fatalf("get failed: %q err=%v", v, err)
	}
	cnt, _, err := rs.IncrWithTTL(ctx, "rl:1", 10*time.Second)
	if err != nil || cnt != 1 {
		t.Fatalf("incr failed: %d err=%v", cnt, err)
	}
}
