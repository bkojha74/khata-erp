package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/storage"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
)

var (
	ErrInvalidChannel = errors.New("unsupported notification channel; expected WHATSAPP, SMS, EMAIL, or IN_APP")
	ErrEmptyRecipient = errors.New("recipient is required")
)

type AuditFilter struct {
	TenantID   string
	EntityType string
	TxnID      string
	Limit      int
}

type Repository interface {
	Append(ctx context.Context, evt audit.Event) error
	LastHash(ctx context.Context, tenantID string) (string, error)
	Query(ctx context.Context, filter AuditFilter) ([]audit.Event, error)
}

type NotificationRepository interface {
	SaveNotification(ctx context.Context, rec NotificationReceipt) error
	ListNotifications(ctx context.Context, tenantID, channel string, limit int) ([]NotificationReceipt, error)
}

type TenantLister interface {
	DistinctTenants(ctx context.Context) ([]string, error)
}

type NotificationChannel string

const (
	ChannelWhatsApp NotificationChannel = "WHATSAPP"
	ChannelSMS      NotificationChannel = "SMS"
	ChannelEmail    NotificationChannel = "EMAIL"
	ChannelInApp    NotificationChannel = "IN_APP"
)

type ReminderInput struct {
	Channel    NotificationChannel `json:"channel"`
	Recipient  string              `json:"recipient"`
	CustomerID string              `json:"customer_id"`
	Message    string              `json:"message"`
}

type NotificationReceipt struct {
	NotificationID string              `json:"notification_id" bson:"_id"`
	TenantID       string              `json:"tenant_id" bson:"tenant_id"`
	Channel        NotificationChannel `json:"channel" bson:"channel"`
	Recipient      string              `json:"recipient" bson:"recipient"`
	CustomerID     string              `json:"customer_id" bson:"customer_id"`
	Message        string              `json:"message" bson:"message"`
	Status         string              `json:"status" bson:"status"`
	ErrorMessage   string              `json:"error_message,omitempty" bson:"error_message,omitempty"`
	TraceID        string              `json:"trace_id" bson:"trace_id"`
	SentAt         time.Time           `json:"sent_at" bson:"sent_at"`
}

type NotificationSender interface {
	Send(ctx context.Context, rec NotificationReceipt) error
}

type MemoryNotificationSender struct {
	mu       sync.RWMutex
	Receipts []NotificationReceipt
}

func NewMemoryNotificationSender() *MemoryNotificationSender {
	return &MemoryNotificationSender{}
}

func (m *MemoryNotificationSender) Send(_ context.Context, rec NotificationReceipt) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Receipts = append(m.Receipts, rec)
	return nil
}

// TwilioConfig configures direct Twilio REST API dispatch for SMS and WhatsApp notifications.
type TwilioConfig struct {
	AccountSID         string
	AuthToken          string
	FromSMS            string
	FromWhatsApp       string
	DefaultCountryCode string
	APIBaseURL         string
}

// WebhookNotificationSender dispatches notifications to configured HTTP webhook providers
// or Twilio REST API (SMS/WhatsApp), falling back to structured logging when unconfigured.
type WebhookNotificationSender struct {
	ChannelURLs map[NotificationChannel]string
	BearerToken string
	Twilio      TwilioConfig
	Client      *http.Client
	Logger      *slog.Logger
}

func formatTwilioE164(raw, defaultCountry string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(trimmed), "whatsapp:") {
		trimmed = strings.TrimSpace(trimmed[len("whatsapp:"):])
	}
	hasPlus := strings.HasPrefix(trimmed, "+")
	var digits strings.Builder
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if d == "" {
		return trimmed
	}
	if hasPlus {
		return "+" + d
	}
	if len(d) == 10 {
		cc := strings.TrimSpace(defaultCountry)
		if cc == "" {
			cc = "+91"
		}
		if !strings.HasPrefix(cc, "+") {
			cc = "+" + cc
		}
		return cc + d
	}
	return "+" + d
}

