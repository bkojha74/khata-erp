package httpadapter

import (
	"encoding/json"
	"net/http"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/services/khatabook-service/internal/application"
	"github.com/khata-erp/backend/services/khatabook-service/internal/domain"
)

func RegisterRoutes(mux *http.ServeMux, svc *application.Service, tm *auth.TokenManager) {
	RegisterRoutesWithSecret(mux, svc, tm, nil)
}

func RegisterRoutesWithSecret(mux *http.ServeMux, svc *application.Service, tm *auth.TokenManager, internalSecret []byte) {
	RegisterRoutesWithIdempotency(mux, svc, tm, nil, internalSecret)
}

func RegisterRoutesWithIdempotency(mux *http.ServeMux, svc *application.Service, tm *auth.TokenManager, idemStore idempotency.Store, internalSecret []byte) {
	withCtx := func(next http.Handler) http.Handler {
		return auth.InternalContextMiddlewareWithSigning(tm, internalSecret, next)
	}
	withIdem := func(next http.Handler) http.Handler {
		if idemStore == nil {
			return withCtx(next)
		}
		return withCtx(idempotency.Middleware(idemStore, next))
	}

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"khatabook-service"}`))
	})
	telemetry.RegisterProbeRoutes(mux, "khatabook-service", nil)

	mux.Handle("GET /api/v1/khatabook/customers", withCtx(auth.RequirePermission("khatabook:customer:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		list, err := svc.ListCustomers(r.Context(), q.Get("q"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		page, nextCursor := db.SlicePage(list, db.ParsePageParams(q.Get("limit"), q.Get("cursor")), func(c domain.Customer) string {
			return c.CustomerID
		})
		resp := map[string]any{"customers": page}
		if nextCursor != "" {
			resp["next_cursor"] = nextCursor
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))))

	mux.Handle("PATCH /api/v1/khatabook/customers/{customerID}", withCtx(auth.RequirePermission("khatabook:entry:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.UpdateCustomerInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		c, err := svc.UpdateCustomer(r.Context(), r.PathValue("customerID"), in)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(c)
	}))))

	mux.Handle("POST /api/v1/khatabook/customers", withCtx(auth.RequirePermission("khatabook:entry:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.CreateCustomerInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		c, err := svc.CreateCustomer(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(c)
	}))))

	mux.Handle("POST /api/v1/khatabook/entries", withIdem(auth.RequirePermission("khatabook:entry:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.PostEntryInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		entry, err := svc.PostEntry(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(entry)
	}))))

	mux.Handle("GET /api/v1/khatabook/customers/{customerID}/ledger", withCtx(auth.RequirePermission("khatabook:customer:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cid := r.PathValue("customerID")
		q := r.URL.Query()
		cust, err := svc.GetCustomer(r.Context(), cid)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		entries, _ := svc.GetCustomerLedgerRange(r.Context(), cid, q.Get("from"), q.Get("to"))
		page, nextCursor := db.SlicePage(entries, db.ParsePageParams(q.Get("limit"), q.Get("cursor")), func(e domain.KhataEntry) string {
			return e.EntryID
		})
		aging, _ := svc.GetCustomerAging(r.Context(), cid)
		resp := map[string]any{
			"customer": cust,
			"entries":  page,
			"aging":    aging,
		}
		if nextCursor != "" {
			resp["next_cursor"] = nextCursor
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))))

	mux.Handle("GET /api/v1/khatabook/customers/{customerID}/statement.pdf", withCtx(auth.RequirePermission("khatabook:customer:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		pdfBytes, err := svc.ExportStatementPDF(r.Context(), r.PathValue("customerID"), q.Get("from"), q.Get("to"))
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="statement.pdf"`)
		_, _ = w.Write(pdfBytes)
	}))))

	mux.Handle("POST /api/v1/khatabook/entries/{entryID}/reverse", withCtx(auth.RequirePermission("khatabook:entry:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Reason string `json:"reason"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		rev, err := svc.ReverseEntry(r.Context(), r.PathValue("entryID"), "", body.Reason)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(rev)
	}))))

	// Internal endpoints for sales-service Saga & returns
	mux.Handle("POST /internal/v1/khatabook/entries", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.PostEntryInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		entry, err := svc.PostEntry(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(entry)
	})))

	mux.Handle("POST /internal/v1/khatabook/reversals/by-txn", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			OriginalTxnID string `json:"original_txn_id"`
			ReversalTxnID string `json:"reversal_txn_id"`
			Reason        string `json:"reason"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		rev, err := svc.ReverseByTxn(r.Context(), body.OriginalTxnID, body.ReversalTxnID, body.Reason)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rev)
	})))
}
