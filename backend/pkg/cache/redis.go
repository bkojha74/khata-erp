package cache

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// RedisConfig configures a lightweight pooled RESP2 client for GCP Memorystore Redis or local Redis.
type RedisConfig struct {
	Addr        string
	Password    string
	UseTLS      bool
	CACertPEM   string
	DialTimeout time.Duration
	IOTimeout   time.Duration
	PoolSize    int
}

// NewRedisConfigFromEnv builds RedisConfig from standard runtime environment variables.
func NewRedisConfigFromEnv() RedisConfig {
	return RedisConfig{
		Addr:      os.Getenv("REDIS_ADDR"),
		Password:  os.Getenv("REDIS_PASSWORD"),
		UseTLS:    os.Getenv("REDIS_TLS") == "true",
		CACertPEM: os.Getenv("REDIS_CA_CERT"),
	}
}

type redisConn struct {
	netConn net.Conn
	r       *bufio.Reader
}

// RedisStore implements Store over pooled Redis RESP2 connections with zero external dependencies.
type RedisStore struct {
	cfg  RedisConfig
	pool chan *redisConn
}

func NewRedisStore(cfg RedisConfig) *RedisStore {
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 2 * time.Second
	}
	if cfg.IOTimeout <= 0 {
		cfg.IOTimeout = 2 * time.Second
	}
	if cfg.PoolSize <= 0 {
		cfg.PoolSize = 16
	}
	return &RedisStore{
		cfg:  cfg,
		pool: make(chan *redisConn, cfg.PoolSize),
	}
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
	secs := int64(ttl.Seconds())
	if secs < 1 {
		secs = 1
	}
	// Atomically initialize with EX NX so a key never persists without a TTL if a crash occurs before INCR.
	_, _ = s.do(ctx, "SET", key, "0", "EX", strconv.FormatInt(secs, 10), "NX")
	res, err := s.do(ctx, "INCR", key)
	if err != nil {
		return 0, time.Time{}, err
	}
	count, err := strconv.ParseInt(res, 10, 64)
	if err != nil {
		return 0, time.Time{}, err
	}
	ttlStr, err := s.do(ctx, "TTL", key)
	if err == nil {
		if remSecs, pErr := strconv.ParseInt(ttlStr, 10, 64); pErr == nil && remSecs > 0 {
			return count, time.Now().UTC().Add(time.Duration(remSecs) * time.Second), nil
		}
	}
	return count, time.Now().UTC().Add(time.Duration(secs) * time.Second), nil
}

func (s *RedisStore) tlsConfig() (*tls.Config, error) {
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	pemData := strings.TrimSpace(s.cfg.CACertPEM)
	if pemData == "" {
		return tlsCfg, nil
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(pemData)) {
		return nil, errors.New("invalid REDIS_CA_CERT PEM data")
	}
	tlsCfg.RootCAs = pool
	return tlsCfg, nil
}

func (s *RedisStore) dialConn(ctx context.Context) (*redisConn, error) {
	dialer := &net.Dialer{Timeout: s.cfg.DialTimeout}
	var c net.Conn
	var err error
	if s.cfg.UseTLS {
		var tlsCfg *tls.Config
		tlsCfg, err = s.tlsConfig()
		if err != nil {
			return nil, err
		}
		c, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", s.cfg.Addr)
	} else {
		c, err = dialer.DialContext(ctx, "tcp", s.cfg.Addr)
	}
	if err != nil {
		return nil, err
	}
	rc := &redisConn{netConn: c, r: bufio.NewReader(c)}
	if s.cfg.Password != "" {
		_ = c.SetDeadline(time.Now().Add(s.cfg.IOTimeout))
		if err := writeArgs(c, "AUTH", s.cfg.Password); err != nil {
			_ = c.Close()
			return nil, err
		}
		if _, _, err := readReply(rc.r); err != nil {
			_ = c.Close()
			return nil, err
		}
	}
	return rc, nil
}

func (s *RedisStore) acquireConn(ctx context.Context) (*redisConn, error) {
	select {
	case rc := <-s.pool:
		if rc != nil {
			return rc, nil
		}
	default:
	}
	return s.dialConn(ctx)
}

func (s *RedisStore) releaseConn(rc *redisConn, broken bool) {
	if rc == nil {
		return
	}
	if broken {
		_ = rc.netConn.Close()
		return
	}
	select {
	case s.pool <- rc:
	default:
		_ = rc.netConn.Close()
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
	rc, err := s.acquireConn(ctx)
	if err != nil {
		return nil, false, err
	}
	broken := true
	defer func() { s.releaseConn(rc, broken) }()

	_ = rc.netConn.SetDeadline(time.Now().Add(s.cfg.IOTimeout))
	if err := writeArgs(rc.netConn, args...); err != nil {
		return nil, false, err
	}
	b, found, err := readReply(rc.r)
	if err != nil {
		return nil, false, err
	}
	broken = false
	return b, found, nil
}

func writeArgs(w io.Writer, args ...string) error {
	var sb strings.Builder
	_, _ = fmt.Fprintf(&sb, "*%d\r\n", len(args))
	for _, a := range args {
		_, _ = fmt.Fprintf(&sb, "$%d\r\n%s\r\n", len(a), a)
	}
	_, err := io.WriteString(w, sb.String())
	return err
}

func readReply(r *bufio.Reader) ([]byte, bool, error) {
	line, err := r.ReadString('\n')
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
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, false, err
		}
		return buf[:sz], true, nil
	default:
		return nil, false, fmt.Errorf("unsupported RESP prefix: %q", line[0])
	}
}