func (w *WebhookNotificationSender) sendTwilio(ctx context.Context, rec NotificationReceipt, from string, isWhatsApp bool) error {
	sid := strings.TrimSpace(w.Twilio.AccountSID)
	tok := strings.TrimSpace(w.Twilio.AuthToken)
	base := strings.TrimRight(strings.TrimSpace(w.Twilio.APIBaseURL), "/")
	if base == "" {
		base = "https://api.twilio.com"
	}
	toE164 := formatTwilioE164(rec.Recipient, w.Twilio.DefaultCountryCode)
	fromAddr := strings.TrimSpace(from)
	toAddr := toE164
	if isWhatsApp {
		if !strings.HasPrefix(strings.ToLower(fromAddr), "whatsapp:") {
			fromAddr = "whatsapp:" + formatTwilioE164(fromAddr, w.Twilio.DefaultCountryCode)
		}
		toAddr = "whatsapp:" + toE164
	} else {
		fromAddr = formatTwilioE164(fromAddr, w.Twilio.DefaultCountryCode)
	}

	form := url.Values{}
	form.Set("To", toAddr)
	form.Set("From", fromAddr)
	form.Set("Body", rec.Message)

	endpoint := fmt.Sprintf("%s/2010-04-01/Accounts/%s/Messages.json", base, url.PathEscape(sid))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.SetBasicAuth(sid, tok)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := w.Client
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		rawErr, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("twilio %s returned status %d: %s", rec.Channel, resp.StatusCode, strings.TrimSpace(string(rawErr)))
	}
	return nil
}

