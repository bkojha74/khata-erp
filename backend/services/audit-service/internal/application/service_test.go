package application_test

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/audit-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/audit-service/internal/application"
)

func TestAuditService_RecordVerifyAndReminder(t *testing.T) {
	sender := application.NewMemoryNotificationSender()
	svc := application.NewService(memory.NewRepo(), sender)

	ctxA := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_A",
		BranchID: "br_1",
		ActorID:  "usr_1",
		RoleName: "TENANT_ADMIN",
		TraceID:  "tr_1",
	})
	ctxB := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_B",
		BranchID: "br_2",
		ActorID:  "usr_2",
		RoleName: "TENANT_ADMIN",
		TraceID:  "tr_2",
	})

	e1, _ := audit.BuildEvent(ctxA, "SALE_FINALIZED", "invoice", "inv_1", "txn_1", nil, map[string]any{"total": 50000})
	if _, err := svc.RecordEvent(ctxA, e1); err != nil {
		t.Fatalf("record e1 failed: %v", err)
	}
	if _, err := svc.SendReminder(ctxA, application.ReminderInput{
		Channel:    application.ChannelWhatsApp,
		Recipient:  "+919876543210",
		CustomerID: "cus_1",
		Message:    "Reminder: ₹500.00 due",
	}); err != nil {
		t.Fatalf("send reminder failed: %v", err)
	}

	// Tenant B must see zero events from Tenant A
	eventsB, err := svc.ListEvents(ctxB, "", "", 50)
	if err != nil || len(eventsB) != 0 {
		t.Fatalf("cross-tenant leakage or query error: len=%d err=%v", len(eventsB), err)
	}

	count, err := svc.VerifyTenantChain(ctxA)
	if err != nil || count != 2 {
		t.Fatalf("expected valid 2-event chain for ten_A, got count=%d err=%v", count, err)
	}
	if len(sender.Receipts) != 1 {
		t.Fatalf("expected 1 dispatched reminder, got %d", len(sender.Receipts))
	}
}

type mockUploader struct {
	bucket string
	object string
	data   []byte
}

func (m *mockUploader) UploadObject(_ context.Context, bucket, objectName, _ string, data []byte) (string, error) {
	m.bucket = bucket
	m.object = objectName
	m.data = append([]byte(nil), data...)
	return "gs://" + bucket + "/" + objectName, nil
}

