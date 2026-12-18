package router

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
)

type onboardReq struct {
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Password    string `json:"password"`
	CompanyName string `json:"company_name"`
	StateCode   string `json:"state_code"`
	GSTIN       string `json:"gstin,omitempty"`
	GSTRegime   string `json:"gst_regime,omitempty"`
	Domain      string `json:"custom_domain,omitempty"`
}

func handleOnboardClient(cfg Config) http.HandlerFunc {
	client := httpx.NewCloudRunClient(8 * time.Second)

	callJSON := func(ctx context.Context, url string, payload any, sc *tenant.SecurityContext) (int, []byte, error) {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if sc != nil {
			auth.InjectSignedSecurityHeaders(req.Header, *sc, cfg.InternalSecret)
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
		if in.CompanyName == "" || in.Email == "" || in.Phone == "" || len(in.Password) < 6 {
			http.Error(w, `{"code":"VALIDATION_ERROR","message":"company_name, email, phone, and password (6+ chars) are required"}`, http.StatusBadRequest)
			return
		}

		// 1. Register user in iam-service
		iamBase := strings.TrimRight(cfg.IAMURL, "/")
		code, regBody, err := callJSON(r.Context(), iamBase+"/api/v1/auth/register", map[string]any{
			"email":    in.Email,
			"phone":    in.Phone,
			"password": in.Password,
		}, nil)
		if err != nil || code >= 300 {
			forwardError(w, code, regBody, err)
			return
		}
		var regResp struct {
			UserID string `json:"user_id"`
		}
		_ = json.Unmarshal(regBody, &regResp)

		// 2. Provision tenant in tenant-service using signed SOFTWARE_MANAGER internal context
		tenBase := strings.TrimRight(cfg.TenantURL, "/")
		mgrCtx := tenant.SecurityContext{
			TenantID:     "platform",
			ActorID:      regResp.UserID,
			PlatformRole: "SOFTWARE_MANAGER",
			RoleName:     "SOFTWARE_MANAGER",
			Permissions:  map[string]struct{}{"*": {}},
		}
		code, tenBody, err := callJSON(r.Context(), tenBase+"/internal/v1/tenants", map[string]any{
			"platform_role": "SOFTWARE_MANAGER",
			"company_name":  in.CompanyName,
			"state_code":    in.StateCode,
			"gstin":         in.GSTIN,
			"gst_regime":    in.GSTRegime,
			"custom_domain": in.Domain,
		}, &mgrCtx)
		if err != nil || code >= 300 {
			forwardError(w, code, tenBody, err)
			return
		}
		var tenResp struct {
			TenantID    string `json:"tenant_id"`
			TenantCode  string `json:"tenant_code"`
			CompanyName string `json:"company_name"`
		}
		_ = json.Unmarshal(tenBody, &tenResp)

		// 3. Assign TENANT_ADMIN membership to the owner in iam-service
		adminCtx := tenant.SecurityContext{
			TenantID:    tenResp.TenantID,
			TenantCode:  tenResp.TenantCode,
			ActorID:     regResp.UserID,
			RoleName:    "TENANT_ADMIN",
			Permissions: map[string]struct{}{"*": {}},
		}
		code, memBody, err := callJSON(r.Context(), iamBase+"/api/v1/iam/members", map[string]any{
			"user_id":      regResp.UserID,
			"company_name": tenResp.CompanyName,
			"role_name":    "TENANT_ADMIN",
			"branch_ids":   []string{"*"},
		}, &adminCtx)
		if err != nil || code >= 300 {
			forwardError(w, code, memBody, err)
			return
		}

		// 4. Issue active session via login
		code, loginBody, err := callJSON(r.Context(), iamBase+"/api/v1/auth/login", map[string]any{
			"identifier":  in.Email,
			"password":    in.Password,
			"tenant_code": tenResp.TenantCode,
			"device_id":   "web-onboard",
		}, nil)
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

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(out)
	}
}

func forwardError(w http.ResponseWriter, code int, body []byte, err error) {
	if err != nil {
		http.Error(w, `{"code":"BAD_GATEWAY","message":"`+err.Error()+`"}`, http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if code < 400 {
		code = http.StatusBadRequest
	}
	w.WriteHeader(code)
	_, _ = w.Write(body)
}