func (w *WebhookNotificationSender) Send(ctx context.Context, rec NotificationReceipt) error {
	endpoint := strings.TrimSpace(w.ChannelURLs[rec.Channel])
	if endpoint == "" {
		if strings.TrimSpace(w.Twilio.AccountSID) != "" && strings.TrimSpace(w.Twilio.AuthToken) != "" {
			if rec.Channel == ChannelSMS && strings.TrimSpace(w.Twilio.FromSMS) != "" {
				return w.sendTwilio(ctx, rec, w.Twilio.FromSMS, false)
			}
			if rec.Channel == ChannelWhatsApp && strings.TrimSpace(w.Twilio.FromWhatsApp) != "" {
				return w.sendTwilio(ctx, rec, w.Twilio.FromWhatsApp, true)
			}
		}
		if w.Logger != nil {
			w.Logger.Info("notification dispatched (log fallback)",
				"channel", rec.Channel,
				"tenant_id", rec.TenantID,
				"notification_id", rec.NotificationID,
			)
		}
		return nil
	}
	payload, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	client := w.Client
	if client == nil {
		client = &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if w.BearerToken != "" {
		req.Header.Set("Authorization", "Bearer "+w.BearerToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("notification provider %s returned status %d", rec.Channel, resp.StatusCode)
	}
	return nil
}

type Service struct {
	repo        Repository
	sender      NotificationSender
	txRunner    db.TxRunner
	uploader    storage.ObjectUploader
	wormBucket  string
	chainMu     sync.Mutex
	tenantLocks map[string]*sync.Mutex
}

func NewService(repo Repository, sender NotificationSender) *Service {
	return &Service{
		repo:        repo,
		sender:      sender,
		tenantLocks: make(map[string]*sync.Mutex),
	}
}

func (s *Service) WithTxRunner(runner db.TxRunner) *Service {
	s.txRunner = runner
	return s
}

func (s *Service) WithWORMArchiver(uploader storage.ObjectUploader, bucket string) *Service {
	s.uploader = uploader
	s.wormBucket = strings.TrimSpace(bucket)
	return s
}

func (s *Service) lockTenantChain(tenantID string) func() {
	s.chainMu.Lock()
	mu, ok := s.tenantLocks[tenantID]
	if !ok {
		mu = &sync.Mutex{}
		s.tenantLocks[tenantID] = mu
	}
	s.chainMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

// RecordEvent seals an audit event into the tenant's append-only hash chain.
func (s *Service) RecordEvent(ctx context.Context, evt audit.Event) (audit.Event, error) {
	sc, scErr := tenant.FromContext(ctx)
	if evt.TenantID == "" {
		if scErr != nil {
			return audit.Event{}, scErr
		}
		evt.TenantID = sc.TenantID
	} else if scErr == nil && evt.TenantID != sc.TenantID && sc.PlatformRole != "SOFTWARE_MANAGER" && sc.RoleName != "SYSTEM" && sc.RoleName != "SYSTEM_WEBHOOK" {
		return audit.Event{}, errors.New("cross-tenant audit event rejected")
	}
	if scErr == nil {
		if evt.BranchID == "" {
			evt.BranchID = sc.BranchID
		}
		if evt.ActorID == "" {
			evt.ActorID = sc.ActorID
		}
		if evt.TraceID == "" {
			evt.TraceID = sc.TraceID
		}
	}
	if evt.AuditID == "" {
		evt.AuditID = ulid.New()
	}
	if evt.TimestampUTC.IsZero() {
		evt.TimestampUTC = time.Now().UTC()
	}
	evt.TimestampUTC = evt.TimestampUTC.UTC().Truncate(time.Millisecond)
	evt.BeforeState = redactAuditPII(evt.BeforeState)
	evt.AfterState = redactAuditPII(evt.AfterState)

	unlock := s.lockTenantChain(evt.TenantID)
	defer unlock()

	run := func(opCtx context.Context) error {
		lastHash, err := s.repo.LastHash(opCtx, evt.TenantID)
		if err != nil {
			return err
		}
		// Unconditionally anchor to the authoritative chain head; never accept caller-supplied PrevAuditHash.
		evt.PrevAuditHash = lastHash
		evt.IntegrityHash = audit.ComputeHash(evt)
		return s.repo.Append(opCtx, evt)
	}
	if s.txRunner != nil {
		if err := s.txRunner.WithTransaction(ctx, run); err != nil {
			return audit.Event{}, err
		}
	} else {
		if err := run(ctx); err != nil {
			return audit.Event{}, err
		}
	}
	return evt, nil
}

func (s *Service) ListEvents(ctx context.Context, entityType, txnID string, limit int) ([]audit.Event, error) {
	tenantID, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.Query(ctx, AuditFilter{
		TenantID:   tenantID,
		EntityType: entityType,
		TxnID:      txnID,
		Limit:      limit,
	})
}

func (s *Service) VerifyTenantChain(ctx context.Context) (int, error) {
	return s.VerifyTenantChainWindow(ctx, 0)
}

func (s *Service) VerifyTenantChainWindow(ctx context.Context, limit int) (int, error) {
	tenantID, err := tenant.MustTenantID(ctx)
	if err != nil {
		return 0, err
	}
	events, err := s.repo.Query(ctx, AuditFilter{TenantID: tenantID, Limit: limit})
	if err != nil {
		return 0, err
	}
	if err := audit.VerifyChain(events); err != nil {
		return len(events), err
	}
	return len(events), nil
}

func (s *Service) SendReminder(ctx context.Context, in ReminderInput) (NotificationReceipt, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return NotificationReceipt{}, err
	}
	switch in.Channel {
	case ChannelWhatsApp, ChannelSMS, ChannelEmail, ChannelInApp:
	default:
		return NotificationReceipt{}, fmt.Errorf("%w: %s", ErrInvalidChannel, in.Channel)
	}
	if in.Recipient == "" {
		return NotificationReceipt{}, ErrEmptyRecipient
	}
	if len(in.Message) > 2000 {
		in.Message = in.Message[:2000]
	}

	rec := NotificationReceipt{
		NotificationID: ulid.New(),
		TenantID:       sc.TenantID,
		Channel:        in.Channel,
		Recipient:      in.Recipient,
		CustomerID:     in.CustomerID,
		Message:        in.Message,
		Status:         "DISPATCHED",
		TraceID:        sc.TraceID,
		SentAt:         time.Now().UTC(),
	}
	sendErr := s.sender.Send(ctx, rec)
	// Never persist raw OTP codes in stored notification receipts.
	if strings.Contains(strings.ToLower(rec.Message), "verification otp") {
		rec.Message = "[REDACTED OTP MESSAGE]"
	}
	if sendErr != nil {
		rec.Status = "FAILED"
		rec.ErrorMessage = sendErr.Error()
		if nr, ok := s.repo.(NotificationRepository); ok {
			_ = nr.SaveNotification(ctx, rec)
		}
		return rec, sendErr
	}
	if nr, ok := s.repo.(NotificationRepository); ok {
		if err := nr.SaveNotification(ctx, rec); err != nil {
			return NotificationReceipt{}, err
		}
	}

	evt, err := audit.BuildEvent(ctx, "REMINDER_SENT", "notification", rec.NotificationID, rec.NotificationID, nil, map[string]any{
		"channel":     rec.Channel,
		"customer_id": rec.CustomerID,
	})
	if err == nil {
		_, _ = s.RecordEvent(ctx, evt)
	}
	return rec, nil
}

func (s *Service) ListNotifications(ctx context.Context, channel string, limit int) ([]NotificationReceipt, error) {
	tenantID, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	if nr, ok := s.repo.(NotificationRepository); ok {
		return nr.ListNotifications(ctx, tenantID, channel, limit)
	}
	if mem, ok := s.sender.(*MemoryNotificationSender); ok {
		mem.mu.RLock()
		defer mem.mu.RUnlock()
		var out []NotificationReceipt
		for _, rec := range mem.Receipts {
			if rec.TenantID == tenantID && (channel == "" || string(rec.Channel) == channel) {
				out = append(out, rec)
			}
		}
		return out, nil
	}
	return nil, nil
}

// ArchiveTenantEvents verifies the tenant hash chain and exports an NDJSON batch to GCS WORM storage.
func (s *Service) ArchiveTenantEvents(ctx context.Context, businessDate string) (string, int, error) {
	if s.uploader == nil || s.wormBucket == "" {
		return "", 0, errors.New("worm archive bucket not configured")
	}
	tenantID, err := tenant.MustTenantID(ctx)
	if err != nil {
		return "", 0, err
	}
	events, err := s.repo.Query(ctx, AuditFilter{TenantID: tenantID})
	if err != nil {
		return "", 0, err
	}
	if err := audit.VerifyChain(events); err != nil {
		return "", len(events), err
	}
	if businessDate == "" {
		businessDate = time.Now().UTC().Format("2006-01-02")
	}
	var filtered []audit.Event
	var buf bytes.Buffer
	for _, ev := range events {
		if ev.TimestampUTC.UTC().Format("2006-01-02") == businessDate {
			archiveEv := ev
			archiveEv.IPAddress = ""
			archiveEv.UserAgent = ""
			archiveEv.BeforeState = redactAuditPII(archiveEv.BeforeState)
			archiveEv.AfterState = redactAuditPII(archiveEv.AfterState)
			line, _ := json.Marshal(archiveEv)
			buf.Write(line)
			buf.WriteByte('\n')
			filtered = append(filtered, archiveEv)
		}
	}
	if len(filtered) == 0 {
		return "", 0, nil
	}
	objName := fmt.Sprintf("audit/%s/%s/chain-%s.ndjson", tenantID, businessDate, ulid.New())
	uri, err := s.uploader.UploadObject(ctx, s.wormBucket, objName, "application/x-ndjson", buf.Bytes())
	if err != nil {
		return "", 0, err
	}
	return uri, len(filtered), nil
}

func redactAuditPII(v any) any {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return v
	}
	redactMapKeys(parsed)
	return parsed
}

func redactMapKeys(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			lk := strings.ToLower(k)
			switch lk {
			case "customer_phone", "phone", "customer_email", "email", "delivery_address", "address", "customer_gstin", "gstin", "password", "otp", "secret":
				if s, ok := child.(string); ok && s != "" {
					t[k] = "[REDACTED]"
				}
			default:
				redactMapKeys(child)
			}
		}
	case []any:
		for _, item := range t {
			redactMapKeys(item)
		}
	}
}

