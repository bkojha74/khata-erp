package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	grpcadapter "github.com/khata-erp/backend/services/inventory-service/internal/adapters/grpc"
	httpadapter "github.com/khata-erp/backend/services/inventory-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/inventory-service/internal/adapters/memory"
	mongoadapter "github.com/khata-erp/backend/services/inventory-service/internal/adapters/mongo"
	"github.com/khata-erp/backend/services/inventory-service/internal/application"
)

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
	auth.InjectSignedSecurityHeaders(req.Header, tenant.SecurityContext{TenantID: tenantID, ActorID: "inventory-service"}, q.internalSecret)
	resp, err := q.client.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("tenant %s quota exceeded for %s", tenantID, resource)
	}
	return nil
}

func main() {
	logger := telemetry.NewLogger("inventory-service")
	shutdownOTel := telemetry.InitTracer(context.Background(), "inventory-service")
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
	var seq db.SequenceGenerator = db.NewMemorySequenceGenerator()
	var obStore outbox.Store = outbox.NewMemoryStore()
	var idemStore idempotency.Store = idempotency.NewMemoryStore()
	var txRunner db.TxRunner = db.NoopTxRunner{}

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
		seq = db.NewMongoSequenceGenerator(database)
		obStore = db.NewMongoOutboxStoreWithCipher(database, dataCipher)
		idemStore = db.NewMongoIdempotencyStore(database)
		txRunner = db.NewMongoTxRunner(client)
		logger.Info("using mongodb repository")
	}

	if redisAddr := os.Getenv("REDIS_ADDR"); redisAddr != "" {
		rs := cache.NewRedisStore(cache.NewRedisConfigFromEnv())
		if err := rs.Ping(context.Background()); err == nil {
			idemStore = idempotency.NewCacheStore(rs, 0)
		}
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

	svc := application.NewService(repo, seq, audPub, obStore).WithTxRunner(txRunner).WithBlindIndexKey(secrets.BlindIndexKey)
	if tenURL := os.Getenv("TENANT_SERVICE_URL"); tenURL != "" {
		svc.WithQuotaChecker(&httpQuotaChecker{
			baseURL:        tenURL,
			internalSecret: secrets.InternalAuthSecret,
			client:         httpx.NewCloudRunClient(3 * time.Second),
		})
	}

	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-relayCtx.Done():
				return
			case <-ticker.C:
				if n, err := svc.ReleaseExpiredReservations(relayCtx); err != nil {
					logger.Warn("reservation sweeper error", "error", err)
				} else if n > 0 {
					logger.Info("released expired stock reservations", "count", n)
				}
			}
		}
	}()

	grpcPort := os.Getenv("GRPC_PORT")
	if grpcPort == "" {
		grpcPort = "9083"
	}
	if grpcPort != "off" {
		lis, err := net.Listen("tcp", ":"+grpcPort)
		if err != nil {
			logger.Error("failed to bind grpc port", "port", grpcPort, "error", err)
			os.Exit(1)
		}
		gs := grpcadapter.NewServer(svc, secrets.InternalAuthSecret)
		defer gs.GracefulStop()
		go func() {
			logger.Info("starting inventory-service grpc server", "addr", ":"+grpcPort)
			if err := gs.Serve(lis); err != nil {
				logger.Error("grpc server exited", "error", err)
			}
		}()
	}

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithIdempotency(mux, svc, tm, idemStore, secrets.InternalAuthSecret)

	addr := ":8083"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
