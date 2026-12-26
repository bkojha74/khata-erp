package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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

// WebhookNotificationSender dispatches notifications to configured HTTP webhook providers
// and falls back to structured logging for unconfigured channels.
type WebhookNotificationSender struct {
	ChannelURLs map[NotificationChannel]string
	BearerToken string
	Client      *http.Client
	Logger      *slog.Logger
}

func (w *WebhookNotificationSender) Send(ctx context.Context, rec NotificationReceipt) error {
	endpoint := strings.TrimSpace(w.ChannelURLs[rec.Channel])
	if endpoint == "" {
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
		client = &http.Client{Timeout: 5 * time.Second}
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
	if evt.TenantID == "" {
		sc, err := tenant.FromContext(ctx)
		if err != nil {
			return audit.Event{}, err
		}
		evt.TenantID = sc.TenantID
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

	unlock := s.lockTenantChain(evt.TenantID)
	defer unlock()

	run := func(opCtx context.Context) error {
		lastHash, err := s.repo.LastHash(opCtx, evt.TenantID)
		if err != nil {
			return err
		}
		if evt.PrevAuditHash == "" && lastHash != "" {
			evt.PrevAuditHash = lastHash
		}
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
	if err := s.sender.Send(ctx, rec); err != nil {
		rec.Status = "FAILED"
		rec.ErrorMessage = err.Error()
		if nr, ok := s.repo.(NotificationRepository); ok {
			_ = nr.SaveNotification(ctx, rec)
		}
		return rec, err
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
			line, _ := json.Marshal(ev)
			buf.Write(line)
			buf.WriteByte('\n')
			filtered = append(filtered, ev)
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
