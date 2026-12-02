package httpadapter

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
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

	// Internal ingestion endpoint for sibling microservices
	mux.HandleFunc("POST /internal/v1/audit/events", func(w http.ResponseWriter, r *http.Request) {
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

	mux.Handle("GET /api/v1/audit/events", withCtx(auth.RequirePermission("audit:log:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		limit, _ := strconv.Atoi(q.Get("limit"))
		events, err := svc.ListEvents(r.Context(), q.Get("entity_type"), q.Get("txn_id"), limit)
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR","message":"`+err.Error()+`"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"events": events, "count": len(events)})
	}))))

	mux.Handle("GET /api/v1/audit/verify", withCtx(auth.RequirePermission("audit:log:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count, err := svc.VerifyTenantChain(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"valid": false, "checked": count, "error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"valid": true, "checked": count})
	}))))

	mux.Handle("POST /api/v1/notifications/reminders", withCtx(auth.RequirePermission("khatabook:entry:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
}
