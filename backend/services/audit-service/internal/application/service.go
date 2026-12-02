package application

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
)

var (
	ErrInvalidChannel = errors.New("unsupported notification channel; expected WHATSAPP, SMS, or EMAIL")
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

type NotificationChannel string

const (
	ChannelWhatsApp NotificationChannel = "WHATSAPP"
	ChannelSMS      NotificationChannel = "SMS"
	ChannelEmail    NotificationChannel = "EMAIL"
)

type ReminderInput struct {
	Channel    NotificationChannel `json:"channel"`
	Recipient  string              `json:"recipient"`
	CustomerID string              `json:"customer_id"`
	Message    string              `json:"message"`
}

type NotificationReceipt struct {
	NotificationID string              `json:"notification_id"`
	TenantID       string              `json:"tenant_id"`
	Channel        NotificationChannel `json:"channel"`
	Recipient      string              `json:"recipient"`
	CustomerID     string              `json:"customer_id"`
	Message        string              `json:"message"`
	Status         string              `json:"status"`
	TraceID        string              `json:"trace_id"`
	SentAt         time.Time           `json:"sent_at"`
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

type Service struct {
	repo   Repository
	sender NotificationSender
}

func NewService(repo Repository, sender NotificationSender) *Service {
	return &Service{repo: repo, sender: sender}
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
	lastHash, err := s.repo.LastHash(ctx, evt.TenantID)
	if err != nil {
		return audit.Event{}, err
	}
	if evt.PrevAuditHash == "" && lastHash != "" {
		evt.PrevAuditHash = lastHash
	}
	evt.IntegrityHash = audit.ComputeHash(evt)
	if err := s.repo.Append(ctx, evt); err != nil {
		return audit.Event{}, err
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
	tenantID, err := tenant.MustTenantID(ctx)
	if err != nil {
		return 0, err
	}
	events, err := s.repo.Query(ctx, AuditFilter{TenantID: tenantID})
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
	case ChannelWhatsApp, ChannelSMS, ChannelEmail:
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
		return NotificationReceipt{}, err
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
