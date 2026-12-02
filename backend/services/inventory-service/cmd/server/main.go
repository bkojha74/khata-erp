package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/telemetry"
	grpcadapter "github.com/khata-erp/backend/services/inventory-service/internal/adapters/grpc"
	httpadapter "github.com/khata-erp/backend/services/inventory-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/inventory-service/internal/adapters/memory"
	mongoadapter "github.com/khata-erp/backend/services/inventory-service/internal/adapters/mongo"
	"github.com/khata-erp/backend/services/inventory-service/internal/application"
)

func main() {
	logger := telemetry.NewLogger("inventory-service")
	secrets, err := auth.LoadRuntimeSecrets()
	if err != nil {
		logger.Error("security configuration error", "error", err)
		os.Exit(1)
	}
	tm := auth.NewTokenManager(secrets.JWTSecret)

	var repo application.Repository = memory.NewRepo()
	var seq db.SequenceGenerator = db.NewMemorySequenceGenerator()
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
		repo = mongoadapter.NewRepo(database)
		seq = db.NewMongoSequenceGenerator(database)
		obStore = db.NewMongoOutboxStore(database)
		logger.Info("using mongodb repository")
	}

	var audPub audit.Publisher = audit.NewMemoryPublisher()
	if audURL := os.Getenv("AUDIT_SERVICE_URL"); audURL != "" {
		audPub = &audit.HTTPPublisher{BaseURL: audURL}
	}

	var broker outbox.BrokerPublisher = outbox.LogBrokerPublisher{Logger: logger}
	if os.Getenv("PUBSUB_EMULATOR_HOST") != "" || os.Getenv("GCP_PROJECT_ID") != "" {
		broker = outbox.NewDefaultPubSubPublisher()
	}
	relayCtx, cancelRelay := context.WithCancel(context.Background())
	defer cancelRelay()
	outbox.StartRelayLoop(relayCtx, 2*time.Second, 50, outbox.NewRelay(obStore, broker), logger)

	svc := application.NewService(repo, seq, audPub, obStore)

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
	httpadapter.RegisterRoutesWithSecret(mux, svc, tm, secrets.InternalAuthSecret)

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
