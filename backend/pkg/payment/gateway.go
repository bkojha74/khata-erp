package payment

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	ProviderNone     = "none"
	ProviderRazorpay = "razorpay"
	ProviderCashfree = "cashfree"

	cashfreeAPIVersion = "2023-08-01"
)

var (
	ErrUnsupportedProvider = errors.New("unsupported PAYMENT_PROVIDER; expected none, razorpay, or cashfree")
	ErrMissingCredentials  = errors.New("payment provider credentials are missing")
	ErrInvalidSignature    = errors.New("payment signature verification failed")
	ErrPaymentNotPaid      = errors.New("payment has not been completed by gateway")
)

// PaymentFailureError carries structured bank/customer/gateway failure details returned by a gateway.
type PaymentFailureError struct {
	Details *PaymentFailureDetails
	Err     error
}

func (e *PaymentFailureError) Error() string {
	if e.Details != nil {
		if s := e.Details.FriendlySummary(); s != "" {
			return s
		}
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "payment failed at gateway"
}

func (e *PaymentFailureError) Unwrap() error { return e.Err }

type PaymentFailureDetails struct {
	PaymentID        string `json:"payment_id,omitempty"`
	Method           string `json:"method,omitempty"`
	Status           string `json:"status,omitempty"`
	ErrorCode        string `json:"error_code,omitempty"`
	ErrorReason      string `json:"error_reason,omitempty"`
	ErrorSource      string `json:"error_source,omitempty"`
	ErrorStep        string `json:"error_step,omitempty"`
	ErrorDescription string `json:"error_description,omitempty"`
}

func (d *PaymentFailureDetails) FriendlySummary() string {
	if d == nil {
		return ""
	}
	var tags []string
	if src := strings.TrimSpace(d.ErrorSource); src != "" {
		tags = append(tags, "source: "+src)
	}
	if rsn := strings.TrimSpace(d.ErrorReason); rsn != "" {
		tags = append(tags, "reason: "+rsn)
	} else if code := strings.TrimSpace(d.ErrorCode); code != "" {
		tags = append(tags, "code: "+code)
	}
	if step := strings.TrimSpace(d.ErrorStep); step != "" {
		tags = append(tags, "step: "+step)
	}
	desc := strings.TrimSpace(d.ErrorDescription)
	if len(tags) == 0 {
		return desc
	}
	if desc == "" {
		return "[" + strings.Join(tags, ", ") + "]"
	}
	return "[" + strings.Join(tags, ", ") + "] " + desc
}

type Config struct {
	Provider string

	// Razorpay credentials
	RazorpayKeyID         string
	RazorpayKeySecret     string
	RazorpayWebhookSecret string
	RazorpayAPIBaseURL    string

	// Cashfree credentials
	CashfreeAppID         string
	CashfreeSecretKey     string
	CashfreeWebhookSecret string
	CashfreeEnv           string // sandbox | production
	CashfreeAPIBaseURL    string
}

type ClientPublicConfig struct {
	Provider string `json:"provider"`
	Enabled  bool   `json:"enabled"`
	Mode     string `json:"mode,omitempty"`   // sandbox | live
	KeyID    string `json:"key_id,omitempty"` // Razorpay public key_id
	Env      string `json:"env,omitempty"`    // Cashfree JS SDK mode ("sandbox" | "production")
	Currency string `json:"currency"`
}

type CreateOrderRequest struct {
	OrderID       string
	OrderNumber   string
	TenantID      string
	AmountPaise   int64
	CustomerID    string
	CustomerName  string
	CustomerPhone string
	CustomerEmail string
	ReturnURL     string
}

type PaymentSession struct {
	Provider         string `json:"provider"`
	GatewayOrderID   string `json:"gateway_order_id"`
	PaymentSessionID string `json:"payment_session_id,omitempty"` // Cashfree payment_session_id
	KeyID            string `json:"key_id,omitempty"`             // Razorpay key_id
	Env              string `json:"env,omitempty"`                // sandbox | production
	AmountPaise      int64  `json:"amount_paise"`
	Currency         string `json:"currency"`
	OrderID          string `json:"order_id"`
}

type VerifyRequest struct {
	OrderID             string
	ExpectedAmountPaise int64
	GatewayOrderID      string
	PaymentID           string
	Signature           string
}

type VerifyResult struct {
	Verified       bool
	Provider       string
	GatewayOrderID string
	PaymentID      string
	Method         string
	Status         string // PAID_ONLINE
}

type WebhookEvent struct {
	EventID        string
	Provider       string
	OrderID        string
	GatewayOrderID string
	PaymentID      string
	AmountPaise    int64
	Currency       string
	Method         string
	Status         string // PAID | FAILED | IGNORE
	Failure        *PaymentFailureDetails
}

type Provider interface {
	Name() string
	Enabled() bool
	ClientConfig() ClientPublicConfig
	CreateOrder(ctx context.Context, req CreateOrderRequest) (PaymentSession, error)
	VerifyPayment(ctx context.Context, req VerifyRequest) (VerifyResult, error)
	FetchLatestFailure(ctx context.Context, gatewayOrderID string) (*PaymentFailureDetails, error)
	ParseWebhook(providerName string, headers http.Header, rawBody []byte) (WebhookEvent, error)
}

func NormalizeProviderName(raw string) (string, error) {
	p := strings.ToLower(strings.TrimSpace(raw))
	switch p {
	case "", ProviderNone, "manual":
		return ProviderNone, nil
	case ProviderRazorpay, ProviderCashfree:
		return p, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrUnsupportedProvider, raw)
	}
}

