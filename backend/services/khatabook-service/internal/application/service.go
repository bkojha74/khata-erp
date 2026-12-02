package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/khatabook-service/internal/domain"
)

var (
	ErrCustomerNotFound = errors.New("customer not found")
	ErrEntryNotFound    = errors.New("khata ledger entry not found")
)

type Repository interface {
	SaveCustomer(ctx context.Context, c domain.Customer) error
	GetCustomer(ctx context.Context, tenantID, customerID string) (domain.Customer, error)
	ListCustomers(ctx context.Context, tenantID, query string) ([]domain.Customer, error)

	AppendEntry(ctx context.Context, e domain.KhataEntry) error
	GetEntry(ctx context.Context, tenantID, entryID string) (domain.KhataEntry, error)
	FindEntryByTxn(ctx context.Context, tenantID, txnID string, src domain.SourceType) (domain.KhataEntry, bool, error)
	ListEntriesByCustomer(ctx context.Context, tenantID, customerID string) ([]domain.KhataEntry, error)
}

type CreateCustomerInput struct {
	Name                string `json:"name"`
	Phone               string `json:"phone"`
	GSTIN               string `json:"gstin,omitempty"`
	StateCode           string `json:"state_code"`
	CreditLimitPaise    int64  `json:"credit_limit_paise"`
	OpeningBalancePaise int64  `json:"opening_balance_paise"`
}

type PostEntryInput struct {
	CustomerID         string            `json:"customer_id"`
	TxnID              string            `json:"txn_id,omitempty"`
	Direction          domain.Direction  `json:"direction"`
	AmountPaise        int64             `json:"amount_paise"`
	SourceType         domain.SourceType `json:"source_type"`
	PaymentMode        string            `json:"payment_mode,omitempty"`
	LinkedInvoiceID    string            `json:"linked_invoice_id,omitempty"`
	Notes              string            `json:"notes,omitempty"`
	EnforceCreditLimit bool              `json:"enforce_credit_limit"`
}

type Service struct {
	repo   Repository
	seq    db.SequenceGenerator
	audit  audit.Publisher
	outbox outbox.Store
}

func NewService(repo Repository, seq db.SequenceGenerator, aud audit.Publisher, ob outbox.Store) *Service {
	return &Service{repo: repo, seq: seq, audit: aud, outbox: ob}
}

func (s *Service) CreateCustomer(ctx context.Context, in CreateCustomerInput) (domain.Customer, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Customer{}, err
	}
	branchID := sc.BranchID
	if branchID == "" {
		branchID = "default"
	}
	c := domain.Customer{
		CustomerID:       ulid.New(),
		TenantID:         sc.TenantID,
		BranchID:         branchID,
		Name:             strings.TrimSpace(in.Name),
		Phone:            strings.TrimSpace(in.Phone),
		GSTIN:            in.GSTIN,
		StateCode:        in.StateCode,
		CreditLimitPaise: in.CreditLimitPaise,
		LastActivityAt:   time.Now().UTC(),
	}
	if err := s.repo.SaveCustomer(ctx, c); err != nil {
		return domain.Customer{}, err
	}
	if in.OpeningBalancePaise > 0 {
		_, _ = s.PostEntry(ctx, PostEntryInput{
			CustomerID:  c.CustomerID,
			Direction:   domain.DirectionDebit,
			AmountPaise: in.OpeningBalancePaise,
			SourceType:  domain.SourceManualGave,
			Notes:       "Opening Balance",
		})
		c, _ = s.repo.GetCustomer(ctx, sc.TenantID, c.CustomerID)
	}
	return c, nil
}

func (s *Service) ListCustomers(ctx context.Context, query string) ([]domain.Customer, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListCustomers(ctx, tid, query)
}

func (s *Service) GetCustomer(ctx context.Context, customerID string) (domain.Customer, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return domain.Customer{}, err
	}
	return s.repo.GetCustomer(ctx, tid, customerID)
}

