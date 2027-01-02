package httpadapter

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/services/reporting-service/internal/application"
	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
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
	telemetry.RegisterProbeRoutes(mux, "reporting-service", nil)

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
		page := db.ParsePageParams(r.URL.Query().Get("limit"), r.URL.Query().Get("cursor"))
		sliced, nextCursor := db.SlicePage(list, page, func(e domain.Expense) string { return e.ExpenseID })
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"expenses":    sliced,
			"next_cursor": nextCursor,
			"has_more":    nextCursor != "",
		})
	}))))

	mux.Handle("POST /api/v1/reports/eod/close", withCtx(auth.RequireAnyPermission([]string{"reports:eod:close", "tenant:admin:manage"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.CloseDayInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		snap, err := svc.CloseDayEOD(r.Context(), in)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusConflict, "CONFLICT", err.Error())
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
		bdate := r.URL.Query().Get("business_date")
		csvData, err := svc.ExportEODCSV(r.Context(), bdate)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		if uri := svc.ArchiveExport(r.Context(), bdate, "csv", "text/csv", []byte(csvData)); uri != "" {
			w.Header().Set("X-Archive-URI", uri)
		}
		w.Header().Set("Content-Type", "text/csv")
		_, _ = w.Write([]byte(csvData))
	}))))

	mux.Handle("GET /api/v1/reports/eod/export.pdf", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bdate := r.URL.Query().Get("business_date")
		pdfBytes, err := svc.ExportEODPDF(r.Context(), bdate)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		if uri := svc.ArchiveExport(r.Context(), bdate, "pdf", "application/pdf", pdfBytes); uri != "" {
			w.Header().Set("X-Archive-URI", uri)
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="eod-report.pdf"`)
		_, _ = w.Write(pdfBytes)
	}))))

	mux.Handle("GET /api/v1/reports/eod/export.xlsx", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bdate := r.URL.Query().Get("business_date")
		xlsxBytes, err := svc.ExportEODXLSX(r.Context(), bdate)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		if uri := svc.ArchiveExport(r.Context(), bdate, "xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", xlsxBytes); uri != "" {
			w.Header().Set("X-Archive-URI", uri)
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", `attachment; filename="eod-report.xlsx"`)
		_, _ = w.Write(xlsxBytes)
	}))))

	mux.Handle("GET /api/v1/reports/gstr", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		summary, err := svc.GetGSTRSummary(r.Context(), r.URL.Query().Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(summary)
	}))))

	mux.Handle("GET /api/v1/reports/gstr/export.csv", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		csvData, err := svc.ExportGSTRCSV(r.Context(), r.URL.Query().Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="gstr-summary.csv"`)
		_, _ = w.Write([]byte(csvData))
	}))))

	mux.Handle("GET /api/v1/reports/gstr/monthly", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rpt, err := svc.GetMonthlyGSTReport(r.Context(), r.URL.Query().Get("month"))
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rpt)
	}))))

	mux.Handle("GET /api/v1/reports/gstr/monthly/export.csv", withCtx(auth.RequirePermission("reports:sales:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		month := r.URL.Query().Get("month")
		csvData, err := svc.ExportMonthlyGSTCSV(r.Context(), month)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="monthly-gst-report.csv"`)
		_, _ = w.Write([]byte(csvData))
	}))))

	mux.Handle("GET /api/v1/reports/profit", withCtx(auth.RequirePermission("reports:profit:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		report, err := svc.GetProfitBreakdown(r.Context(), r.URL.Query().Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(report)
	}))))

	mux.Handle("GET /api/v1/reports/profit/export.csv", withCtx(auth.RequirePermission("reports:profit:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		csvData, err := svc.ExportProfitCSV(r.Context(), r.URL.Query().Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="profit-breakdown.csv"`)
		_, _ = w.Write([]byte(csvData))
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
		if err := svc.HandlePubSubEvent(r.Context(), evt); err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR","message":"`+err.Error()+`"}`, http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
