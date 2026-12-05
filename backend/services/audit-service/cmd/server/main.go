package main

import (
	"context"
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	httpadapter "github.com/khata-erp/backend/services/audit-service/internal/adapters/http"
	"github.com/khata-erp/backend/services/audit-service/internal/adapters/memory"
	mongoadapter "github.com/khata-erp/backend/services/audit-service/internal/adapters/mongo"
	"github.com/khata-erp/backend/services/audit-service/internal/application"
)

func main() {
	logger := telemetry.NewLogger("audit-service")
	secrets, err := auth.LoadRuntimeSecrets()
	if err != nil {
		logger.Error("security configuration error", "error", err)
		os.Exit(1)
	}
	tm := auth.NewTokenManager(secrets.JWTSecret)

	var repo application.Repository = memory.NewRepo()
	var txRunner db.TxRunner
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
		txRunner = db.NewMongoTxRunner(client)
		logger.Info("using mongodb repository")
	}

	sender := &application.WebhookNotificationSender{
		ChannelURLs: map[application.NotificationChannel]string{
			application.ChannelWhatsApp: os.Getenv("WHATSAPP_WEBHOOK_URL"),
			application.ChannelSMS:      os.Getenv("SMS_WEBHOOK_URL"),
			application.ChannelEmail:    os.Getenv("EMAIL_WEBHOOK_URL"),
		},
		BearerToken: os.Getenv("NOTIFICATION_PROVIDER_TOKEN"),
		Logger:      logger,
	}
	svc := application.NewService(repo, sender)
	if txRunner != nil {
		svc.WithTxRunner(txRunner)
	}

	mux := http.NewServeMux()
	httpadapter.RegisterRoutesWithSecret(mux, svc, tm, secrets.InternalAuthSecret)

	addr := ":8087"
	if p := os.Getenv("PORT"); p != "" {
		addr = ":" + p
	}
	handler := httpx.SecurityHeadersMiddleware(httpx.BodyLimitMiddleware(httpx.DefaultMaxBodyBytes, telemetry.TraceMiddleware(mux)))
	if err := httpx.RunWithGracefulShutdown(httpx.NewHardenedServer(addr, handler), logger); err != nil {
		logger.Error("server exited", "error", err)
		os.Exit(1)
	}
}
