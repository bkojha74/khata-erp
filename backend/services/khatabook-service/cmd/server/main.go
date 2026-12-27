package main

import (
	"context"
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
	"github.com/khata-erp/backend/services/khatabook-service/internal/adapters/clients"
	grpcadapter "github.com/khata-erp/backend/services/khatabook-service/internal/adapters/grpc"
	httpadapter "github.com/khata-erp/backend/services/khatabook-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/khatabook-service/internal/adapters/memory"
	mongoadapter "github.com/khata-erp/backend/services/khatabook-service/internal/adapters/mongo"
	"github.com/khata-erp/backend/services/khatabook-service/internal/application"
)

func main() {
	logger := telemetry.NewLogger("khatabook-service")
	shutdownOTel := telemetry.InitTracer(context.Background(), "khatabook-service")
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
	if salesURL := os.Getenv("SALES_SERVICE_URL"); salesURL != "" {
		svc.WithSalesClient(clients.NewHTTPSalesShiftClient(salesURL, secrets.InternalAuthSecret))
	}

	grpcPort := os.Getenv("GRPC_PORT")
	if grpcPort == "" {
		grpcPort = "9085"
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
			logger.Info("starting khatabook-service grpc server", "addr", ":"+grpcPort)
			if err := gs.Serve(lis); err != nil {
				logger.Error("grpc server exited", "error", err)
			}
		}()
	}

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithIdempotency(mux, svc, tm, idemStore, secrets.InternalAuthSecret)

	addr := ":8085"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
