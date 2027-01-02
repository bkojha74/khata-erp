package httpadapter

import (
	"encoding/json"
	"net/http"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/tenant-service/internal/application"
	"github.com/khata-erp/backend/services/tenant-service/internal/domain"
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
		_, _ = w.Write([]byte(`{"status":"ok","service":"tenant-service"}`))
	})
	telemetry.RegisterProbeRoutes(mux, "tenant-service", nil)

	// Public login-time workspace resolver by tenant_code or custom domain
	mux.HandleFunc("GET /internal/v1/tenants/resolve", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		t, err := svc.Resolve(r.Context(), q.Get("code"), q.Get("domain"))
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"tenant not found"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(t)
	})

	// Internal storefront discovery endpoint (called by gateway-bff)
	mux.HandleFunc("GET /internal/v1/marketplace/shops", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		shops, err := svc.ListMarketplaceShops(r.Context(), q.Get("postal_code"), q.Get("q"))
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"shops": shops})
	})

	mux.Handle("POST /internal/v1/tenants", withCtx(auth.RequirePlatformRole("SOFTWARE_MANAGER", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req application.OnboardInput
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		t, err := svc.OnboardClient(r.Context(), req)
		if err != nil {
			http.Error(w, `{"code":"FORBIDDEN","message":"`+err.Error()+`"}`, http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(t)
	}))))

	mux.Handle("GET /internal/v1/tenants", withCtx(auth.RequirePlatformRole("SOFTWARE_MANAGER", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenants, err := svc.ListAll(r.Context())
		if err != nil {
			http.Error(w, `{"code":"FORBIDDEN","message":"`+err.Error()+`"}`, http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"tenants": tenants})
	}))))

	mux.Handle("PATCH /internal/v1/tenants/{tenantID}/status", withCtx(auth.RequirePlatformRole("SOFTWARE_MANAGER", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid := r.PathValue("tenantID")
		var body struct {
			Status domain.TenantStatus `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		t, err := svc.UpdateStatus(r.Context(), tid, body.Status)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(t)
	}))))

	mux.Handle("PATCH /internal/v1/tenants/{tenantID}/plan", withCtx(auth.RequirePlatformRole("SOFTWARE_MANAGER", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid := r.PathValue("tenantID")
		var body application.UpdatePlanInput
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		t, err := svc.UpdateTenantPlan(r.Context(), tid, body)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(t)
	}))))

	mux.Handle("GET /internal/v1/platform/config", withCtx(auth.RequirePlatformRole("SOFTWARE_MANAGER", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg, err := svc.GetPlatformConfig(r.Context())
		if err != nil {
			http.Error(w, `{"code":"FORBIDDEN","message":"`+err.Error()+`"}`, http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cfg)
	}))))

	mux.Handle("PUT /internal/v1/platform/config", withCtx(auth.RequirePlatformRole("SOFTWARE_MANAGER", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body application.UpdatePlatformConfigInput
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		cfg, err := svc.UpdatePlatformConfig(r.Context(), body)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cfg)
	}))))

	mux.Handle("GET /api/v1/tenant/branding", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, _ := tenant.FromContext(r.Context())
		tid, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED"}`, http.StatusUnauthorized)
			return
		}
		t, err := svc.GetByID(r.Context(), tid)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		if !sc.HasPermission("tenant:admin:manage") && sc.PlatformRole != "SOFTWARE_MANAGER" {
			t.TaxProfile.GSTIN = ""
			t.Plan = domain.PlanQuota{}
			t.Settings = domain.Settings{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(t)
	})))

	mux.Handle("PUT /api/v1/tenant/branding", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED"}`, http.StatusUnauthorized)
			return
		}
		var body struct {
			domain.Branding
			CompanyName string `json:"company_name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		t, err := svc.Rebrand(r.Context(), tid, body.Branding, body.CompanyName)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(t)
	}))))

	mux.Handle("PATCH /api/v1/tenant/settings", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED"}`, http.StatusUnauthorized)
			return
		}
		var body struct {
			TaxProfile domain.TaxProfile `json:"tax_profile"`
			Settings   domain.Settings   `json:"settings"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		t, err := svc.UpdateSettings(r.Context(), tid, body.TaxProfile, body.Settings)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(t)
	}))))

	mux.Handle("GET /api/v1/tenant/branches", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, _ := tenant.FromContext(r.Context())
		tid, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED"}`, http.StatusUnauthorized)
			return
		}
		list, err := svc.ListBranches(r.Context(), tid)
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		if !sc.HasPermission("tenant:admin:manage") && sc.PlatformRole != "SOFTWARE_MANAGER" {
			for i := range list {
				list[i].ManagerEmail = ""
				list[i].ManagerUserID = ""
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"branches": list})
	})))

	mux.Handle("POST /api/v1/tenant/branches", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED"}`, http.StatusUnauthorized)
			return
		}
		var in application.CreateBranchInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		b, err := svc.CreateBranch(r.Context(), tid, in)
		if err != nil {
			http.Error(w, `{"code":"CONFLICT","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(b)
	}))))

	mux.Handle("PATCH /api/v1/tenant/branches/{branchID}", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED"}`, http.StatusUnauthorized)
			return
		}
		branchID := r.PathValue("branchID")
		var in application.UpdateBranchManagerInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		b, err := svc.UpdateBranchManager(r.Context(), tid, branchID, in)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(b)
	}))))

	mux.Handle("GET /internal/v1/tenants/active", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED"}`, http.StatusUnauthorized)
			return
		}
		t, err := svc.GetByID(r.Context(), tid)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(t)
	})))

	mux.Handle("POST /internal/v1/tenants/quota/check", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tid, err := tenant.MustTenantID(r.Context())
		if err != nil {
			http.Error(w, `{"code":"UNAUTHORIZED"}`, http.StatusUnauthorized)
			return
		}
		var body struct {
			Resource     string `json:"resource"`
			CurrentCount int    `json:"current_count"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		if err := svc.CheckQuota(r.Context(), tid, body.Resource, body.CurrentCount); err != nil {
			http.Error(w, `{"code":"QUOTA_EXCEEDED","message":"`+err.Error()+`"}`, http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))
}
