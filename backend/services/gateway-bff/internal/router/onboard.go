package router

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
)

type registerReq struct {
	Name        string `json:"name,omitempty"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Password    string `json:"password"`
	PostalCode  string `json:"postal_code,omitempty"`
	City        string `json:"city,omitempty"`
	Address     string `json:"address,omitempty"`
	AccountType string `json:"account_type,omitempty"`
	TenantCode  string `json:"tenant_code,omitempty"`
}

type setupWorkspaceReq struct {
	Action       string `json:"action"` // join | onboard | customer
	TenantCode   string `json:"tenant_code,omitempty"`
	CompanyName  string `json:"company_name,omitempty"`
	Name         string `json:"name,omitempty"`
	StateCode    string `json:"state_code,omitempty"`
	PostalCode   string `json:"postal_code,omitempty"`
	ZipCode      string `json:"zip_code,omitempty"`
	City         string `json:"city,omitempty"`
	Address      string `json:"address,omitempty"`
	GSTIN        string `json:"gstin,omitempty"`
	GSTRegime    string `json:"gst_regime,omitempty"`
	ShopImageURL string `json:"shop_image_url,omitempty"`
}

type onboardReq struct {
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Password     string `json:"password"`
	CompanyName  string `json:"company_name"`
	StateCode    string `json:"state_code"`
	PostalCode   string `json:"postal_code,omitempty"`
	ZipCode      string `json:"zip_code,omitempty"`
	City         string `json:"city,omitempty"`
	GSTIN        string `json:"gstin,omitempty"`
	GSTRegime    string `json:"gst_regime,omitempty"`
	Domain       string `json:"custom_domain,omitempty"`
	ShopImageURL string `json:"shop_image_url,omitempty"`
	DeviceID     string `json:"device_id,omitempty"`
}

type tenantSummary struct {
	TenantID    string `json:"tenant_id"`
	TenantCode  string `json:"tenant_code"`
	CompanyName string `json:"company_name"`
}

func callServiceJSON(ctx context.Context, client *http.Client, method, targetURL string, payload any, sc *tenant.SecurityContext, internalSecret []byte) (int, []byte, error) {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if sc != nil {
		auth.InjectSignedSecurityHeaders(req.Header, *sc, internalSecret)
	}
	if tc, ok := telemetry.TraceFromContext(ctx); ok && tc.TraceID != "" {
		req.Header.Set(telemetry.TraceparentHeader, "00-"+tc.TraceID+"-"+tc.SpanID+"-01")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

func linkTenantMember(ctx context.Context, client *http.Client, cfg Config, userID string, ten tenantSummary, roleName, status string) (int, []byte, error) {
	iamBase := strings.TrimRight(cfg.IAMURL, "/")
	sc := tenant.SecurityContext{
		TenantID:     ten.TenantID,
		TenantCode:   ten.TenantCode,
		ActorID:      userID,
		PlatformRole: "SOFTWARE_MANAGER",
		RoleName:     "SOFTWARE_MANAGER",
		Permissions:  map[string]struct{}{"*": {}},
	}
	return callServiceJSON(ctx, client, http.MethodPost, iamBase+"/api/v1/iam/members", map[string]any{
		"user_id":      userID,
		"company_name": ten.CompanyName,
		"role_name":    roleName,
		"status":       status,
		"branch_ids":   []string{"*"},
	}, &sc, cfg.InternalSecret)
}

func provisionTenantWorkspace(ctx context.Context, client *http.Client, cfg Config, actorID, company, stateCode, postalCode, city, gstin, gstRegime, domain, shopImageURL string) (tenantSummary, int, []byte, error) {
	tenBase := strings.TrimRight(cfg.TenantURL, "/")
	mgrCtx := tenant.SecurityContext{
		TenantID:     "platform",
		ActorID:      actorID,
		PlatformRole: "SOFTWARE_MANAGER",
		RoleName:     "SOFTWARE_MANAGER",
		Permissions:  map[string]struct{}{"*": {}},
	}
	code, tenBody, err := callServiceJSON(ctx, client, http.MethodPost, tenBase+"/internal/v1/tenants", map[string]any{
		"platform_role":  "SOFTWARE_MANAGER",
		"company_name":   company,
		"state_code":     stateCode,
		"postal_code":    postalCode,
		"city":           city,
		"gstin":          gstin,
		"gst_regime":     gstRegime,
		"custom_domain":  domain,
		"shop_image_url": strings.TrimSpace(shopImageURL),
	}, &mgrCtx, cfg.InternalSecret)
	var out tenantSummary
	if err == nil && code < 300 {
		_ = json.Unmarshal(tenBody, &out)
	}
	return out, code, tenBody, err
}

func handleRegisterUser(cfg Config) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		var in registerReq
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"invalid json"}`, http.StatusBadRequest)
			return
		}
		in.Email = strings.TrimSpace(in.Email)
		in.Phone = strings.TrimSpace(in.Phone)
		in.TenantCode = strings.TrimSpace(in.TenantCode)
		if in.Email == "" || in.Phone == "" || len(in.Password) < 6 {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"email, phone, and password (6+ chars) are required"}`, http.StatusBadRequest)
			return
		}

		tenBase := strings.TrimRight(cfg.TenantURL, "/")
		var resolvedTenant tenantSummary
		if in.TenantCode != "" {
			code, tenBody, err := callServiceJSON(
				r.Context(),
				client,
				http.MethodGet,
				tenBase+"/internal/v1/tenants/resolve?code="+url.QueryEscape(in.TenantCode),
				nil,
				nil,
				cfg.InternalSecret,
			)
			if err != nil || code >= 300 {
				forwardError(w, code, tenBody, err)
				return
			}
			_ = json.Unmarshal(tenBody, &resolvedTenant)
		}

		iamBase := strings.TrimRight(cfg.IAMURL, "/")
		acctType := strings.ToUpper(strings.TrimSpace(in.AccountType))
		code, regBody, err := callServiceJSON(r.Context(), client, http.MethodPost, iamBase+"/api/v1/auth/register", map[string]any{
			"name":         strings.TrimSpace(in.Name),
			"email":        in.Email,
			"phone":        in.Phone,
			"password":     in.Password,
			"postal_code":  strings.TrimSpace(in.PostalCode),
			"city":         strings.TrimSpace(in.City),
			"address":      strings.TrimSpace(in.Address),
			"account_type": acctType,
		}, nil, cfg.InternalSecret)
		if err != nil || code >= 300 {
			forwardError(w, code, regBody, err)
			return
		}

		var out map[string]any
		_ = json.Unmarshal(regBody, &out)
		if out == nil {
			out = map[string]any{}
		}
		uid, _ := out["user_id"].(string)

		if acctType == "CUSTOMER" && in.TenantCode == "" {
			lCode, loginBody, lErr := callServiceJSON(r.Context(), client, http.MethodPost, iamBase+"/api/v1/auth/login", map[string]any{
				"identifier": in.Email,
				"password":   in.Password,
				"device_id":  "web-shop",
			}, nil, cfg.InternalSecret)
			if lErr == nil && lCode < 300 {
				var sess map[string]any
				_ = json.Unmarshal(loginBody, &sess)
				for k, v := range sess {
					out[k] = v
				}
			}
		}

		if resolvedTenant.TenantID != "" && uid != "" {
			mCode, memBody, mErr := linkTenantMember(r.Context(), client, cfg, uid, resolvedTenant, "CASHIER", "PENDING")
			if mErr != nil || mCode >= 300 {
				forwardError(w, mCode, memBody, mErr)
				return
			}
			out["tenant_code"] = resolvedTenant.TenantCode
			out["membership_status"] = "PENDING"
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(out)
	}
}

func handleSetupWorkspace(cfg Config, tm *auth.TokenManager) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		rawAuth := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(strings.ToLower(rawAuth), "bearer ") {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"setup token required"}`, http.StatusUnauthorized)
			return
		}
		claims, err := tm.Verify(strings.TrimSpace(rawAuth[7:]))
		if err != nil || claims.TenantID != "setup" || claims.RoleName != "PENDING_SETUP" || claims.Subject == "" {
			http.Error(w, `{"code":"UNAUTHORIZED","message":"invalid or expired workspace setup token"}`, http.StatusUnauthorized)
			return
		}
		setupUsedKey := fmt.Sprintf("setup_used:%s:%d", claims.Subject, claims.IssuedAt)
		if cfg.CacheStore != nil {
			if existing, gErr := cfg.CacheStore.Get(r.Context(), setupUsedKey); gErr == nil && len(existing) > 0 {
				httpx.WriteJSONError(w, http.StatusUnauthorized, "UNAUTHORIZED", "workspace setup token already used")
				return
			}
		}

		var in setupWorkspaceReq
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"invalid json"}`, http.StatusBadRequest)
			return
		}

		tenBase := strings.TrimRight(cfg.TenantURL, "/")
		action := strings.ToLower(strings.TrimSpace(in.Action))

		if action == "join" {
			tCode := strings.TrimSpace(in.TenantCode)
			if tCode == "" {
				http.Error(w, `{"code":"VALIDATION_ERROR","message":"tenant_code is required to join a workspace"}`, http.StatusBadRequest)
				return
			}
			code, tenBody, err := callServiceJSON(r.Context(), client, http.MethodGet, tenBase+"/internal/v1/tenants/resolve?code="+url.QueryEscape(tCode), nil, nil, cfg.InternalSecret)
			if err != nil || code >= 300 {
				forwardError(w, code, tenBody, err)
				return
			}
			var resolved tenantSummary
			_ = json.Unmarshal(tenBody, &resolved)

			mCode, memBody, mErr := linkTenantMember(r.Context(), client, cfg, claims.Subject, resolved, "CASHIER", "PENDING")
			if mErr != nil || mCode >= 300 {
				forwardError(w, mCode, memBody, mErr)
				return
			}
			if cfg.CacheStore != nil {
				_ = cfg.CacheStore.Set(r.Context(), setupUsedKey, []byte("1"), 15*time.Minute)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"membership_status": "PENDING",
				"tenant_id":         resolved.TenantID,
				"tenant_code":       resolved.TenantCode,
				"company_name":      resolved.CompanyName,
			})
			return
		}

		if action == "onboard" {
			company := strings.TrimSpace(in.CompanyName)
			if company == "" {
				http.Error(w, `{"code":"VALIDATION_ERROR","message":"company_name is required"}`, http.StatusBadRequest)
				return
			}
			state := strings.TrimSpace(in.StateCode)
			if state == "" {
				state = "27"
			}
			postal := strings.TrimSpace(in.PostalCode)
			if postal == "" {
				postal = strings.TrimSpace(in.ZipCode)
			}
			created, code, tenBody, err := provisionTenantWorkspace(
				r.Context(), client, cfg, claims.Subject,
				company, state, postal, strings.TrimSpace(in.City),
				strings.TrimSpace(in.GSTIN), strings.TrimSpace(in.GSTRegime), "", in.ShopImageURL,
			)
			if err != nil || code >= 300 {
				forwardError(w, code, tenBody, err)
				return
			}
			mCode, memBody, mErr := linkTenantMember(r.Context(), client, cfg, claims.Subject, created, "TENANT_ADMIN", "ACTIVE")
			if mErr != nil || mCode >= 300 {
				forwardError(w, mCode, memBody, mErr)
				return
			}
			if cfg.CacheStore != nil {
				_ = cfg.CacheStore.Set(r.Context(), setupUsedKey, []byte("1"), 15*time.Minute)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"created":      true,
				"tenant_id":    created.TenantID,
				"tenant_code":  created.TenantCode,
				"company_name": created.CompanyName,
			})
			return
		}

		if action == "customer" {
			iamBase := strings.TrimRight(cfg.IAMURL, "/")
			mgrCtx := tenant.SecurityContext{
				TenantID:     "marketplace",
				ActorID:      claims.Subject,
				PlatformRole: "SOFTWARE_MANAGER",
				RoleName:     "SOFTWARE_MANAGER",
				Permissions:  map[string]struct{}{"*": {}},
			}
			cCode, cBody, cErr := callServiceJSON(
				r.Context(),
				client,
				http.MethodPost,
				iamBase+"/internal/v1/iam/users/"+url.PathEscape(claims.Subject)+"/customer-session",
				map[string]any{
					"name":        strings.TrimSpace(in.Name),
					"postal_code": strings.TrimSpace(in.PostalCode),
					"city":        strings.TrimSpace(in.City),
					"address":     strings.TrimSpace(in.Address),
				},
				&mgrCtx,
				cfg.InternalSecret,
			)
			if cErr != nil || cCode >= 300 {
				forwardError(w, cCode, cBody, cErr)
				return
			}
			if cfg.CacheStore != nil {
				_ = cfg.CacheStore.Set(r.Context(), setupUsedKey, []byte("1"), 15*time.Minute)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(cBody)
			return
		}

		http.Error(w, `{"code":"VALIDATION_ERROR","message":"action must be join, onboard, or customer"}`, http.StatusBadRequest)
	}
}

func handleOnboardClient(cfg Config) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)
	return func(w http.ResponseWriter, r *http.Request) {
		var in onboardReq
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, `{"code":"BAD_REQUEST","message":"invalid json"}`, http.StatusBadRequest)
			return
		}
		in.CompanyName = strings.TrimSpace(in.CompanyName)
		in.Email = strings.TrimSpace(in.Email)
		in.Phone = strings.TrimSpace(in.Phone)
		in.StateCode = strings.TrimSpace(in.StateCode)
		if in.StateCode == "" {
			in.StateCode = "27"
		}
		postalCode := strings.TrimSpace(in.PostalCode)
		if postalCode == "" {
			postalCode = strings.TrimSpace(in.ZipCode)
		}
		if in.CompanyName == "" || in.Email == "" || in.Phone == "" || len(in.Password) < 6 {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"company_name, email, phone, and password (6+ chars) are required"}`, http.StatusBadRequest)
			return
		}

		// 1. Register user in iam-service
		iamBase := strings.TrimRight(cfg.IAMURL, "/")
		code, regBody, err := callServiceJSON(r.Context(), client, http.MethodPost, iamBase+"/api/v1/auth/register", map[string]any{
			"email":    in.Email,
			"phone":    in.Phone,
			"password": in.Password,
		}, nil, cfg.InternalSecret)
		if err != nil || code >= 300 {
			forwardError(w, code, regBody, err)
			return
		}
		var regResp struct {
			UserID string `json:"user_id"`
		}
		_ = json.Unmarshal(regBody, &regResp)

		// 2. Provision tenant in tenant-service using signed SOFTWARE_MANAGER internal context.
		// Never accept unverified custom_domain from public onboarding.
		tenResp, code, tenBody, err := provisionTenantWorkspace(
			r.Context(), client, cfg, regResp.UserID,
			in.CompanyName, in.StateCode, postalCode, strings.TrimSpace(in.City),
			in.GSTIN, in.GSTRegime, "", in.ShopImageURL,
		)
		if err != nil || code >= 300 {
			forwardError(w, code, tenBody, err)
			return
		}

		// 3. Assign TENANT_ADMIN membership to the owner in iam-service
		code, memBody, err := linkTenantMember(r.Context(), client, cfg, regResp.UserID, tenResp, "TENANT_ADMIN", "ACTIVE")
		if err != nil || code >= 300 {
			forwardError(w, code, memBody, err)
			return
		}

		// 4. Issue active session via login
		devID := strings.TrimSpace(in.DeviceID)
		if devID == "" {
			devID = "web-onboard"
		}
		code, loginBody, err := callServiceJSON(r.Context(), client, http.MethodPost, iamBase+"/api/v1/auth/login", map[string]any{
			"identifier":  in.Email,
			"password":    in.Password,
			"tenant_code": tenResp.TenantCode,
			"device_id":   devID,
		}, nil, cfg.InternalSecret)
		if err != nil || code >= 300 {
			forwardError(w, code, loginBody, err)
			return
		}

		var out map[string]any
		_ = json.Unmarshal(loginBody, &out)
		if out == nil {
			out = map[string]any{}
		}
		out["tenant_id"] = tenResp.TenantID
		out["tenant_code"] = tenResp.TenantCode
		out["device_id"] = devID

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(out)
	}
}

func forwardError(w http.ResponseWriter, code int, body []byte, err error) {
	if err != nil {
		httpx.WriteJSONError(w, http.StatusBadGateway, "BAD_GATEWAY", "upstream service unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if code < 400 {
		code = http.StatusBadRequest
	}
	w.WriteHeader(code)
	_, _ = w.Write(body)
}