// PostEntry appends an immutable Khata ledger entry idempotently on (tenant_id, txn_id, source_type).
func (s *Service) PostEntry(ctx context.Context, in PostEntryInput) (domain.KhataEntry, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.KhataEntry{}, err
	}
	if in.TxnID == "" {
		in.TxnID = ulid.New()
	}
	if existing, found, _ := s.repo.FindEntryByTxn(ctx, sc.TenantID, in.TxnID, in.SourceType); found {
		return existing, nil
	}

	cust, err := s.repo.GetCustomer(ctx, sc.TenantID, in.CustomerID)
	if err != nil {
		return domain.KhataEntry{}, err
	}
	if in.EnforceCreditLimit && in.Direction == domain.DirectionDebit && cust.CreditLimitPaise > 0 {
		if cust.CurrentBalancePaise+in.AmountPaise > cust.CreditLimitPaise {
			return domain.KhataEntry{}, domain.ErrCreditLimitExceeded
		}
	}

	entry, err := cust.PostEntry(in.TxnID, in.Direction, in.AmountPaise, in.SourceType, in.PaymentMode, in.Notes, sc.ActorID)
	if err != nil {
		return domain.KhataEntry{}, err
	}
	entry.LinkedInvoiceID = in.LinkedInvoiceID
	if s.seq != nil {
		entry.DocNumber, _ = s.seq.NextDocNumber(ctx, sc.TenantID, "KHT", db.FiscalYearIndia(time.Now().UTC()))
	}

	if err := s.repo.SaveCustomer(ctx, cust); err != nil {
		return domain.KhataEntry{}, err
	}
	if err := s.repo.AppendEntry(ctx, entry); err != nil {
		return domain.KhataEntry{}, err
	}
	if s.audit != nil {
		if evt, err := audit.BuildEvent(ctx, "KHATA_ENTRY_POSTED", "khata_entry", entry.EntryID, entry.TxnID, nil, entry); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
	}
	if s.outbox != nil {
		if obEvt, err := outbox.NewEvent(ctx, "khatabook.entry.posted", "KhataEntryPosted", entry.EntryID, entry.TxnID, entry); err == nil {
			_ = s.outbox.Append(ctx, obEvt)
		}
	}
	return entry, nil
}

// ReverseByTxn reverses a CREDIT_SALE entry idempotently (used by Sale Saga rollback & voids).
func (s *Service) ReverseByTxn(ctx context.Context, origTxnID, reversalTxnID, reason string) (domain.KhataEntry, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.KhataEntry{}, err
	}
	if existing, found, _ := s.repo.FindEntryByTxn(ctx, sc.TenantID, reversalTxnID, domain.SourceReversal); found {
		return existing, nil
	}
	orig, found, err := s.repo.FindEntryByTxn(ctx, sc.TenantID, origTxnID, domain.SourceCreditSale)
	if err != nil || !found {
		return domain.KhataEntry{}, ErrEntryNotFound
	}
	return s.ReverseEntry(ctx, orig.EntryID, reversalTxnID, reason)
}

func (s *Service) ReverseEntry(ctx context.Context, entryID, reversalTxnID, reason string) (domain.KhataEntry, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.KhataEntry{}, err
	}
	if reversalTxnID == "" {
		reversalTxnID = ulid.New()
	}
	orig, err := s.repo.GetEntry(ctx, sc.TenantID, entryID)
	if err != nil {
		return domain.KhataEntry{}, err
	}
	cust, err := s.repo.GetCustomer(ctx, sc.TenantID, orig.CustomerID)
	if err != nil {
		return domain.KhataEntry{}, err
	}
	rev, err := cust.ReverseEntry(orig, reversalTxnID, reason, sc.ActorID)
	if err != nil {
		return domain.KhataEntry{}, err
	}
	if s.seq != nil {
		rev.DocNumber, _ = s.seq.NextDocNumber(ctx, sc.TenantID, "KHT", db.FiscalYearIndia(time.Now().UTC()))
	}
	if err := s.repo.SaveCustomer(ctx, cust); err != nil {
		return domain.KhataEntry{}, err
	}
	if err := s.repo.AppendEntry(ctx, rev); err != nil {
		return domain.KhataEntry{}, err
	}
	if s.audit != nil {
		if evt, err := audit.BuildEvent(ctx, "KHATA_ENTRY_REVERSED", "khata_entry", rev.EntryID, rev.TxnID, orig, rev); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
	}
	return rev, nil
}

func (s *Service) GetCustomerLedger(ctx context.Context, customerID string) ([]domain.KhataEntry, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListEntriesByCustomer(ctx, tid, customerID)
}

func (s *Service) GetCustomerAging(ctx context.Context, customerID string) (domain.AgingSummary, error) {
	entries, err := s.GetCustomerLedger(ctx, customerID)
	if err != nil {
		return domain.AgingSummary{}, err
	}
	return domain.ComputeFIFOaging(customerID, entries, time.Now().UTC()), nil
}