func LoadConfigFromEnv() Config {
	return Config{
		Provider:              os.Getenv("PAYMENT_PROVIDER"),
		RazorpayKeyID:         os.Getenv("RAZORPAY_KEY_ID"),
		RazorpayKeySecret:     os.Getenv("RAZORPAY_KEY_SECRET"),
		RazorpayWebhookSecret: os.Getenv("RAZORPAY_WEBHOOK_SECRET"),
		RazorpayAPIBaseURL:    os.Getenv("RAZORPAY_API_BASE_URL"),
		CashfreeAppID:         os.Getenv("CASHFREE_APP_ID"),
		CashfreeSecretKey:     os.Getenv("CASHFREE_SECRET_KEY"),
		CashfreeWebhookSecret: os.Getenv("CASHFREE_WEBHOOK_SECRET"),
		CashfreeEnv:           os.Getenv("CASHFREE_ENV"),
		CashfreeAPIBaseURL:    os.Getenv("CASHFREE_API_BASE_URL"),
	}
}

func NewProviderFromEnv() (Provider, error) {
	return NewProvider(LoadConfigFromEnv(), nil)
}

func NewNoneProvider() Provider {
	return &noneProvider{}
}

func NewProvider(cfg Config, httpClient *http.Client) (Provider, error) {
	name, err := NormalizeProviderName(cfg.Provider)
	if err != nil {
		return nil, err
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	switch name {
	case ProviderNone:
		return &noneProvider{}, nil
	case ProviderRazorpay:
		keyID := strings.TrimSpace(cfg.RazorpayKeyID)
		keySec := strings.TrimSpace(cfg.RazorpayKeySecret)
		if keyID == "" || keySec == "" {
			return nil, fmt.Errorf("%w: RAZORPAY_KEY_ID and RAZORPAY_KEY_SECRET are required", ErrMissingCredentials)
		}
		whSec := strings.TrimSpace(cfg.RazorpayWebhookSecret)
		if whSec == "" {
			whSec = keySec
		}
		base := strings.TrimRight(strings.TrimSpace(cfg.RazorpayAPIBaseURL), "/")
		if base == "" {
			base = "https://api.razorpay.com"
		}
		return &razorpayProvider{
			keyID:         keyID,
			keySecret:     keySec,
			webhookSecret: whSec,
			baseURL:       base,
			client:        httpClient,
		}, nil
	case ProviderCashfree:
		appID := strings.TrimSpace(cfg.CashfreeAppID)
		secKey := strings.TrimSpace(cfg.CashfreeSecretKey)
		if appID == "" || secKey == "" {
			return nil, fmt.Errorf("%w: CASHFREE_APP_ID and CASHFREE_SECRET_KEY are required", ErrMissingCredentials)
		}
		cfEnv := strings.ToLower(strings.TrimSpace(cfg.CashfreeEnv))
		if cfEnv != "production" {
			cfEnv = "sandbox"
		}
		whSec := strings.TrimSpace(cfg.CashfreeWebhookSecret)
		if whSec == "" {
			whSec = secKey
		}
		base := strings.TrimRight(strings.TrimSpace(cfg.CashfreeAPIBaseURL), "/")
		if base == "" {
			if cfEnv == "production" {
				base = "https://api.cashfree.com"
			} else {
				base = "https://sandbox.cashfree.com"
			}
		}
		return &cashfreeProvider{
			appID:         appID,
			secretKey:     secKey,
			webhookSecret: whSec,
			env:           cfEnv,
			baseURL:       base,
			client:        httpClient,
		}, nil
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnsupportedProvider, cfg.Provider)
	}
}

