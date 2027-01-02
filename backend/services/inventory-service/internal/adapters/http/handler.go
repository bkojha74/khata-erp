package httpadapter

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/inventory-service/internal/application"
	"github.com/khata-erp/backend/services/inventory-service/internal/domain"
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
		_, _ = w.Write([]byte(`{"status":"ok","service":"inventory-service"}`))
	})
	telemetry.RegisterProbeRoutes(mux, "inventory-service", nil)

	mux.Handle("GET /api/v1/inventory/items", withCtx(auth.RequirePermission("inventory:item:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		allBranches := q.Get("all_branches") == "true" || q.Get("all_branches") == "1"
		items, err := svc.SearchItems(r.Context(), q.Get("q"), q.Get("barcode"), allBranches)
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		page, nextCursor := db.SlicePage(items, db.ParsePageParams(q.Get("limit"), q.Get("cursor")), func(it domain.Item) string {
			return it.ItemID
		})
		resp := map[string]any{"items": page}
		if nextCursor != "" {
			resp["next_cursor"] = nextCursor
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))))

	mux.Handle("PATCH /api/v1/inventory/items/{itemID}", withCtx(auth.RequirePermission("inventory:item:update", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.UpdateItemInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		it, err := svc.UpdateItem(r.Context(), r.PathValue("itemID"), in)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(it)
	}))))

	mux.Handle("POST /api/v1/inventory/items", withCtx(auth.RequirePermission("inventory:item:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.CreateItemInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		it, err := svc.CreateItem(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(it)
	}))))

	mux.Handle("GET /api/v1/inventory/low-stock", withCtx(auth.RequirePermission("inventory:item:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items, err := svc.LowStockItems(r.Context())
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}))))

	mux.Handle("POST /api/v1/inventory/adjustments", withIdem(auth.RequirePermission("inventory:stock:adjust", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.AdjustStockInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		mov, err := svc.AdjustStock(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(mov)
	}))))

	mux.Handle("GET /api/v1/inventory/movements", withCtx(auth.RequirePermission("inventory:item:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		movs, err := svc.ListMovements(r.Context(), q.Get("item_id"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		page, nextCursor := db.SlicePage(movs, db.ParsePageParams(q.Get("limit"), q.Get("cursor")), func(m domain.StockMovement) string {
			return m.MovementID
		})
		resp := map[string]any{"movements": page}
		if nextCursor != "" {
			resp["next_cursor"] = nextCursor
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))))

	mux.Handle("GET /api/v1/inventory/transfers", withCtx(auth.RequirePermission("inventory:item:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		allBranches := q.Get("all_branches") == "true" || q.Get("all_branches") == "1"
		list, err := svc.ListStockTransfers(r.Context(), q.Get("status"), allBranches)
		if err != nil {
			if errors.Is(err, tenant.ErrCrossBranchAccess) {
				httpx.WriteJSONError(w, http.StatusForbidden, "FORBIDDEN", err.Error())
				return
			}
			httpx.WriteJSONError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		page, nextCursor := db.SlicePage(list, db.ParsePageParams(q.Get("limit"), q.Get("cursor")), func(tr domain.StockTransfer) string {
			return tr.TransferID
		})
		resp := map[string]any{"transfers": page}
		if nextCursor != "" {
			resp["next_cursor"] = nextCursor
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))))

	mux.Handle("POST /api/v1/inventory/transfers", withIdem(auth.RequireAnyPermission([]string{"inventory:stock:adjust", "inventory:stock:in"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.CreateTransferInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			httpx.WriteJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid json")
			return
		}
		tr, err := svc.CreateStockTransfer(r.Context(), in)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusConflict, "TRANSFER_ERROR", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(tr)
	}))))

	mux.Handle("POST /api/v1/inventory/transfers/{transferID}/receive", withIdem(auth.RequireAnyPermission([]string{"inventory:stock:in", "inventory:stock:adjust"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tr, err := svc.ReceiveStockTransfer(r.Context(), r.PathValue("transferID"))
		if err != nil {
			httpx.WriteJSONError(w, http.StatusConflict, "TRANSFER_ERROR", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tr)
	}))))

	mux.Handle("POST /api/v1/inventory/transfers/{transferID}/cancel", withIdem(auth.RequirePermission("inventory:stock:adjust", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Reason string `json:"reason,omitempty"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		tr, err := svc.CancelStockTransfer(r.Context(), r.PathValue("transferID"), body.Reason)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusConflict, "TRANSFER_ERROR", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(tr)
	}))))

	mux.Handle("POST /api/v1/suppliers", withCtx(auth.RequirePermission("inventory:supplier:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.CreateSupplierInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		sup, err := svc.CreateSupplier(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(sup)
	}))))

	mux.Handle("GET /api/v1/suppliers", withCtx(auth.RequirePermission("inventory:item:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sups, err := svc.ListSuppliers(r.Context())
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"suppliers": sups})
	}))))

	mux.Handle("POST /api/v1/suppliers/{supplierID}/payments", withIdem(auth.RequirePermission("inventory:supplier:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.SupplierPaymentInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		sup, pay, err := svc.RecordSupplierPayment(r.Context(), r.PathValue("supplierID"), in)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"supplier": sup, "payment": pay})
	}))))

	mux.Handle("GET /api/v1/purchases", withCtx(auth.RequirePermission("inventory:item:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var bills []domain.PurchaseBill
		var err error
		if q.Get("all_branches") == "true" {
			bills, err = svc.ListPurchaseBillsAllBranches(r.Context(), q.Get("business_date"))
		} else {
			bills, err = svc.ListPurchaseBills(r.Context(), q.Get("business_date"))
		}
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		page, nextCursor := db.SlicePage(bills, db.ParsePageParams(q.Get("limit"), q.Get("cursor")), func(b domain.PurchaseBill) string {
			return b.PurchaseID
		})
		resp := map[string]any{"purchases": page}
		if nextCursor != "" {
			resp["next_cursor"] = nextCursor
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))))

	mux.Handle("POST /api/v1/purchases", withIdem(auth.RequirePermission("inventory:purchase:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.RecordPurchaseInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		bill, err := svc.RecordPurchaseBill(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(bill)
	}))))

	// Internal Saga Endpoints for sales-service
	mux.Handle("POST /internal/v1/inventory/reservations", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.ReserveStockInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		res, err := svc.ReserveStock(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(res)
	})))

	mux.Handle("POST /internal/v1/inventory/reservations/{txnID}/confirm", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res, err := svc.ConfirmReservation(r.Context(), r.PathValue("txnID"))
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})))

	mux.Handle("POST /internal/v1/inventory/reservations/{txnID}/release", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		res, err := svc.ReleaseReservation(r.Context(), r.PathValue("txnID"))
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})))

	mux.Handle("POST /internal/v1/inventory/returns/restore", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			TxnID string                          `json:"txn_id"`
			Lines []application.ReturnRestoreLine `json:"lines"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		if err := svc.RestoreReturnStock(r.Context(), body.TxnID, body.Lines); err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))
}
