package httpadapter

import (
	"encoding/json"
	"net/http"
	"os"
	"strconv"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/services/audit-service/internal/application"
)

func RegisterRoutes(mux *http.ServeMux, svc *application.Service, tm *auth.TokenManager) {
	RegisterRoutesWithSecret(mux, svc, tm, nil)
}

func RegisterRoutesWithSecret(mux *http.ServeMux, svc *application.Service, tm *auth.TokenManager, internalSecret []byte) {
	withCtx := func(next http.Handler) http.Handler {
		return auth.InternalContextMiddlewareWithSigning(tm, internalSecret, next)
	}

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"audit-service"}`))
	})
	telemetry.RegisterProbeRoutes(mux, "audit-service", nil)

	// Internal ingestion endpoint for sibling microservices
	ingestHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var evt audit.Event
		if err := json.NewDecoder(r.Body).Decode(&evt); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		saved, err := svc.RecordEvent(r.Context(), evt)
		if err != nil {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(saved)
	})
	if len(internalSecret) > 0 {
		mux.Handle("POST /internal/v1/audit/events", withCtx(ingestHandler))
	} else {
		mux.Handle("POST /internal/v1/audit/events", ingestHandler)
	}

	internalNotifyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.ReminderInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		rec, err := svc.SendReminder(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(rec)
	})
	if len(internalSecret) > 0 {
		mux.Handle("POST /internal/v1/notifications/send", withCtx(internalNotifyHandler))
	} else {
		mux.Handle("POST /internal/v1/notifications/send", internalNotifyHandler)
	}

	mux.Handle("GET /api/v1/audit/events", withCtx(auth.RequirePermission("audit:log:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page := db.ParsePageParams(q.Get("limit"), q.Get("cursor"))
		events, err := svc.ListEvents(r.Context(), q.Get("entity_type"), q.Get("txn_id"), 0)
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR","message":"`+err.Error()+`"}`, http.StatusInternalServerError)
			return
		}
		sliced, nextCursor := db.SlicePage(events, page, func(e audit.Event) string { return e.AuditID })
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"events":      sliced,
			"count":       len(sliced),
			"next_cursor": nextCursor,
			"has_more":    nextCursor != "",
		})
	}))))

	mux.Handle("GET /api/v1/audit/verify", withCtx(auth.RequirePermission("audit:log:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		count, err := svc.VerifyTenantChainWindow(r.Context(), limit)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"valid": false, "checked": count, "error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"valid": true, "checked": count})
	}))))

	mux.Handle("POST /api/v1/audit/archive", withCtx(auth.RequirePermission("audit:log:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uri, count, err := svc.ArchiveTenantEvents(r.Context(), r.URL.Query().Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"archive_uri": uri, "archived_events": count})
	}))))

	mux.Handle("POST /api/v1/notifications/reminders", withCtx(auth.RequireAnyPermission([]string{"khatabook:entry:read", "tenant:admin:manage"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.ReminderInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		rec, err := svc.SendReminder(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(rec)
	}))))

	mux.Handle("GET /api/v1/notifications", withCtx(auth.RequireAuthenticated(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		page := db.ParsePageParams(q.Get("limit"), q.Get("cursor"))
		list, err := svc.ListNotifications(r.Context(), q.Get("channel"), 0)
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR","message":"`+err.Error()+`"}`, http.StatusInternalServerError)
			return
		}
		sliced, nextCursor := db.SlicePage(list, page, func(rec application.NotificationReceipt) string { return rec.NotificationID })
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"notifications": sliced,
			"next_cursor":   nextCursor,
			"has_more":      nextCursor != "",
		})
	}))))

	mux.HandleFunc("POST /internal/v1/events/pubsub", func(w http.ResponseWriter, r *http.Request) {
		if !auth.AuthorizePubSubPush(r, internalSecret, os.Getenv("PUBSUB_VERIFICATION_TOKEN")) {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"invalid or missing pubsub push credentials"}`, http.StatusUnauthorized)
			return
		}
		evt, err := outbox.DecodePubSubPush(r.Body)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		if _, err := svc.HandlePubSubEvent(r.Context(), evt); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
