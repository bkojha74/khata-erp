package cache

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RedisConfig configures a lightweight RESP2 client for GCP Memorystore Redis or local Redis.
type RedisConfig struct {
	Addr        string
	Password    string
	UseTLS      bool
	DialTimeout time.Duration
	IOTimeout   time.Duration
}

// RedisStore implements Store over Redis RESP2 with zero external dependencies.
type RedisStore struct {
	cfg  RedisConfig
	mu   sync.Mutex
	conn net.Conn
	r    *bufio.Reader
}

func NewRedisStore(cfg RedisConfig) *RedisStore {
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 2 * time.Second
	}
	if cfg.IOTimeout <= 0 {
		cfg.IOTimeout = 2 * time.Second
	}
	return &RedisStore{cfg: cfg}
}

func (s *RedisStore) Ping(ctx context.Context) error {
	resp, err := s.do(ctx, "PING")
	if err != nil {
		return err
	}
	if resp != "PONG" {
		return fmt.Errorf("unexpected PING response: %q", resp)
	}
	return nil
}

func (s *RedisStore) Get(ctx context.Context, key string) ([]byte, error) {
	val, found, err := s.doBulk(ctx, "GET", key)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrCacheMiss
	}
	return val, nil
}

func (s *RedisStore) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	if ttl > 0 {
		secs := int64(ttl.Seconds())
		if secs < 1 {
			secs = 1
		}
		_, err := s.do(ctx, "SET", key, string(val), "EX", strconv.FormatInt(secs, 10))
		return err
	}
	_, err := s.do(ctx, "SET", key, string(val))
	return err
}

func (s *RedisStore) Delete(ctx context.Context, key string) error {
	_, err := s.do(ctx, "DEL", key)
	return err
}

func (s *RedisStore) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, time.Time, error) {
	res, err := s.do(ctx, "INCR", key)
	if err != nil {
		return 0, time.Time{}, err
	}
	count, err := strconv.ParseInt(res, 10, 64)
	if err != nil {
		return 0, time.Time{}, err
	}
	secs := int64(ttl.Seconds())
	if secs < 1 {
		secs = 1
	}
	if count == 1 {
		_, _ = s.do(ctx, "EXPIRE", key, strconv.FormatInt(secs, 10))
		return count, time.Now().UTC().Add(time.Duration(secs) * time.Second), nil
	}
	ttlStr, err := s.do(ctx, "TTL", key)
	if err == nil {
		if remSecs, pErr := strconv.ParseInt(ttlStr, 10, 64); pErr == nil && remSecs > 0 {
			return count, time.Now().UTC().Add(time.Duration(remSecs) * time.Second), nil
		}
	}
	return count, time.Now().UTC().Add(time.Duration(secs) * time.Second), nil
}

func (s *RedisStore) ensureConn(ctx context.Context) error {
	if s.conn != nil {
		return nil
	}
	dialer := &net.Dialer{Timeout: s.cfg.DialTimeout}
	var c net.Conn
	var err error
	if s.cfg.UseTLS {
		c, err = tls.DialWithDialer(dialer, "tcp", s.cfg.Addr, &tls.Config{MinVersion: tls.VersionTLS12})
	} else {
		c, err = dialer.DialContext(ctx, "tcp", s.cfg.Addr)
	}
	if err != nil {
		return err
	}
	s.conn = c
	s.r = bufio.NewReader(c)
	if s.cfg.Password != "" {
		if err := s.writeArgs("AUTH", s.cfg.Password); err != nil {
			s.closeConnLocked()
			return err
		}
		if _, _, err := s.readReply(); err != nil {
			s.closeConnLocked()
			return err
		}
	}
	return nil
}

func (s *RedisStore) closeConnLocked() {
	if s.conn != nil {
		_ = s.conn.Close()
		s.conn = nil
		s.r = nil
	}
}

func (s *RedisStore) do(ctx context.Context, args ...string) (string, error) {
	b, _, err := s.doBulk(ctx, args...)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *RedisStore) doBulk(ctx context.Context, args ...string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureConn(ctx); err != nil {
		return nil, false, err
	}
	_ = s.conn.SetDeadline(time.Now().Add(s.cfg.IOTimeout))
	if err := s.writeArgs(args...); err != nil {
		s.closeConnLocked()
		return nil, false, err
	}
	b, found, err := s.readReply()
	if err != nil {
		s.closeConnLocked()
		return nil, false, err
	}
	return b, found, nil
}

func (s *RedisStore) writeArgs(args ...string) error {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("*%d\r\n", len(args)))
	for _, a := range args {
		sb.WriteString(fmt.Sprintf("$%d\r\n%s\r\n", len(a), a))
	}
	_, err := io.WriteString(s.conn, sb.String())
	return err
}

func (s *RedisStore) readReply() ([]byte, bool, error) {
	line, err := s.r.ReadString('\n')
	if err != nil {
		return nil, false, err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if len(line) == 0 {
		return nil, false, errors.New("empty redis reply")
	}
	switch line[0] {
	case '+', ':':
		return []byte(line[1:]), true, nil
	case '-':
		return nil, false, errors.New(line[1:])
	case '$':
		sz, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, false, err
		}
		if sz < 0 {
			return nil, false, nil
		}
		buf := make([]byte, sz+2)
		if _, err := io.ReadFull(s.r, buf); err != nil {
			return nil, false, err
		}
		return buf[:sz], true, nil
	default:
		return nil, false, fmt.Errorf("unsupported RESP prefix: %q", line[0])
	}
}
