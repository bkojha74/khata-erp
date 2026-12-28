package httpadapter

import (
	"encoding/json"
	"net/http"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/idempotency"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/sales-service/internal/application"
	"github.com/khata-erp/backend/services/sales-service/internal/domain"
)

func RegisterRoutes(mux *http.ServeMux, svc *application.Service, tm *auth.TokenManager, idemStore idempotency.Store) {
	RegisterRoutesWithSecret(mux, svc, tm, idemStore, nil)
}

func RegisterRoutesWithSecret(mux *http.ServeMux, svc *application.Service, tm *auth.TokenManager, idemStore idempotency.Store, internalSecret []byte) {
	withCtx := func(next http.Handler) http.Handler {
		return auth.InternalContextMiddlewareWithSigning(tm, internalSecret, next)
	}

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","service":"sales-service"}`))
	})
	telemetry.RegisterProbeRoutes(mux, "sales-service", nil)

	createSale := withCtx(idempotency.Middleware(idemStore, auth.RequirePermission("sales:invoice:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.CreateSaleInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		if idempotency.IsOfflineOrigin(r) {
			in.OfflineOrigin = true
		}
		if in.IdempotencyKey == "" {
			in.IdempotencyKey = r.Header.Get(idempotency.HeaderKey)
		}
		inv, err := svc.CreateSale(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(inv)
	}))))
	mux.Handle("POST /api/v1/sales", createSale)

	mux.Handle("GET /api/v1/sales", withCtx(auth.RequirePermission("sales:invoice:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		invs, err := svc.ListInvoices(r.Context(), q.Get("business_date"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		page, nextCursor := db.SlicePage(invs, db.ParsePageParams(q.Get("limit"), q.Get("cursor")), func(inv domain.Invoice) string {
			return inv.InvoiceID
		})
		resp := map[string]any{"invoices": page}
		if nextCursor != "" {
			resp["next_cursor"] = nextCursor
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))))

	mux.Handle("GET /api/v1/sales/{invoiceID}", withCtx(auth.RequirePermission("sales:invoice:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inv, err := svc.GetInvoice(r.Context(), r.PathValue("invoiceID"))
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(inv)
	}))))

	mux.Handle("POST /api/v1/sales/returns", withCtx(idempotency.Middleware(idemStore, auth.RequirePermission("sales:return:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.ReturnSaleInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		ret, err := svc.ReturnOrVoidSale(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(ret)
	})))))

	mux.Handle("GET /api/v1/sales/shifts", withCtx(auth.RequirePermission("sales:shift:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		list, err := svc.ListShifts(r.Context(), q.Get("status"), q.Get("scope") == "all")
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		page, nextCursor := db.SlicePage(list, db.ParsePageParams(q.Get("limit"), q.Get("cursor")), func(sh domain.CashShift) string {
			return sh.ShiftID
		})
		resp := map[string]any{"shifts": page}
		if nextCursor != "" {
			resp["next_cursor"] = nextCursor
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))))

	mux.Handle("POST /api/v1/sales/shifts/open", withCtx(auth.RequirePermission("sales:shift:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			OpeningFloatPaise int64 `json:"opening_float_paise"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sh, err := svc.OpenShift(r.Context(), body.OpeningFloatPaise)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(sh)
	}))))

	mux.Handle("POST /api/v1/sales/shifts/{shiftID}/close", withCtx(auth.RequirePermission("sales:shift:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			CountedCashPaise int64 `json:"counted_cash_paise"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sh, err := svc.CloseShift(r.Context(), r.PathValue("shiftID"), body.CountedCashPaise)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(sh)
	}))))

	mux.Handle("POST /internal/v1/sales/shifts/cash-adjustment", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.ShiftCashAdjustmentInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		sh, updated, err := svc.ApplyShiftCashAdjustment(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"updated": updated, "shift": sh})
	})))

	mux.Handle("GET /api/v1/sales/offline-conflicts", withCtx(auth.RequirePermission("offline:conflict:resolve", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.ListOfflineConflicts(r.Context())
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"conflicts": list})
	}))))

	mux.Handle("POST /api/v1/sales/offline-conflicts/{conflictID}/resolve", withCtx(auth.RequirePermission("offline:conflict:resolve", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Note string `json:"note"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		c, err := svc.ResolveOfflineConflict(r.Context(), r.PathValue("conflictID"), body.Note)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(c)
	}))))

	// Shop owner / cashier online order management routes
	mux.Handle("GET /api/v1/orders", withCtx(auth.RequirePermission("sales:invoice:read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.ListTenantOrders(r.Context())
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"orders": list})
	}))))

	mux.Handle("POST /api/v1/orders/{orderID}/status", withCtx(auth.RequirePermission("sales:invoice:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.UpdateOrderStatusInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		ord, err := svc.UpdateCustomerOrderStatus(r.Context(), r.PathValue("orderID"), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ord)
	}))))

	mux.Handle("POST /api/v1/orders/{orderID}/invoice", withCtx(auth.RequirePermission("sales:invoice:create", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.InvoiceOrderInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		ord, inv, err := svc.InvoiceCustomerOrder(r.Context(), r.PathValue("orderID"), in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"order": ord, "invoice": inv})
	}))))

	// Internal marketplace customer order endpoints (called by gateway-bff after verifying customer session)
	mux.Handle("POST /internal/v1/orders", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in application.CreateOrderInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		ord, err := svc.CreateCustomerOrder(r.Context(), in)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(ord)
	})))

	mux.Handle("GET /internal/v1/orders/my", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uid := r.URL.Query().Get("user_id")
		if uid == "" {
			http.Error(w, `{"code":"BAD_REQUEST","message":"user_id is required"}`, http.StatusBadRequest)
			return
		}
		sc, err := tenant.FromContext(r.Context())
		if err != nil || (sc.ActorID != uid && sc.PlatformRole != "SOFTWARE_MANAGER" && sc.RoleName != "SYSTEM") {
			http.Error(w, `{"code":"FORBIDDEN","message":"cannot read orders belonging to another user"}`, http.StatusForbidden)
			return
		}
		list, err := svc.ListCustomerOrders(r.Context(), uid)
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"orders": list})
	})))

	mux.Handle("GET /internal/v1/orders/{orderID}", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ord, err := svc.GetCustomerOrderByID(r.Context(), r.PathValue("orderID"))
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ord)
	})))

	mux.Handle("POST /internal/v1/orders/{orderID}/payment", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body application.UpdateOrderPaymentInput
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		ord, err := svc.UpdateCustomerOrderPayment(r.Context(), r.PathValue("orderID"), body)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ord)
	})))
}
