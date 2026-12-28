package payment_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/payment"
)

func TestPaymentProvider_RazorpayOrderVerifyAndWebhook(t *testing.T) {
	mockRzp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/orders" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "rzp_test_123" || pass != "rzp_sec_abc" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["amount"] != float64(42000) || body["receipt"] != "ord_1" {
			t.Fatalf("unexpected razorpay order payload: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":       "order_Rzp999",
			"amount":   42000,
			"currency": "INR",
		})
	}))
	defer mockRzp.Close()

	p, err := payment.NewProvider(payment.Config{
		Provider:              "razorpay",
		RazorpayKeyID:         "rzp_test_123",
		RazorpayKeySecret:     "rzp_sec_abc",
		RazorpayWebhookSecret: "wh_sec_xyz",
		RazorpayAPIBaseURL:    mockRzp.URL,
	}, nil)
	if err != nil || !p.Enabled() || p.Name() != "razorpay" {
		t.Fatalf("NewProvider failed: p=%v err=%v", p, err)
	}

	sess, err := p.CreateOrder(context.Background(), payment.CreateOrderRequest{
		OrderID: "ord_1", OrderNumber: "ORD-1", TenantID: "ten_1", AmountPaise: 42000,
	})
	if err != nil || sess.GatewayOrderID != "order_Rzp999" || sess.KeyID != "rzp_test_123" {
		t.Fatalf("CreateOrder failed: sess=%+v err=%v", sess, err)
	}

	// Sign valid signature
	mac := hmac.New(sha256.New, []byte("rzp_sec_abc"))
	mac.Write([]byte("order_Rzp999|pay_Rzp111"))
	sig := hex.EncodeToString(mac.Sum(nil))

	res, err := p.VerifyPayment(context.Background(), payment.VerifyRequest{
		OrderID: "ord_1", ExpectedAmountPaise: 42000, GatewayOrderID: "order_Rzp999",
		PaymentID: "pay_Rzp111", Signature: sig,
	})
	if err != nil || !res.Verified || res.PaymentID != "pay_Rzp111" {
		t.Fatalf("VerifyPayment failed: res=%+v err=%v", res, err)
	}
	if _, err := p.VerifyPayment(context.Background(), payment.VerifyRequest{
		OrderID: "ord_1", GatewayOrderID: "order_Rzp999", PaymentID: "pay_Rzp111", Signature: "tampered",
	}); err == nil {
		t.Fatalf("expected signature tamper rejection")
	}

	whPayload := []byte(`{"event":"payment.captured","payload":{"payment":{"entity":{"id":"pay_Rzp111","order_id":"order_Rzp999","notes":{"order_id":"ord_1"}}}}}`)
	whMac := hmac.New(sha256.New, []byte("wh_sec_xyz"))
	whMac.Write(whPayload)
	hdr := http.Header{}
	hdr.Set("X-Razorpay-Signature", hex.EncodeToString(whMac.Sum(nil)))
	hdr.Set("X-Razorpay-Event-Id", "evt_1")

	evt, err := p.ParseWebhook("razorpay", hdr, whPayload)
	if err != nil || evt.Status != "PAID" || evt.OrderID != "ord_1" {
		t.Fatalf("ParseWebhook failed: evt=%+v err=%v", evt, err)
	}
}

func TestPaymentProvider_CashfreeOrderVerifyAndWebhook(t *testing.T) {
	mockCF := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-client-id") != "cf_app_1" || r.Header.Get("x-client-secret") != "cf_sec_1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/pg/orders" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id":           "ord_2",
				"cf_order_id":        "1234567",
				"payment_session_id": "session_abc123",
			})
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/pg/orders/ord_2" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id":     "ord_2",
				"cf_order_id":  "1234567",
				"order_status": "PAID",
				"order_amount": 420.00,
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockCF.Close()

	p, err := payment.NewProvider(payment.Config{
		Provider:              "cashfree",
		CashfreeAppID:         "cf_app_1",
		CashfreeSecretKey:     "cf_sec_1",
		CashfreeWebhookSecret: "cf_wh_1",
		CashfreeEnv:           "sandbox",
		CashfreeAPIBaseURL:    mockCF.URL,
	}, nil)
	if err != nil || !p.Enabled() || p.Name() != "cashfree" {
		t.Fatalf("NewProvider cashfree failed: p=%v err=%v", p, err)
	}

	sess, err := p.CreateOrder(context.Background(), payment.CreateOrderRequest{
		OrderID: "ord_2", OrderNumber: "ORD-2", AmountPaise: 42000, CustomerPhone: "+919876543210",
	})
	if err != nil || sess.PaymentSessionID != "session_abc123" || sess.Env != "sandbox" {
		t.Fatalf("Cashfree CreateOrder failed: sess=%+v err=%v", sess, err)
	}

	res, err := p.VerifyPayment(context.Background(), payment.VerifyRequest{
		OrderID: "ord_2", ExpectedAmountPaise: 42000, GatewayOrderID: "ord_2",
	})
	if err != nil || !res.Verified || res.PaymentID != "1234567" {
		t.Fatalf("Cashfree VerifyPayment failed: res=%+v err=%v", res, err)
	}

	ts := strconv.FormatInt(time.Now().UTC().UnixMilli(), 10)
	whBody := []byte(`{"type":"PAYMENT_SUCCESS_WEBHOOK","data":{"order":{"order_id":"ord_2"},"payment":{"cf_payment_id":998877,"payment_status":"SUCCESS"}}}`)
	mac := hmac.New(sha256.New, []byte("cf_wh_1"))
	mac.Write([]byte(ts))
	mac.Write(whBody)
	hdr := http.Header{}
	hdr.Set("x-webhook-timestamp", ts)
	hdr.Set("x-webhook-signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))

	evt, err := p.ParseWebhook("cashfree", hdr, whBody)
	if err != nil || evt.Status != "PAID" || evt.OrderID != "ord_2" || evt.PaymentID != "998877" {
		t.Fatalf("Cashfree ParseWebhook failed: evt=%+v err=%v", evt, err)
	}
}

