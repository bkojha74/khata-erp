package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	httpadapter "github.com/khata-erp/backend/services/iam-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/iam-service/internal/adapters/memory"
	mongoadapter "github.com/khata-erp/backend/services/iam-service/internal/adapters/mongo"
	"github.com/khata-erp/backend/services/iam-service/internal/application"
)

type cacheRevokerAdapter struct {
	c *auth.CacheRevocationChecker
}

func (a cacheRevokerAdapter) RevokeUserTokens(userID string, minVersion int64) {
	_ = a.c.RevokeUserTokens(context.Background(), userID, minVersion)
}

type httpQuotaChecker struct {
	baseURL        string
	internalSecret []byte
	client         *http.Client
}

func (q *httpQuotaChecker) CheckQuota(ctx context.Context, tenantID, resource string, currentCount int) error {
	raw, _ := json.Marshal(map[string]any{"resource": resource, "current_count": currentCount})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, q.baseURL+"/internal/v1/tenants/quota/check", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	auth.InjectSignedSecurityHeaders(req.Header, tenant.SecurityContext{TenantID: tenantID, ActorID: "iam-service"}, q.internalSecret)
	resp, err := q.client.Do(req)
	if err != nil {
		return nil // fail-open if tenant-service is unreachable during standalone local runs
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("tenant %s quota exceeded for %s", tenantID, resource)
	}
	return nil
}

func main() {
	logger := telemetry.NewLogger("iam-service")
	shutdownOTel := telemetry.InitTracer(context.Background(), "iam-service")
	defer func() { _ = shutdownOTel(context.Background()) }()
	secrets, err := auth.LoadRuntimeSecrets()
	if err != nil {
		logger.Error("security configuration error", "error", err)
		os.Exit(1)
	}
	dataCipher, err := auth.NewDataCipherFromSecrets(secrets)
	if err != nil {
		logger.Error("data encryption configuration error", "error", err)
		os.Exit(1)
	}
	tm := auth.NewTokenManager(secrets.JWTSecret)

	var repo application.Repository = memory.NewRepo()
	var obStore outbox.Store = outbox.NewMemoryStore()
	if mongoURI := os.Getenv("MONGODB_URI"); mongoURI != "" {
		client, database, err := db.ConnectMongo(context.Background(), db.AtlasPSCConfig{
			URI:          mongoURI,
			DatabaseName: os.Getenv("MONGODB_DATABASE"),
		})
		if err != nil {
			logger.Error("failed to connect to mongodb", "error", err)
			os.Exit(1)
		}
		defer func() { _ = client.Disconnect(context.Background()) }()
		_ = db.EnsureCoreIndexes(context.Background(), database)
		repo = mongoadapter.NewRepoWithCipher(database, secrets.BlindIndexKey, dataCipher)
		obStore = db.NewMongoOutboxStoreWithCipher(database, dataCipher)
		logger.Info("using mongodb repository")
	}

	var rev application.SessionRevoker = auth.NewMemoryRevocationChecker()
	var attemptCache cache.Store
	failOpen := secrets.Env != "production" && secrets.Env != "prod"
	if redisAddr := os.Getenv("REDIS_ADDR"); redisAddr != "" {
		rs := cache.NewRedisStore(cache.NewRedisConfigFromEnv())
		if err := rs.Ping(context.Background()); err == nil {
			rev = cacheRevokerAdapter{c: auth.NewCacheRevocationChecker(rs, failOpen)}
			attemptCache = rs
		} else if !failOpen {
			logger.Error("redis ping failed in production; refusing to boot iam-service without distributed revocation", "addr", redisAddr, "error", err)
			os.Exit(1)
		}
	} else if !failOpen && os.Getenv("MONGODB_URI") != "" {
		logger.Error("REDIS_ADDR is required when running iam-service in production with MongoDB; refusing to boot without distributed revocation")
		os.Exit(1)
	}

	var audPub audit.Publisher = audit.NewMemoryPublisher()
	if audURL := os.Getenv("AUDIT_SERVICE_URL"); audURL != "" {
		audPub = &audit.HTTPPublisher{BaseURL: audURL, InternalSecret: secrets.InternalAuthSecret}
	}

	var broker outbox.BrokerPublisher = outbox.LogBrokerPublisher{Logger: logger}
	if os.Getenv("PUBSUB_EMULATOR_HOST") != "" || os.Getenv("GCP_PROJECT_ID") != "" {
		broker = outbox.NewDefaultPubSubPublisher()
	}
	relayCtx, cancelRelay := context.WithCancel(context.Background())
	defer cancelRelay()
	outbox.StartRelayLoop(relayCtx, 2*time.Second, 50, outbox.NewRelay(obStore, broker), logger)

	svc := application.NewService(
		repo,
		auth.NewArgon2idHasher(),
		tm,
		rev,
		audPub,
	).WithBlindIndexKey(secrets.BlindIndexKey).WithDataCipher(dataCipher).WithOutbox(obStore).WithAttemptCache(attemptCache).WithRequireAdminMFA(os.Getenv("REQUIRE_ADMIN_MFA") == "true")
	if tenURL := os.Getenv("TENANT_SERVICE_URL"); tenURL != "" {
		svc.WithQuotaChecker(&httpQuotaChecker{
			baseURL:        tenURL,
			internalSecret: secrets.InternalAuthSecret,
			client:         httpx.NewCloudRunClient(3 * time.Second),
		})
	}

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithSecret(mux, svc, tm, secrets.InternalAuthSecret)

	addr := ":8082"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
