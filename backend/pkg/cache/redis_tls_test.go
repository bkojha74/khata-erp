package cache

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

func testSelfSignedCAPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-memorystore-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestNewRedisConfigFromEnvAndTLSCA(t *testing.T) {
	caPEM := testSelfSignedCAPEM(t)
	t.Setenv("REDIS_ADDR", "10.0.0.5:6378")
	t.Setenv("REDIS_PASSWORD", "secret")
	t.Setenv("REDIS_TLS", "true")
	t.Setenv("REDIS_CA_CERT", caPEM)

	cfg := NewRedisConfigFromEnv()
	if cfg.Addr != "10.0.0.5:6378" || cfg.Password != "secret" || !cfg.UseTLS || cfg.CACertPEM != caPEM {
		t.Fatalf("unexpected env redis config: %+v", cfg)
	}

	s := NewRedisStore(cfg)
	tlsCfg, err := s.tlsConfig()
	if err != nil {
		t.Fatalf("expected valid CA PEM, got error: %v", err)
	}
	if tlsCfg.RootCAs == nil {
		t.Fatalf("expected RootCAs to be populated from REDIS_CA_CERT")
	}

	bad := NewRedisStore(RedisConfig{UseTLS: true, CACertPEM: "not-a-pem"})
	if _, err := bad.tlsConfig(); err == nil {
		t.Fatalf("expected error on invalid REDIS_CA_CERT")
	}
}
