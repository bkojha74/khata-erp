package main

import (
	"context"
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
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

func main() {
	logger := telemetry.NewLogger("iam-service")
	secrets, err := auth.LoadRuntimeSecrets()
	if err != nil {
		logger.Error("security configuration error", "error", err)
		os.Exit(1)
	}
	tm := auth.NewTokenManager(secrets.JWTSecret)

	var repo application.Repository = memory.NewRepo()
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
		logger.Info("using mongodb repository")
	}

	var rev application.SessionRevoker = auth.NewMemoryRevocationChecker()
	if redisAddr := os.Getenv("REDIS_ADDR"); redisAddr != "" {
		rs := cache.NewRedisStore(cache.RedisConfig{
			Addr:     redisAddr,
			Password: os.Getenv("REDIS_PASSWORD"),
			UseTLS:   os.Getenv("REDIS_TLS") == "true",
		})
		if err := rs.Ping(context.Background()); err == nil {
			rev = cacheRevokerAdapter{c: auth.NewCacheRevocationChecker(rs, true)}
		}
	}

	var audPub audit.Publisher = audit.NewMemoryPublisher()
	if audURL := os.Getenv("AUDIT_SERVICE_URL"); audURL != "" {
		audPub = &audit.HTTPPublisher{BaseURL: audURL}
	}

	svc := application.NewService(
		repo,
		auth.NewPBKDF2Hasher(0),
		tm,
		rev,
		audPub,
	)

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
