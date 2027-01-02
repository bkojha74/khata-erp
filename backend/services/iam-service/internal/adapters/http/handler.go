package httpadapter

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/iam-service/internal/application"
	"github.com/khata-erp/backend/services/iam-service/internal/domain"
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
		_, _ = w.Write([]byte(`{"status":"ok","service":"iam-service"}`))
	})
	telemetry.RegisterProbeRoutes(mux, "iam-service", nil)
	mux.HandleFunc("GET /internal/v1/roles/templates", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(domain.BuiltInRoles)
	})

	mux.HandleFunc("POST /api/v1/auth/register", func(w http.ResponseWriter, r *http.Request) {
		var in application.RegisterUserInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		in.PlatformRole = "NONE"
		u, err := svc.RegisterUser(r.Context(), in)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusConflict, "CONFLICT", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(u)
	})

	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		var in application.LoginInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		res, err := svc.Login(r.Context(), in)
		if err != nil {
			if errors.Is(err, application.ErrAccountLocked) {
				httpx.WriteJSONError(w, http.StatusTooManyRequests, "ACCOUNT_LOCKED", err.Error())
				return
			}
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.HandleFunc("POST /api/v1/auth/refresh", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RefreshToken string `json:"refresh_token"`
			DeviceID     string `json:"device_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		res, err := svc.Refresh(r.Context(), body.RefreshToken, body.DeviceID)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})

	mux.Handle("POST /api/v1/auth/logout", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, _ := tenant.FromContext(r.Context())
		var body struct {
			RefreshToken string `json:"refresh_token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if err := svc.Logout(r.Context(), sc.ActorID, body.RefreshToken); err != nil {
			httpx.WriteJSONError(w, http.StatusBadRequest, "BAD_REQUEST", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))

	mux.Handle("POST /api/v1/auth/switch-workspace", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, _ := tenant.FromContext(r.Context())
		var body struct {
			TargetTenantID string `json:"target_tenant_id"`
			DeviceID       string `json:"device_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		res, err := svc.SwitchWorkspace(r.Context(), sc.ActorID, body.TargetTenantID, body.DeviceID)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusForbidden, "FORBIDDEN", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})))

	mux.Handle("POST /api/v1/auth/mfa/enroll", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, _ := tenant.FromContext(r.Context())
		if sc.RoleName == "SUPPORT_IMPERSONATOR" || sc.ImpersonatorID != "" {
			httpx.WriteJSONError(w, http.StatusForbidden, "FORBIDDEN", "support sessions cannot modify MFA")
			return
		}
		sec, uri, err := svc.EnrollMFA(r.Context(), sc.ActorID)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusNotFound, "NOT_FOUND", "user not found")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"secret": sec, "otpauth_uri": uri})
	})))

	mux.Handle("POST /api/v1/auth/mfa/verify", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, _ := tenant.FromContext(r.Context())
		if sc.RoleName == "SUPPORT_IMPERSONATOR" || sc.ImpersonatorID != "" {
			httpx.WriteJSONError(w, http.StatusForbidden, "FORBIDDEN", "support sessions cannot modify MFA")
			return
		}
		var body struct {
			Code string `json:"code"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		if err := svc.VerifyAndEnableMFA(r.Context(), sc.ActorID, body.Code); err != nil {
			httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})))

	mux.Handle("POST /api/v1/iam/members", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sc, _ := tenant.FromContext(r.Context())
		var in application.AddMemberInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		if sc.PlatformRole != "SOFTWARE_MANAGER" {
			in.TenantID = sc.TenantID
		} else if in.TenantID == "" {
			in.TenantID = sc.TenantID
		}
		if in.TenantCode == "" && in.TenantID == sc.TenantID {
			in.TenantCode = sc.TenantCode
		}
		m, err := svc.AddMembership(r.Context(), in)
		if err != nil {
			writeIAMActionError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(m)
	}))))

	mux.Handle("POST /api/v1/iam/users/{userID}/revoke", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := svc.RevokeUserSessions(r.Context(), r.PathValue("userID")); err != nil {
			http.Error(w, `{"code":"NOT_FOUND"}`, http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))))

	mux.Handle("GET /api/v1/iam/roles", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		roles, err := svc.ListRoles(r.Context())
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"roles": roles})
	}))))

	mux.Handle("POST /api/v1/iam/roles", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name        string   `json:"name"`
			Permissions []string `json:"permissions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		role, err := svc.CreateCustomRole(r.Context(), body.Name, body.Permissions)
		if err != nil {
			writeIAMActionError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(role)
	}))))

	mux.Handle("POST /api/v1/iam/support-consent", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Reason     string `json:"reason"`
			TTLMinutes int    `json:"ttl_minutes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		c, err := svc.GrantSupportConsent(r.Context(), body.Reason, body.TTLMinutes)
		if err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(c)
	}))))

	mux.Handle("GET /api/v1/iam/members", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list, err := svc.ListMembers(r.Context())
		if err != nil {
			http.Error(w, `{"code":"INTERNAL_ERROR"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"members": list})
	}))))

	mux.Handle("PATCH /api/v1/iam/members/{userID}/status", withCtx(auth.RequirePermission("tenant:admin:manage", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Status string `json:"status"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		m, err := svc.SetMemberStatus(r.Context(), r.PathValue("userID"), body.Status)
		if err != nil {
			writeIAMActionError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m)
	}))))

	mux.Handle("POST /internal/v1/iam/users/{userID}/customer-session", withCtx(auth.RequirePlatformRole("SOFTWARE_MANAGER", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name       string `json:"name,omitempty"`
			PostalCode string `json:"postal_code,omitempty"`
			City       string `json:"city,omitempty"`
			Address    string `json:"address,omitempty"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		res, err := svc.EnableCustomerSession(r.Context(), r.PathValue("userID"), body.Name, body.PostalCode, body.City, body.Address)
		if err != nil {
			http.Error(w, `{"code":"NOT_FOUND","message":"`+err.Error()+`"}`, http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	}))))

	mux.Handle("GET /internal/v1/iam/users/{userID}/phone-status", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetUID := r.PathValue("userID")
		sc, err := tenant.FromContext(r.Context())
		if err != nil || (sc.ActorID != targetUID && sc.PlatformRole != "SOFTWARE_MANAGER" && !sc.HasPermission("tenant:admin:manage")) {
			http.Error(w, `{"code":"FORBIDDEN","message":"cannot inspect another user's phone status"}`, http.StatusForbidden)
			return
		}
		if sc.ActorID != targetUID && sc.PlatformRole != "SOFTWARE_MANAGER" {
			members, _ := svc.ListMembers(r.Context())
			belongs := false
			for _, em := range members {
				if em.UserID == targetUID {
					belongs = true
					break
				}
			}
			if !belongs {
				httpx.WriteJSONError(w, http.StatusForbidden, "FORBIDDEN", "user does not belong to current tenant")
				return
			}
		}
		phone := r.URL.Query().Get("phone")
		verified, phones, err := svc.IsUserPhoneVerified(r.Context(), targetUID, phone)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"verified":        verified,
			"verified_phones": phones,
		})
	})))

	mux.Handle("POST /internal/v1/iam/users/{userID}/verify-phone", withCtx(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetUID := r.PathValue("userID")
		sc, err := tenant.FromContext(r.Context())
		if err != nil || (sc.ActorID != targetUID && sc.PlatformRole != "SOFTWARE_MANAGER" && !sc.HasPermission("tenant:admin:manage")) {
			http.Error(w, `{"code":"FORBIDDEN","message":"cannot modify another user's verified phone"}`, http.StatusForbidden)
			return
		}
		if sc.ActorID != targetUID && sc.PlatformRole != "SOFTWARE_MANAGER" {
			members, _ := svc.ListMembers(r.Context())
			belongs := false
			for _, em := range members {
				if em.UserID == targetUID {
					belongs = true
					break
				}
			}
			if !belongs {
				httpx.WriteJSONError(w, http.StatusForbidden, "FORBIDDEN", "user does not belong to current tenant")
				return
			}
		}
		var body struct {
			Phone string `json:"phone"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		u, err := svc.MarkUserPhoneVerified(r.Context(), targetUID, body.Phone)
		if err != nil {
			writeIAMActionError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"verified":        true,
			"verified_phones": u.VerifiedPhones,
		})
	})))

	mux.Handle("POST /api/v1/iam/support-sessions", withCtx(auth.RequirePlatformRole("SOFTWARE_MANAGER", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ConsentID string `json:"consent_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ConsentID == "" {
			http.Error(w, `{"code":"BAD_REQUEST"}`, http.StatusBadRequest)
			return
		}
		tok, err := svc.AssumeSupportSession(r.Context(), body.ConsentID)
		if err != nil {
			httpx.WriteJSONError(w, http.StatusForbidden, "FORBIDDEN", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"support_access_token": tok})
	}))))
}

func writeIAMActionError(w http.ResponseWriter, err error) {
	statusCode := http.StatusBadRequest
	errCode := "BAD_REQUEST"
	if errors.Is(err, application.ErrTenantAdminRestricted) {
		statusCode = http.StatusForbidden
		errCode = "FORBIDDEN"
	}
	httpx.WriteJSONError(w, statusCode, errCode, err.Error())
}