// RunWORMArchivalSweep archives audit batches across all active tenants for businessDate.
func (s *Service) RunWORMArchivalSweep(ctx context.Context, businessDate string) (int, error) {
	if s.uploader == nil || s.wormBucket == "" {
		return 0, nil
	}
	tl, ok := s.repo.(TenantLister)
	if !ok {
		return 0, nil
	}
	tenants, err := tl.DistinctTenants(ctx)
	if err != nil {
		return 0, err
	}
	archived := 0
	for _, tid := range tenants {
		tctx := tenant.WithContext(ctx, tenant.SecurityContext{TenantID: tid, ActorID: "worm-archiver", RoleName: "SOFTWARE_MANAGER"})
		if uri, _, err := s.ArchiveTenantEvents(tctx, businessDate); err == nil && uri != "" {
			archived++
		}
	}
	return archived, nil
}

// HandlePubSubEvent seals an outbox audit or domain event delivered via Pub/Sub push.
func (s *Service) HandlePubSubEvent(ctx context.Context, evt outbox.Event) (audit.Event, error) {
	if len(evt.Payload) > 0 {
		var ae audit.Event
		if json.Unmarshal(evt.Payload, &ae) == nil && ae.Action != "" && ae.TenantID != "" {
			return s.RecordEvent(ctx, ae)
		}
	}
	var afterState any
	if len(evt.Payload) > 0 {
		if err := json.Unmarshal(evt.Payload, &afterState); err != nil {
			afterState = string(evt.Payload)
		}
	}
	ae := audit.Event{
		AuditID:      ulid.New(),
		TenantID:     evt.TenantID,
		TraceID:      evt.TraceID,
		TxnID:        evt.TxnID,
		Action:       evt.EventType,
		EntityType:   evt.Topic,
		EntityID:     evt.AggregateID,
		AfterState:   afterState,
		TimestampUTC: time.Now().UTC().Truncate(time.Millisecond),
	}
	return s.RecordEvent(ctx, ae)
}
