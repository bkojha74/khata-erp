package main

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/telemetry"
	httpadapter "github.com/khata-erp/backend/services/tenant-service/internal/adapters/http"
	mongoadapter "github.com/khata-erp/backend/services/tenant-service/internal/adapters/mongo"
	"github.com/khata-erp/backend/services/tenant-service/internal/application"
)

func main() {
	logger := telemetry.NewLogger("tenant-service")
	shutdownOTel := telemetry.InitTracer(context.Background(), "tenant-service")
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

	var repo application.Repository = application.NewMemoryRepo()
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
		repo = mongoadapter.NewRepoWithCipher(database, dataCipher)
		obStore = db.NewMongoOutboxStoreWithCipher(database, dataCipher)
		logger.Info("using mongodb repository")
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

	svc := application.NewServiceWithEvents(repo, audPub, obStore)

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithSecret(mux, svc, tm, secrets.InternalAuthSecret)

	addr := ":8081"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