func TestPaymentProvider_FailureTracebackExtraction(t *testing.T) {
	mockRzp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/orders/order_fail_1/payments" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":                "pay_fail_upi",
						"status":            "failed",
						"method":            "upi",
						"error_code":        "BAD_REQUEST_ERROR",
						"error_reason":      "insufficient_funds",
						"error_source":      "customer",
						"error_step":        "payment_authorization",
						"error_description": "Your UPI account has insufficient balance.",
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockRzp.Close()

	rzp, err := payment.NewProvider(payment.Config{
		Provider: "razorpay", RazorpayKeyID: "rzp_test_1", RazorpayKeySecret: "sec_1",
		RazorpayWebhookSecret: "wh_1", RazorpayAPIBaseURL: mockRzp.URL,
	}, nil)
	if err != nil {
		t.Fatalf("NewProvider razorpay: %v", err)
	}

	details, err := rzp.FetchLatestFailure(context.Background(), "order_fail_1")
	if err != nil || details == nil || details.ErrorSource != "customer" || details.ErrorReason != "insufficient_funds" {
		t.Fatalf("Razorpay FetchLatestFailure mismatch: details=%+v err=%v", details, err)
	}
	_, verErr := rzp.VerifyPayment(context.Background(), payment.VerifyRequest{
		OrderID: "ord_1", GatewayOrderID: "order_fail_1",
	})
	var pErr *payment.PaymentFailureError
	if !errors.As(verErr, &pErr) || pErr.Details == nil || !strings.Contains(verErr.Error(), "insufficient balance") {
		t.Fatalf("expected PaymentFailureError with customer balance message, got %v", verErr)
	}

	mockCF := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/pg/orders/cf_fail_1":
			_ = json.NewEncoder(w).Encode(map[string]any{"order_id": "cf_fail_1", "order_status": "ACTIVE", "order_amount": 100.0})
		case "/pg/orders/cf_fail_1/payments":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"cf_payment_id":   "991122",
					"payment_status":  "FAILED",
					"payment_group":   "net_banking",
					"payment_message": "Bank server unavailable",
					"error_details": map[string]any{
						"error_code":        "BANK_DOWN",
						"error_reason":      "bank_server_busy",
						"error_source":      "bank",
						"error_description": "Issuing bank server is temporarily down.",
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockCF.Close()

	cf, err := payment.NewProvider(payment.Config{
		Provider: "cashfree", CashfreeAppID: "cf_id", CashfreeSecretKey: "cf_sec",
		CashfreeWebhookSecret: "cf_wh", CashfreeEnv: "sandbox", CashfreeAPIBaseURL: mockCF.URL,
	}, nil)
	if err != nil {
		t.Fatalf("NewProvider cashfree: %v", err)
	}

	_, cfVerErr := cf.VerifyPayment(context.Background(), payment.VerifyRequest{
		OrderID: "cf_fail_1", GatewayOrderID: "cf_fail_1",
	})
	var cfFailErr *payment.PaymentFailureError
	if !errors.As(cfVerErr, &cfFailErr) || cfFailErr.Details == nil || cfFailErr.Details.ErrorSource != "bank" || cfFailErr.Details.ErrorReason != "bank_server_busy" {
		t.Fatalf("Cashfree VerifyPayment failure extraction mismatch: %v", cfVerErr)
	}

	ts := strconv.FormatInt(time.Now().UTC().UnixMilli(), 10)
	whBody := []byte(`{"type":"PAYMENT_FAILED_WEBHOOK","data":{"order":{"order_id":"cf_fail_1"},"payment":{"cf_payment_id":991122,"payment_status":"FAILED","payment_group":"upi","payment_message":"Bank timeout"},"error_details":{"error_code":"ISSUER_TIMEOUT","error_reason":"bank_timeout","error_source":"bank","error_description":"UPI PSP bank timed out"}}}`)
	mac := hmac.New(sha256.New, []byte("cf_wh"))
	mac.Write([]byte(ts))
	mac.Write(whBody)
	hdr := http.Header{}
	hdr.Set("x-webhook-timestamp", ts)
	hdr.Set("x-webhook-signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))

	evt, err := cf.ParseWebhook("cashfree", hdr, whBody)
	if err != nil || evt.Status != "FAILED" || evt.Failure == nil || evt.Failure.ErrorSource != "bank" || evt.Failure.ErrorCode != "ISSUER_TIMEOUT" {
		t.Fatalf("Cashfree failed webhook parse mismatch: evt=%+v err=%v", evt, err)
	}
}