type noneProvider struct{}

func (n *noneProvider) Name() string  { return ProviderNone }
func (n *noneProvider) Enabled() bool { return false }
func (n *noneProvider) ClientConfig() ClientPublicConfig {
	return ClientPublicConfig{Provider: ProviderNone, Enabled: false, Currency: "INR"}
}
func (n *noneProvider) CreateOrder(_ context.Context, _ CreateOrderRequest) (PaymentSession, error) {
	return PaymentSession{}, errors.New("online payment gateway is not enabled")
}
func (n *noneProvider) VerifyPayment(_ context.Context, _ VerifyRequest) (VerifyResult, error) {
	return VerifyResult{}, errors.New("online payment gateway is not enabled")
}
func (n *noneProvider) FetchLatestFailure(_ context.Context, _ string) (*PaymentFailureDetails, error) {
	return nil, nil
}
func (n *noneProvider) ParseWebhook(_ string, _ http.Header, _ []byte) (WebhookEvent, error) {
	return WebhookEvent{}, errors.New("online payment gateway is not enabled")
}

// --- Razorpay Adapter ---

type razorpayProvider struct {
	keyID         string
	keySecret     string
	webhookSecret string
	baseURL       string
	client        *http.Client
}

func (p *razorpayProvider) Name() string  { return ProviderRazorpay }
func (p *razorpayProvider) Enabled() bool { return true }
func (p *razorpayProvider) ClientConfig() ClientPublicConfig {
	mode := "live"
	if strings.HasPrefix(p.keyID, "rzp_test_") {
		mode = "sandbox"
	}
	return ClientPublicConfig{
		Provider: ProviderRazorpay,
		Enabled:  true,
		Mode:     mode,
		KeyID:    p.keyID,
		Currency: "INR",
	}
}

