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
	"github.com/khata-erp/backend/services/sales-service/internal/application"
)

type HTTPInventoryClient struct {
	BaseURL        string
	InternalSecret []byte
	Client         *http.Client
}

func NewHTTPInventoryClient(baseURL string, internalSecret ...[]byte) *HTTPInventoryClient {
	var sec []byte
	if len(internalSecret) > 0 {
		sec = internalSecret[0]
	}
	return &HTTPInventoryClient{BaseURL: baseURL, InternalSecret: sec, Client: httpx.NewCloudRunClient(5 * time.Second)}
}

func (c *HTTPInventoryClient) ReserveStock(ctx context.Context, txnID, policy string, lines []application.ReserveLineReq) ([]application.ReservedLine, error) {
	body := map[string]any{"txn_id": txnID, "negative_stock_policy": policy, "lines": lines}
	var resp struct {
		Lines []application.ReservedLine `json:"lines"`
	}
	if err := doJSON(ctx, c.Client, http.MethodPost, c.BaseURL+"/internal/v1/inventory/reservations", body, &resp, c.InternalSecret); err != nil {
		return nil, err
	}
	return resp.Lines, nil
}

func (c *HTTPInventoryClient) ConfirmReservation(ctx context.Context, txnID string) error {
	return doJSON(ctx, c.Client, http.MethodPost, c.BaseURL+"/internal/v1/inventory/reservations/"+txnID+"/confirm", nil, nil, c.InternalSecret)
}

func (c *HTTPInventoryClient) ReleaseReservation(ctx context.Context, txnID string) error {
	return doJSON(ctx, c.Client, http.MethodPost, c.BaseURL+"/internal/v1/inventory/reservations/"+txnID+"/release", nil, nil, c.InternalSecret)
}

func (c *HTTPInventoryClient) RestoreReturnStock(ctx context.Context, txnID string, lines []application.ReturnStockReq) error {
	return doJSON(ctx, c.Client, http.MethodPost, c.BaseURL+"/internal/v1/inventory/returns/restore", map[string]any{
		"txn_id": txnID,
		"lines":  lines,
	}, nil, c.InternalSecret)
}

type HTTPKhatabookClient struct {
	BaseURL        string
	InternalSecret []byte
	Client         *http.Client
}

func NewHTTPKhatabookClient(baseURL string, internalSecret ...[]byte) *HTTPKhatabookClient {
	var sec []byte
	if len(internalSecret) > 0 {
		sec = internalSecret[0]
	}
	return &HTTPKhatabookClient{BaseURL: baseURL, InternalSecret: sec, Client: httpx.NewCloudRunClient(5 * time.Second)}
}

func (c *HTTPKhatabookClient) PostSaleCredit(ctx context.Context, customerID, txnID, invoiceID string, amountPaise int64, enforceLimit bool) error {
	return doJSON(ctx, c.Client, http.MethodPost, c.BaseURL+"/internal/v1/khatabook/entries", map[string]any{
		"customer_id":          customerID,
		"txn_id":               txnID,
		"direction":            "DEBIT",
		"amount_paise":         amountPaise,
		"source_type":          "CREDIT_SALE",
		"linked_invoice_id":    invoiceID,
		"enforce_credit_limit": enforceLimit,
	}, nil, c.InternalSecret)
}

func (c *HTTPKhatabookClient) ReverseByTxn(ctx context.Context, origTxnID, reversalTxnID, reason string) error {
	return doJSON(ctx, c.Client, http.MethodPost, c.BaseURL+"/internal/v1/khatabook/reversals/by-txn", map[string]any{
		"original_txn_id": origTxnID,
		"reversal_txn_id": reversalTxnID,
		"reason":          reason,
	}, nil, c.InternalSecret)
}

func (c *HTTPKhatabookClient) PostReturnCredit(ctx context.Context, customerID, txnID, invoiceID string, amountPaise int64, reason string) error {
	return doJSON(ctx, c.Client, http.MethodPost, c.BaseURL+"/internal/v1/khatabook/entries", map[string]any{
		"customer_id":       customerID,
		"txn_id":            txnID,
		"direction":         "CREDIT",
		"amount_paise":      amountPaise,
		"source_type":       "RETURN_CREDIT",
		"linked_invoice_id": invoiceID,
		"notes":             reason,
	}, nil, c.InternalSecret)
}

func doJSON(ctx context.Context, client *http.Client, method, url string, payload any, out any, internalSecret []byte) error {
	var bodyReader *bytes.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if sc, err := tenant.FromContext(ctx); err == nil {
		auth.InjectSignedSecurityHeaders(req.Header, sc, internalSecret)
	}
	if tc, ok := telemetry.TraceFromContext(ctx); ok && tc.TraceID != "" {
		req.Header.Set(telemetry.TraceparentHeader, fmt.Sprintf("00-%s-%s-01", tc.TraceID, tc.SpanID))
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("downstream %s returned %d", url, resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

type HTTPTenantConfigClient struct {
	BaseURL        string
	InternalSecret []byte
	Client         *http.Client
}

func NewHTTPTenantConfigClient(baseURL string, internalSecret ...[]byte) *HTTPTenantConfigClient {
	var sec []byte
	if len(internalSecret) > 0 {
		sec = internalSecret[0]
	}
	return &HTTPTenantConfigClient{BaseURL: baseURL, InternalSecret: sec, Client: httpx.NewCloudRunClient(3 * time.Second)}
}

func (c *HTTPTenantConfigClient) GetTenantConfig(ctx context.Context) (application.TenantConfig, error) {
	var resp struct {
		TaxProfile struct {
			GSTRegime      string `json:"gst_regime"`
			StateCode      string `json:"state_code"`
			EnableRoundOff bool   `json:"enable_round_off"`
		} `json:"tax_profile"`
		Settings struct {
			NegativeStockPolicy string `json:"negative_stock_policy"`
		} `json:"settings"`
	}
	if err := doJSON(ctx, c.Client, http.MethodGet, c.BaseURL+"/internal/v1/tenants/active", nil, &resp, c.InternalSecret); err != nil {
		return application.TenantConfig{}, err
	}
	return application.TenantConfig{
		GSTRegime:           resp.TaxProfile.GSTRegime,
		StateCode:           resp.TaxProfile.StateCode,
		NegativeStockPolicy: resp.Settings.NegativeStockPolicy,
		EnableRoundOff:      resp.TaxProfile.EnableRoundOff,
	}, nil
}
