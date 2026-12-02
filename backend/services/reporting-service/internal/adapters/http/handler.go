package httpadapter

import (
	"encoding/json"
	"net/http"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/reporting-service/internal/application"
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
		_, _ = w.Write([]byte(`{"status":"ok","service":"reporting-service"}`))
	})

	mux.Handle("POST /api/v1/expenses", withCtx(auth.RequirePermission("expenses:entry:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.RecordExpenseInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		exp, err := svc.RecordExpense(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(exp)
	}))))

	mux.Handle("GET /api/v1/expenses", withCtx(auth.RequirePermission("expenses:entry:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.ListExpenses(r.Context(), r.URL.Query().Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"expenses": list})
	}))))

	mux.Handle("POST /api/v1/reports/eod/close", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.CloseDayInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		snap, err := svc.CloseDayEOD(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(snap)
	}))))

	mux.Handle("GET /api/v1/reports/eod", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		snap, err := svc.GetEODSnapshot(r.Context(), r.URL.Query().Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(snap)
	}))))

	mux.Handle("GET /api/v1/reports/eod/export.csv", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		csvData, err := svc.ExportEODCSV(r.Context(), r.URL.Query().Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		_, _ = w.Write([]byte(csvData))
	}))))
}
