package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/httpx"
	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
)

// HTTPSalesShiftClient propagates cash Khata collections to the open cashier shift drawer.
type HTTPSalesShiftClient struct {
	BaseURL        string
	InternalSecret []byte
	Client         *http.Client
}

func NewHTTPSalesShiftClient(baseURL string, internalSecret []byte) *HTTPSalesShiftClient {
	return &HTTPSalesShiftClient{
		BaseURL:        baseURL,
		InternalSecret: internalSecret,
		Client:         httpx.NewCloudRunClient(5 * time.Second),
	}
}

func (c *HTTPSalesShiftClient) RecordShiftCashAdjustment(ctx context.Context, cashKhataCollectedPaise, cashDrawerExpensesPaise int64) error {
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