func (p *razorpayProvider) CreateOrder(ctx context.Context, req CreateOrderRequest) (PaymentSession, error) {
	if req.AmountPaise <= 0 {
		return PaymentSession{}, errors.New("order amount must be positive")
	}
	bodyMap := map[string]any{
		"amount":   req.AmountPaise,
		"currency": "INR",
		"receipt":  req.OrderID,
		"notes": map[string]string{
			"order_id":     req.OrderID,
			"order_number": req.OrderNumber,
			"tenant_id":    req.TenantID,
		},
	}
	rawBody, err := json.Marshal(bodyMap)
	if err != nil {
		return PaymentSession{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/v1/orders", bytes.NewReader(rawBody))
	if err != nil {
		return PaymentSession{}, err
	}
	httpReq.SetBasicAuth(p.keyID, p.keySecret)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return PaymentSession{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return PaymentSession{}, fmt.Errorf("razorpay create order status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var out struct {
		ID       string `json:"id"`
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
	}
	if err := json.Unmarshal(respBytes, &out); err != nil || out.ID == "" {
		return PaymentSession{}, errors.New("invalid razorpay order response")
	}
	mode := "production"
	if strings.HasPrefix(p.keyID, "rzp_test_") {
		mode = "sandbox"
	}
	return PaymentSession{
		Provider:       ProviderRazorpay,
		GatewayOrderID: out.ID,
		KeyID:          p.keyID,
		Env:            mode,
		AmountPaise:    out.Amount,
		Currency:       out.Currency,
		OrderID:        req.OrderID,
	}, nil
}

func (p *razorpayProvider) VerifyPayment(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	gwOrdID := strings.TrimSpace(req.GatewayOrderID)
	payID := strings.TrimSpace(req.PaymentID)
	sig := strings.TrimSpace(req.Signature)
	if sig != "" && payID != "" && gwOrdID != "" {
		mac := hmac.New(sha256.New, []byte(p.keySecret))
		mac.Write([]byte(gwOrdID + "|" + payID))
		expectedHex := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(expectedHex)) {
			return VerifyResult{}, ErrInvalidSignature
		}
		return VerifyResult{
			Verified:       true,
			Provider:       ProviderRazorpay,
			GatewayOrderID: gwOrdID,
			PaymentID:      payID,
			Status:         "PAID_ONLINE",
		}, nil
	}

	// Fallback when user re-checks status from My Orders without a fresh browser signature:
	// query Razorpay /v1/orders/{id}/payments directly for either captured payment or latest failure reason.
	if gwOrdID == "" {
		return VerifyResult{}, ErrInvalidSignature
	}
	payments, err := p.listOrderPayments(ctx, gwOrdID)
	if err != nil {
		return VerifyResult{}, err
	}
	var latestFail *PaymentFailureDetails
	for _, item := range payments {
		if item.Status == "captured" {
			if req.ExpectedAmountPaise > 0 && item.Amount > 0 && item.Amount != req.ExpectedAmountPaise {
				return VerifyResult{}, fmt.Errorf("razorpay amount mismatch: got %d paise, expected %d", item.Amount, req.ExpectedAmountPaise)
			}
			if item.Currency != "" && !strings.EqualFold(item.Currency, "INR") {
				return VerifyResult{}, fmt.Errorf("razorpay currency mismatch: got %q", item.Currency)
			}
			return VerifyResult{
				Verified:       true,
				Provider:       ProviderRazorpay,
				GatewayOrderID: gwOrdID,
				PaymentID:      item.ID,
				Method:         item.Method,
				Status:         "PAID_ONLINE",
			}, nil
		}
		if item.Status == "failed" {
			latestFail = &PaymentFailureDetails{
				PaymentID:        item.ID,
				Method:           item.Method,
				Status:           item.Status,
				ErrorCode:        item.ErrorCode,
				ErrorReason:      item.ErrorReason,
				ErrorSource:      item.ErrorSource,
				ErrorStep:        item.ErrorStep,
				ErrorDescription: item.ErrorDescription,
			}
		}
	}
	if latestFail != nil {
		return VerifyResult{}, &PaymentFailureError{Details: latestFail, Err: ErrPaymentNotPaid}
	}
	return VerifyResult{}, ErrPaymentNotPaid
}

type razorpayPaymentEntity struct {
	ID               string            `json:"id"`
	OrderID          string            `json:"order_id"`
	Amount           int64             `json:"amount"`
	Currency         string            `json:"currency"`
	Status           string            `json:"status"`
	Method           string            `json:"method"`
	ErrorCode        string            `json:"error_code"`
	ErrorDescription string            `json:"error_description"`
	ErrorSource      string            `json:"error_source"`
	ErrorStep        string            `json:"error_step"`
	ErrorReason      string            `json:"error_reason"`
	Notes            map[string]string `json:"notes"`
}

func (p *razorpayProvider) listOrderPayments(ctx context.Context, gatewayOrderID string) ([]razorpayPaymentEntity, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/v1/orders/"+url.PathEscape(gatewayOrderID)+"/payments", nil)
	if err != nil {
		return nil, err
	}
	httpReq.SetBasicAuth(p.keyID, p.keySecret)
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("razorpay order payments status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var res struct {
		Items []razorpayPaymentEntity `json:"items"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Items, nil
}

func (p *razorpayProvider) FetchLatestFailure(ctx context.Context, gatewayOrderID string) (*PaymentFailureDetails, error) {
	if strings.TrimSpace(gatewayOrderID) == "" {
		return nil, nil
	}
	payments, err := p.listOrderPayments(ctx, strings.TrimSpace(gatewayOrderID))
	if err != nil {
		return nil, err
	}
	var latest *PaymentFailureDetails
	for _, item := range payments {
		if item.Status == "failed" {
			latest = &PaymentFailureDetails{
				PaymentID:        item.ID,
				Method:           item.Method,
				Status:           item.Status,
				ErrorCode:        item.ErrorCode,
				ErrorReason:      item.ErrorReason,
				ErrorSource:      item.ErrorSource,
				ErrorStep:        item.ErrorStep,
				ErrorDescription: item.ErrorDescription,
			}
		}
	}
	return latest, nil
}

func (p *razorpayProvider) ParseWebhook(providerName string, headers http.Header, rawBody []byte) (WebhookEvent, error) {
	if !strings.EqualFold(strings.TrimSpace(providerName), ProviderRazorpay) {
		return WebhookEvent{}, fmt.Errorf("%w: webhook provider mismatch", ErrUnsupportedProvider)
	}
	sig := strings.TrimSpace(headers.Get("X-Razorpay-Signature"))
	if sig == "" {
		return WebhookEvent{}, ErrInvalidSignature
	}
	mac := hmac.New(sha256.New, []byte(p.webhookSecret))
	mac.Write(rawBody)
	expectedHex := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(strings.ToLower(sig)), []byte(expectedHex)) {
		return WebhookEvent{}, ErrInvalidSignature
	}

	var envelope struct {
		Event   string `json:"event"`
		Payload struct {
			Payment struct {
				Entity razorpayPaymentEntity `json:"entity"`
			} `json:"payment"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(rawBody, &envelope); err != nil {
		return WebhookEvent{}, err
	}
	ent := envelope.Payload.Payment.Entity
	status := "IGNORE"
	var fail *PaymentFailureDetails
	switch envelope.Event {
	case "payment.captured", "order.paid":
		status = "PAID"
	case "payment.failed":
		status = "FAILED"
		fail = &PaymentFailureDetails{
			PaymentID:        ent.ID,
			Method:           ent.Method,
			Status:           ent.Status,
			ErrorCode:        ent.ErrorCode,
			ErrorReason:      ent.ErrorReason,
			ErrorSource:      ent.ErrorSource,
			ErrorStep:        ent.ErrorStep,
			ErrorDescription: ent.ErrorDescription,
		}
	}
	return WebhookEvent{
		EventID:        headers.Get("X-Razorpay-Event-Id"),
		Provider:       ProviderRazorpay,
		OrderID:        ent.Notes["order_id"],
		GatewayOrderID: ent.OrderID,
		PaymentID:      ent.ID,
		AmountPaise:    ent.Amount,
		Currency:       ent.Currency,
		Method:         ent.Method,
		Status:         status,
		Failure:        fail,
	}, nil
}

// --- Cashfree Adapter (PG API v2023-08-01) ---

type cashfreeProvider struct {
	appID         string
	secretKey     string
	webhookSecret string
	env           string // sandbox | production
	baseURL       string
	client        *http.Client
}

func (p *cashfreeProvider) Name() string  { return ProviderCashfree }
func (p *cashfreeProvider) Enabled() bool { return true }
func (p *cashfreeProvider) ClientConfig() ClientPublicConfig {
	mode := "sandbox"
	if p.env == "production" {
		mode = "live"
	}
	return ClientPublicConfig{
		Provider: ProviderCashfree,
		Enabled:  true,
		Mode:     mode,
		Env:      p.env,
		Currency: "INR",
	}
}

func (p *cashfreeProvider) CreateOrder(ctx context.Context, req CreateOrderRequest) (PaymentSession, error) {
	if req.AmountPaise <= 0 {
		return PaymentSession{}, errors.New("order amount must be positive")
	}
	custID := strings.TrimSpace(req.CustomerID)
	if custID == "" {
		custID = "cust_" + req.OrderID
	}
	phone := sanitizeDigits(req.CustomerPhone)
	if len(phone) < 10 {
		phone = "9999999999"
	} else if len(phone) > 10 {
		phone = phone[len(phone)-10:]
	}
	email := strings.TrimSpace(req.CustomerEmail)
	if email == "" {
		email = "customer@khataerp.local"
	}
	amountRupees := math.Round(float64(req.AmountPaise)) / 100.0
	bodyMap := map[string]any{
		"order_id":       req.OrderID,
		"order_amount":   amountRupees,
		"order_currency": "INR",
		"customer_details": map[string]string{
			"customer_id":    custID,
			"customer_name":  strings.TrimSpace(req.CustomerName),
			"customer_phone": phone,
			"customer_email": email,
		},
		"order_note": fmt.Sprintf("Order %s", req.OrderNumber),
	}
	if strings.TrimSpace(req.ReturnURL) != "" {
		bodyMap["order_meta"] = map[string]string{"return_url": strings.TrimSpace(req.ReturnURL)}
	}
	rawBody, err := json.Marshal(bodyMap)
	if err != nil {
		return PaymentSession{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/pg/orders", bytes.NewReader(rawBody))
	if err != nil {
		return PaymentSession{}, err
	}
	p.applyHeaders(httpReq)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return PaymentSession{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return PaymentSession{}, fmt.Errorf("cashfree create order status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var out struct {
		OrderID          string `json:"order_id"`
		CFOrderID        string `json:"cf_order_id"`
		PaymentSessionID string `json:"payment_session_id"`
	}
	if err := json.Unmarshal(respBytes, &out); err != nil || out.PaymentSessionID == "" {
		return PaymentSession{}, errors.New("invalid cashfree order response")
	}
	gwOrdID := out.OrderID
	if gwOrdID == "" {
		gwOrdID = req.OrderID
	}
	return PaymentSession{
		Provider:         ProviderCashfree,
		GatewayOrderID:   gwOrdID,
		PaymentSessionID: out.PaymentSessionID,
		Env:              p.env,
		AmountPaise:      req.AmountPaise,
		Currency:         "INR",
		OrderID:          req.OrderID,
	}, nil
}

func (p *cashfreeProvider) VerifyPayment(ctx context.Context, req VerifyRequest) (VerifyResult, error) {
	gwOrdID := strings.TrimSpace(req.GatewayOrderID)
	if gwOrdID == "" {
		gwOrdID = strings.TrimSpace(req.OrderID)
	}
	if gwOrdID == "" {
		return VerifyResult{}, errors.New("gateway_order_id is required")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/pg/orders/"+url.PathEscape(gwOrdID), nil)
	if err != nil {
		return VerifyResult{}, err
	}
	p.applyHeaders(httpReq)

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return VerifyResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return VerifyResult{}, fmt.Errorf("cashfree verify order status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var out struct {
		OrderID     string  `json:"order_id"`
		CFOrderID   string  `json:"cf_order_id"`
		OrderStatus string  `json:"order_status"`
		OrderAmount float64 `json:"order_amount"`
	}
	if err := json.Unmarshal(respBytes, &out); err != nil {
		return VerifyResult{}, err
	}
	if !strings.EqualFold(out.OrderStatus, "PAID") {
		fail, _ := p.FetchLatestFailure(ctx, gwOrdID)
		if fail != nil {
			return VerifyResult{}, &PaymentFailureError{Details: fail, Err: ErrPaymentNotPaid}
		}
		return VerifyResult{}, fmt.Errorf("%w (status=%s)", ErrPaymentNotPaid, out.OrderStatus)
	}
	if req.ExpectedAmountPaise > 0 {
		gotPaise := int64(math.Round(out.OrderAmount * 100.0))
		if gotPaise != req.ExpectedAmountPaise {
			return VerifyResult{}, fmt.Errorf("cashfree amount mismatch: got %d paise, expected %d", gotPaise, req.ExpectedAmountPaise)
		}
	}
	payID := strings.TrimSpace(req.PaymentID)
	if payID == "" {
		payID = out.CFOrderID
	}
	if payID == "" {
		payID = gwOrdID
	}
	return VerifyResult{
		Verified:       true,
		Provider:       ProviderCashfree,
		GatewayOrderID: gwOrdID,
		PaymentID:      payID,
		Status:         "PAID_ONLINE",
	}, nil
}

func (p *cashfreeProvider) FetchLatestFailure(ctx context.Context, gatewayOrderID string) (*PaymentFailureDetails, error) {
	if strings.TrimSpace(gatewayOrderID) == "" {
		return nil, nil
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/pg/orders/"+url.PathEscape(strings.TrimSpace(gatewayOrderID))+"/payments", nil)
	if err != nil {
		return nil, err
	}
	p.applyHeaders(httpReq)
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, nil
	}
	var items []struct {
		CFPaymentID    any    `json:"cf_payment_id"`
		PaymentStatus  string `json:"payment_status"`
		PaymentGroup   string `json:"payment_group"`
		PaymentMessage string `json:"payment_message"`
		ErrorDetails   *struct {
			ErrorCode        string `json:"error_code"`
			ErrorDescription string `json:"error_description"`
			ErrorReason      string `json:"error_reason"`
			ErrorSource      string `json:"error_source"`
		} `json:"error_details"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, nil
	}
	var latest *PaymentFailureDetails
	for _, item := range items {
		st := strings.ToUpper(strings.TrimSpace(item.PaymentStatus))
		if st == "FAILED" || st == "USER_DROPPED" || st == "CANCELLED" {
			d := &PaymentFailureDetails{
				Method:           item.PaymentGroup,
				Status:           st,
				ErrorDescription: item.PaymentMessage,
			}
			if item.CFPaymentID != nil {
				d.PaymentID = fmt.Sprintf("%v", item.CFPaymentID)
			}
			if item.ErrorDetails != nil {
				d.ErrorCode = item.ErrorDetails.ErrorCode
				d.ErrorReason = item.ErrorDetails.ErrorReason
				d.ErrorSource = item.ErrorDetails.ErrorSource
				if item.ErrorDetails.ErrorDescription != "" {
					d.ErrorDescription = item.ErrorDetails.ErrorDescription
				}
			}
			latest = d
		}
	}
	return latest, nil
}

func (p *cashfreeProvider) ParseWebhook(providerName string, headers http.Header, rawBody []byte) (WebhookEvent, error) {
	if !strings.EqualFold(strings.TrimSpace(providerName), ProviderCashfree) {
		return WebhookEvent{}, fmt.Errorf("%w: webhook provider mismatch", ErrUnsupportedProvider)
	}
	ts := strings.TrimSpace(headers.Get("x-webhook-timestamp"))
	sig := strings.TrimSpace(headers.Get("x-webhook-signature"))
	if ts == "" || sig == "" {
		return WebhookEvent{}, ErrInvalidSignature
	}
	if tsNum, err := strconv.ParseInt(ts, 10, 64); err != nil {
		return WebhookEvent{}, ErrInvalidSignature
	} else {
		var tsTime time.Time
		if tsNum > 1e11 {
			tsTime = time.UnixMilli(tsNum).UTC()
		} else {
			tsTime = time.Unix(tsNum, 0).UTC()
		}
		skew := time.Now().UTC().Sub(tsTime)
		if skew < -15*time.Minute || skew > 15*time.Minute {
			return WebhookEvent{}, fmt.Errorf("%w: webhook timestamp outside tolerance window", ErrInvalidSignature)
		}
	}
	mac := hmac.New(sha256.New, []byte(p.webhookSecret))
	mac.Write([]byte(ts))
	mac.Write(rawBody)
	expectedB64 := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expectedB64)) {
		return WebhookEvent{}, ErrInvalidSignature
	}

	var envelope struct {
		Type string `json:"type"`
		Data struct {
			Order struct {
				OrderID       string  `json:"order_id"`
				OrderAmount   float64 `json:"order_amount"`
				OrderCurrency string  `json:"order_currency"`
			} `json:"order"`
			Payment struct {
				CFPaymentID     any     `json:"cf_payment_id"`
				PaymentStatus   string  `json:"payment_status"`
				PaymentGroup    string  `json:"payment_group"`
				PaymentMessage  string  `json:"payment_message"`
				PaymentAmount   float64 `json:"payment_amount"`
				PaymentCurrency string  `json:"payment_currency"`
			} `json:"payment"`
			ErrorDetails *struct {
				ErrorCode        string `json:"error_code"`
				ErrorDescription string `json:"error_description"`
				ErrorReason      string `json:"error_reason"`
				ErrorSource      string `json:"error_source"`
			} `json:"error_details"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rawBody, &envelope); err != nil {
		return WebhookEvent{}, err
	}
	payID := ""
	if envelope.Data.Payment.CFPaymentID != nil {
		payID = fmt.Sprintf("%v", envelope.Data.Payment.CFPaymentID)
	}
	status := "IGNORE"
	var fail *PaymentFailureDetails
	switch envelope.Type {
	case "PAYMENT_SUCCESS_WEBHOOK":
		status = "PAID"
	case "PAYMENT_FAILED_WEBHOOK", "PAYMENT_USER_DROPPED_WEBHOOK":
		status = "FAILED"
		fail = &PaymentFailureDetails{
			PaymentID:        payID,
			Method:           envelope.Data.Payment.PaymentGroup,
			Status:           envelope.Data.Payment.PaymentStatus,
			ErrorDescription: envelope.Data.Payment.PaymentMessage,
		}
		if envelope.Type == "PAYMENT_USER_DROPPED_WEBHOOK" && fail.ErrorSource == "" {
			fail.ErrorSource = "customer"
			fail.ErrorReason = "user_dropped"
		}
		if envelope.Data.ErrorDetails != nil {
			fail.ErrorCode = envelope.Data.ErrorDetails.ErrorCode
			fail.ErrorReason = envelope.Data.ErrorDetails.ErrorReason
			fail.ErrorSource = envelope.Data.ErrorDetails.ErrorSource
			if envelope.Data.ErrorDetails.ErrorDescription != "" {
				fail.ErrorDescription = envelope.Data.ErrorDetails.ErrorDescription
			}
		}
	}
	amt := envelope.Data.Payment.PaymentAmount
	if amt <= 0 {
		amt = envelope.Data.Order.OrderAmount
	}
	curr := strings.TrimSpace(envelope.Data.Payment.PaymentCurrency)
	if curr == "" {
		curr = strings.TrimSpace(envelope.Data.Order.OrderCurrency)
	}
	return WebhookEvent{
		EventID:        ts + ":" + envelope.Data.Order.OrderID,
		Provider:       ProviderCashfree,
		OrderID:        envelope.Data.Order.OrderID,
		GatewayOrderID: envelope.Data.Order.OrderID,
		PaymentID:      payID,
		AmountPaise:    int64(math.Round(amt * 100.0)),
		Currency:       curr,
		Method:         envelope.Data.Payment.PaymentGroup,
		Status:         status,
		Failure:        fail,
	}, nil
}

func (p *cashfreeProvider) applyHeaders(req *http.Request) {
	req.Header.Set("x-client-id", p.appID)
	req.Header.Set("x-client-secret", p.secretKey)
	req.Header.Set("x-api-version", cashfreeAPIVersion)
}

func sanitizeDigits(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