func TestAuditService_WORMArchival(t *testing.T) {
	svc := application.NewService(memory.NewRepo(), application.NewMemoryNotificationSender())
	up := &mockUploader{}
	svc.WithWORMArchiver(up, "khata-worm-bucket")

	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_worm", ActorID: "usr_1", RoleName: "TENANT_ADMIN", TraceID: "tr_w",
	})
	ev, _ := audit.BuildEvent(ctx, "DAY_CLOSED", "eod", "eod_1", "txn_1", nil, nil)
	if _, err := svc.RecordEvent(ctx, ev); err != nil {
		t.Fatalf("record event failed: %v", err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	uri, count, err := svc.ArchiveTenantEvents(ctx, today)
	if err != nil || count != 1 || !strings.HasPrefix(uri, "gs://khata-worm-bucket/audit/ten_worm/") {
		t.Fatalf("unexpected worm archival result: uri=%q count=%d err=%v", uri, count, err)
	}
}

func TestWebhookNotificationSender_TwilioSMSAndWhatsApp(t *testing.T) {
	type capturedReq struct {
		path string
		auth string
		ct   string
		form url.Values
	}
	var captured []capturedReq
	mockTwilio := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		captured = append(captured, capturedReq{
			path: r.URL.Path,
			auth: r.Header.Get("Authorization"),
			ct:   r.Header.Get("Content-Type"),
			form: r.PostForm,
		})
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"sid":"SM123","status":"queued"}`))
	}))
	defer mockTwilio.Close()

	sender := &application.WebhookNotificationSender{
		Twilio: application.TwilioConfig{
			AccountSID:         "ACtest0000000000000000000000000001",
			AuthToken:          "secret-auth-token",
			FromSMS:            "+15551234567",
			FromWhatsApp:       "whatsapp:+14155238886",
			DefaultCountryCode: "+91",
			APIBaseURL:         mockTwilio.URL,
		},
	}

	if err := sender.Send(context.Background(), application.NotificationReceipt{
		NotificationID: "n_1",
		TenantID:       "marketplace",
		Channel:        application.ChannelSMS,
		Recipient:      "9876543210",
		Message:        "Your Khata-ERP verification OTP is 123456.",
	}); err != nil {
		t.Fatalf("Twilio SMS Send failed: %v", err)
	}

	if err := sender.Send(context.Background(), application.NotificationReceipt{
		NotificationID: "n_2",
		TenantID:       "marketplace",
		Channel:        application.ChannelWhatsApp,
		Recipient:      "+919876543210",
		Message:        "Your Khata-ERP verification OTP is 654321.",
	}); err != nil {
		t.Fatalf("Twilio WhatsApp Send failed: %v", err)
	}

	if len(captured) != 2 {
		t.Fatalf("expected 2 Twilio requests, got %d", len(captured))
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("ACtest0000000000000000000000000001:secret-auth-token"))
	if captured[0].path != "/2010-04-01/Accounts/ACtest0000000000000000000000000001/Messages.json" ||
		captured[0].auth != wantAuth ||
		captured[0].form.Get("To") != "+919876543210" ||
		captured[0].form.Get("From") != "+15551234567" {
		t.Fatalf("unexpected SMS request: %+v", captured[0])
	}
	if captured[1].form.Get("To") != "whatsapp:+919876543210" ||
		captured[1].form.Get("From") != "whatsapp:+14155238886" {
		t.Fatalf("unexpected WhatsApp request: %+v", captured[1])
	}
}

func TestAuditService_SecurityTenantIsolationPIIRedactionAndOTPMasking(t *testing.T) {
	sender := application.NewMemoryNotificationSender()
	svc := application.NewService(memory.NewRepo(), sender)

	ctxA := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_A", BranchID: "br_1", ActorID: "usr_a", RoleName: "CASHIER",
	})
	// 1. Cross-tenant audit injection rejected.
	if _, err := svc.RecordEvent(ctxA, audit.Event{
		TenantID:   "ten_B",
		Action:     "FORGED",
		EntityType: "order",
		EntityID:   "o1",
	}); err == nil {
		t.Fatalf("expected cross-tenant RecordEvent rejection")
	}

	// 2. Authoritative PrevAuditHash ignores spoofed hash and redacts PII fields.
	ev1, err := svc.RecordEvent(ctxA, audit.Event{
		Action:        "ORDER_PLACED",
		EntityType:    "customer_order",
		EntityID:      "ord_1",
		PrevAuditHash: "spoofed_hash",
		AfterState: map[string]any{
			"customer_phone":   "+919876543210",
			"delivery_address": "Secret Home Street",
			"grand_total":      10000,
		},
	})
	if err != nil {
		t.Fatalf("RecordEvent failed: %v", err)
	}
	if ev1.PrevAuditHash == "spoofed_hash" {
		t.Fatalf("expected caller-supplied PrevAuditHash to be ignored")
	}
	afterMap, _ := ev1.AfterState.(map[string]any)
	if afterMap["customer_phone"] != "[REDACTED]" || afterMap["delivery_address"] != "[REDACTED]" {
		t.Fatalf("expected PII keys redacted in audit AfterState, got %+v", afterMap)
	}

	// 3. OTP code redacted from persisted notification receipt.
	rec, err := svc.SendReminder(ctxA, application.ReminderInput{
		Channel:   application.ChannelSMS,
		Recipient: "+919876543210",
		Message:   "Your Khata-ERP verification OTP is 123456. Valid for 5 minutes.",
	})
	if err != nil {
		t.Fatalf("SendReminder failed: %v", err)
	}
	if strings.Contains(rec.Message, "123456") {
		t.Fatalf("expected OTP digits redacted in stored NotificationReceipt, got %q", rec.Message)
	}
}
