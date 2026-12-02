package httpadapter

import (
	"encoding/json"
	"net/http"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/inventory-service/internal/application"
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
		_, _ = w.Write([]byte(`{"status":"ok","service":"inventory-service"}`))
	})

	mux.Handle("GET /api/v1/inventory/items", withCtx(auth.RequirePermission("inventory:item:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		items, err := svc.ListItems(r.Context())
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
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

	mux.Handle("POST /api/v1/inventory/adjustments", withCtx(auth.RequirePermission("inventory:stock:adjust", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		movs, err := svc.ListMovements(r.Context(), r.URL.Query().Get("item_id"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"movements": movs})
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

	mux.Handle("POST /api/v1/purchases", withCtx(auth.RequirePermission("inventory:purchase:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
