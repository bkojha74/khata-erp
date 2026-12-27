package main

import (
	"context"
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
	"github.com/khata-erp/backend/services/sales-service/internal/adapters/clients"
	httpadapter "github.com/khata-erp/backend/services/sales-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/sales-service/internal/adapters/memory"
	mongoadapter "github.com/khata-erp/backend/services/sales-service/internal/adapters/mongo"
	"github.com/khata-erp/backend/services/sales-service/internal/application"
)

func main() {
	logger := telemetry.NewLogger("sales-service")
	shutdownOTel := telemetry.InitTracer(context.Background(), "sales-service")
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
	invURL := os.Getenv("INVENTORY_SERVICE_URL")
	if invURL == "" {
		invURL = "http://localhost:8083"
	}
	khaURL := os.Getenv("KHATABOOK_SERVICE_URL")
	if khaURL == "" {
		khaURL = "http://localhost:8085"
	}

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
		repo = mongoadapter.NewRepoWithCipher(database, dataCipher)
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

	var invClient application.InventoryClient = clients.NewHTTPInventoryClient(invURL, secrets.InternalAuthSecret)
	if invGRPC := os.Getenv("INVENTORY_GRPC_ADDR"); invGRPC != "" {
		gc, conn, err := clients.NewGRPCInventoryClient(invGRPC, secrets.InternalAuthSecret)
		if err != nil {
			logger.Error("failed to dial inventory grpc", "addr", invGRPC, "error", err)
			os.Exit(1)
		}
		defer func() { _ = conn.Close() }()
		invClient = gc
		logger.Info("using inventory-service gRPC client", "addr", invGRPC)
	}

	var khaClient application.KhatabookClient = clients.NewHTTPKhatabookClient(khaURL, secrets.InternalAuthSecret)
	if khaGRPC := os.Getenv("KHATABOOK_GRPC_ADDR"); khaGRPC != "" {
		gc, conn, err := clients.NewGRPCKhatabookClient(khaGRPC, secrets.InternalAuthSecret)
		if err != nil {
			logger.Error("failed to dial khatabook grpc", "addr", khaGRPC, "error", err)
			os.Exit(1)
		}
		defer func() { _ = conn.Close() }()
		khaClient = gc
		logger.Info("using khatabook-service gRPC client", "addr", khaGRPC)
	}

	var audPub audit.Publisher = audit.NewMemoryPublisher()
	if audURL := os.Getenv("AUDIT_SERVICE_URL"); audURL != "" {
		audPub = &audit.HTTPPublisher{BaseURL: audURL, InternalSecret: secrets.InternalAuthSecret}
	}

	var broker outbox.BrokerPublisher = outbox.LogBrokerPublisher{Logger: logger}
	if os.Getenv("PUBSUB_EMULATOR_HOST") != "" || os.Getenv("GCP_PROJECT_ID") != "" {
		broker = outbox.NewDefaultPubSubPublisher()
	}

	tm := auth.NewTokenManager(secrets.JWTSecret)
	svc := application.NewService(repo, invClient, khaClient, seq, audPub, obStore).WithTxRunner(txRunner)
	if tenURL := os.Getenv("TENANT_SERVICE_URL"); tenURL != "" {
		svc.WithTenantConfigClient(clients.NewHTTPTenantConfigClient(tenURL, secrets.InternalAuthSecret))
	}

	bgCtx, cancelBG := context.WithCancel(context.Background())
	defer cancelBG()
	outbox.StartRelayLoop(bgCtx, 2*time.Second, 50, outbox.NewRelay(obStore, broker), logger)

	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-bgCtx.Done():
				return
			case <-ticker.C:
				if n, err := svc.RecoverStuckSagas(bgCtx, 2*time.Minute); err != nil {
					logger.Warn("saga recovery error", "error", err)
				} else if n > 0 {
					logger.Info("recovered stuck sagas", "count", n)
				}
			}
		}
	}()

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithSecret(mux, svc, tm, idemStore, secrets.InternalAuthSecret)

	addr := ":8084"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
