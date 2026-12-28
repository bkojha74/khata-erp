package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/reporting-service/internal/application"
	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
)

type HTTPSalesClient struct {
	BaseURL        string
	InternalSecret []byte
	Client         *http.Client
}

func NewHTTPSalesClient(baseURL string, internalSecret []byte) *HTTPSalesClient {
	return &HTTPSalesClient{
		BaseURL:        baseURL,
		InternalSecret: internalSecret,
		Client:         httpx.NewCloudRunClient(5 * time.Second),
	}
}

func (c *HTTPSalesClient) ListSalesByDate(ctx context.Context, businessDate string) ([]domain.ProjectedSale, error) {
	if c == nil || c.BaseURL == "" {
		return nil, nil
	}
	var all []domain.ProjectedSale
	cursor := ""
	for page := 0; page < 50; page++ {
		u := c.BaseURL + "/api/v1/sales?limit=200"
		if businessDate != "" {
			u += "&business_date=" + url.QueryEscape(businessDate)
		}
		if cursor != "" {
			u += "&cursor=" + url.QueryEscape(cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		if sc, err := tenant.FromContext(ctx); err == nil {
			auth.InjectSignedSecurityHeaders(req.Header, sc, c.InternalSecret)
		}
		if tc, ok := telemetry.TraceFromContext(ctx); ok && tc.TraceID != "" {
			req.Header.Set(telemetry.TraceparentHeader, fmt.Sprintf("00-%s-%s-01", tc.TraceID, tc.SpanID))
		}
		resp, err := c.Client.Do(req)
		if err != nil {
			return nil, err
		}
		var payload struct {
			Invoices   []domain.ProjectedSale `json:"invoices"`
			Sales      []domain.ProjectedSale `json:"sales"`
			NextCursor string                 `json:"next_cursor"`
			HasMore    bool                   `json:"has_more"`
		}
		decodeErr := json.NewDecoder(resp.Body).Decode(&payload)
		statusCode := resp.StatusCode
		_ = resp.Body.Close()
		if statusCode >= 300 {
			return nil, fmt.Errorf("sales-service returned %d", statusCode)
		}
		if decodeErr != nil {
			return nil, decodeErr
		}
		list := payload.Invoices
		if len(list) == 0 {
			list = payload.Sales
		}
		for _, s := range list {
			if businessDate == "" || s.BusinessDate == businessDate {
				all = append(all, s)
			}
		}
		if !payload.HasMore || payload.NextCursor == "" || payload.NextCursor == cursor {
			break
		}
		cursor = payload.NextCursor
	}
	return all, nil
}

func (c *HTTPSalesClient) RecordShiftCashAdjustment(ctx context.Context, cashKhataCollectedPaise, cashDrawerExpensesPaise int64) error {
	if c == nil || c.BaseURL == "" {
		return nil
	}
	body, err := json.Marshal(map[string]int64{
		"cash_khata_collected_paise": cashKhataCollectedPaise,
		"cash_drawer_expenses_paise": cashDrawerExpensesPaise,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/internal/v1/sales/shifts/cash-adjustment", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if sc, err := tenant.FromContext(ctx); err == nil {
		auth.InjectSignedSecurityHeaders(req.Header, sc, c.InternalSecret)
	}
	if tc, ok := telemetry.TraceFromContext(ctx); ok && tc.TraceID != "" {
		req.Header.Set(telemetry.TraceparentHeader, fmt.Sprintf("00-%s-%s-01", tc.TraceID, tc.SpanID))
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("sales-service shift adjustment returned %d", resp.StatusCode)
	}
	return nil
}

type HTTPTenantScheduleClient struct {
	BaseURL        string
	InternalSecret []byte
	Client         *http.Client
}

func NewHTTPTenantScheduleClient(baseURL string, internalSecret []byte) *HTTPTenantScheduleClient {
	return &HTTPTenantScheduleClient{
		BaseURL:        baseURL,
		InternalSecret: internalSecret,
		Client:         httpx.NewCloudRunClient(5 * time.Second),
	}
}

func (c *HTTPTenantScheduleClient) ListActiveTenants(ctx context.Context) ([]application.TenantScheduleInfo, error) {
	if c == nil || c.BaseURL == "" {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/internal/v1/tenants", nil)
	if err != nil {
		return nil, err
	}
	auth.InjectSignedSecurityHeaders(req.Header, tenant.SecurityContext{
		TenantID:     "platform",
		ActorID:      "eod-scheduler",
		PlatformRole: "SOFTWARE_MANAGER",
		RoleName:     "SOFTWARE_MANAGER",
	}, c.InternalSecret)
	resp, err := c.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("tenant-service returned %d", resp.StatusCode)
	}
	var body struct {
		Tenants []struct {
			TenantID        string `json:"tenant_id"`
			Status          string `json:"status"`
			DefaultBranchID string `json:"default_branch_id"`
			Timezone        string `json:"timezone"`
			Settings        struct {
				EODCutoffHour int `json:"eod_cutoff_hour"`
			} `json:"settings"`
		} `json:"tenants"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	var out []application.TenantScheduleInfo
	for _, t := range body.Tenants {
		if t.Status != "ACTIVE" {
			continue
		}
		out = append(out, application.TenantScheduleInfo{
			TenantID:        t.TenantID,
			DefaultBranchID: t.DefaultBranchID,
			Timezone:        t.Timezone,
			EODCutoffHour:   t.Settings.EODCutoffHour,
		})
	}
	return out, nil
}

type HTTPInventoryClient struct {
	BaseURL        string
	InternalSecret []byte
	Client         *http.Client
}

func NewHTTPInventoryClient(baseURL string, internalSecret []byte) *HTTPInventoryClient {
	return &HTTPInventoryClient{
		BaseURL:        strings.TrimRight(baseURL, "/"),
		InternalSecret: internalSecret,
		Client:         httpx.NewCloudRunClient(5 * time.Second),
	}
}

func (c *HTTPInventoryClient) ListPurchasesByDate(ctx context.Context, businessDate string) ([]domain.PurchaseITCInput, error) {
	if c == nil || c.BaseURL == "" {
		return nil, nil
	}
	var all []domain.PurchaseITCInput
	cursor := ""
	for page := 0; page < 50; page++ {
		u := c.BaseURL + "/api/v1/purchases?limit=200&all_branches=true"
		if businessDate != "" {
			u += "&business_date=" + url.QueryEscape(businessDate)
		}
		if cursor != "" {
			u += "&cursor=" + url.QueryEscape(cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		if sc, err := tenant.FromContext(ctx); err == nil {
			readPerms := make(map[string]struct{}, len(sc.Permissions)+1)
			for k, v := range sc.Permissions {
				readPerms[k] = v
			}
			readPerms["inventory:item:read"] = struct{}{}
			sc.Permissions = readPerms
			auth.InjectSignedSecurityHeaders(req.Header, sc, c.InternalSecret)
		}
		if tc, ok := telemetry.TraceFromContext(ctx); ok && tc.TraceID != "" {
			req.Header.Set(telemetry.TraceparentHeader, fmt.Sprintf("00-%s-%s-01", tc.TraceID, tc.SpanID))
		}
		resp, err := c.Client.Do(req)
		if err != nil {
			return nil, err
		}
		var payload struct {
			Purchases  []domain.PurchaseITCInput `json:"purchases"`
			NextCursor string                    `json:"next_cursor"`
		}
		decodeErr := json.NewDecoder(resp.Body).Decode(&payload)
		statusCode := resp.StatusCode
		_ = resp.Body.Close()
		if statusCode >= 300 {
			return nil, fmt.Errorf("inventory-service returned %d", statusCode)
		}
		if decodeErr != nil {
			return nil, decodeErr
		}
		for _, p := range payload.Purchases {
			if businessDate == "" || p.BusinessDate == businessDate {
				all = append(all, p)
			}
		}
		if payload.NextCursor == "" || payload.NextCursor == cursor {
			break
		}
		cursor = payload.NextCursor
	}
	return all, nil
}
