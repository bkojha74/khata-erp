package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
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

type UpdateCustomerInput struct {
	Name             *string `json:"name,omitempty"`
	Phone            *string `json:"phone,omitempty"`
	GSTIN            *string `json:"gstin,omitempty"`
	StateCode        *string `json:"state_code,omitempty"`
	CreditLimitPaise *int64  `json:"credit_limit_paise,omitempty"`
}

type SalesShiftClient interface {
	RecordShiftCashAdjustment(ctx context.Context, cashKhataCollectedPaise, cashDrawerExpensesPaise int64) error
}

type Service struct {
	repo     Repository
	seq      db.SequenceGenerator
	audit    audit.Publisher
	outbox   outbox.Store
	tx       db.TxRunner
	sales    SalesShiftClient
	blindKey []byte
}

func NewService(repo Repository, seq db.SequenceGenerator, aud audit.Publisher, ob outbox.Store) *Service {
	return &Service{repo: repo, seq: seq, audit: aud, outbox: ob, tx: db.NoopTxRunner{}}
}

func (s *Service) WithTxRunner(tx db.TxRunner) *Service {
	if tx != nil {
		s.tx = tx
	}
	return s
}

func (s *Service) WithSalesClient(c SalesShiftClient) *Service {
	if c != nil {
		s.sales = c
	}
	return s
}

func (s *Service) WithBlindIndexKey(key []byte) *Service {
	s.blindKey = key
	return s
}

func (s *Service) txRunner() db.TxRunner {
	if s.tx == nil {
		return db.NoopTxRunner{}
	}
	return s.tx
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
	phone := strings.TrimSpace(in.Phone)
	c := domain.Customer{
		CustomerID:       ulid.New(),
		TenantID:         sc.TenantID,
		BranchID:         branchID,
		Name:             strings.TrimSpace(in.Name),
		Phone:            phone,
		GSTIN:            in.GSTIN,
		StateCode:        in.StateCode,
		CreditLimitPaise: in.CreditLimitPaise,
		LastActivityAt:   time.Now().UTC(),
	}
	if len(s.blindKey) > 0 && phone != "" {
		c.PhoneHash = auth.BlindIndexHMAC(s.blindKey, phone)
		c.PhoneSearchTokens = auth.PhoneSearchTokens(s.blindKey, phone)
	}
	if err := s.repo.SaveCustomer(ctx, c); err != nil {
		return domain.Customer{}, err
	}
	if s.audit != nil {
		if evt, err := audit.BuildEvent(ctx, "CUSTOMER_CREATED", "customer", c.CustomerID, c.CustomerID, nil, c); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
	}
	if in.OpeningBalancePaise > 0 {
		if _, err := s.PostEntry(ctx, PostEntryInput{
			CustomerID:  c.CustomerID,
			Direction:   domain.DirectionDebit,
			AmountPaise: in.OpeningBalancePaise,
			SourceType:  domain.SourceManualGave,
			Notes:       "Opening Balance",
		}); err != nil {
			return domain.Customer{}, err
		}
		if refreshed, gErr := s.repo.GetCustomer(ctx, sc.TenantID, c.CustomerID); gErr == nil {
			c = refreshed
		}
	}
	return c, nil
}

func (s *Service) UpdateCustomer(ctx context.Context, customerID string, in UpdateCustomerInput) (domain.Customer, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return domain.Customer{}, err
	}
	c, err := s.repo.GetCustomer(ctx, tid, customerID)
	if err != nil {
		return domain.Customer{}, err
	}
	before := c
	if in.Name != nil {
		c.Name = strings.TrimSpace(*in.Name)
	}
	if in.Phone != nil {
		c.Phone = strings.TrimSpace(*in.Phone)
		if len(s.blindKey) > 0 && c.Phone != "" {
			c.PhoneHash = auth.BlindIndexHMAC(s.blindKey, c.Phone)
			c.PhoneSearchTokens = auth.PhoneSearchTokens(s.blindKey, c.Phone)
		}
	}
	if in.GSTIN != nil {
		c.GSTIN = strings.TrimSpace(*in.GSTIN)
	}
	if in.StateCode != nil {
		c.StateCode = strings.TrimSpace(*in.StateCode)
	}
	if in.CreditLimitPaise != nil {
		c.CreditLimitPaise = *in.CreditLimitPaise
	}
	if err := s.repo.SaveCustomer(ctx, c); err != nil {
		return domain.Customer{}, err
	}
	if s.audit != nil {
		if evt, err := audit.BuildEvent(ctx, "CUSTOMER_UPDATED", "customer", c.CustomerID, c.CustomerID, before, c); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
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

	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.SaveCustomer(txCtx, cust); err != nil {
			return err
		}
		if err := s.repo.AppendEntry(txCtx, entry); err != nil {
			return err
		}
		if s.outbox != nil {
			if obEvt, err := outbox.NewEvent(txCtx, "khatabook.entry.posted", "KhataEntryPosted", entry.EntryID, entry.TxnID, entry); err == nil {
				return s.outbox.Append(txCtx, obEvt)
			}
		}
		return nil
	}); err != nil {
		return domain.KhataEntry{}, err
	}
	if s.audit != nil {
		if evt, err := audit.BuildEvent(ctx, "KHATA_ENTRY_POSTED", "khata_entry", entry.EntryID, entry.TxnID, nil, entry); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
	}
	if s.sales != nil && entry.Direction == domain.DirectionCredit && entry.SourceType == domain.SourcePaymentGot && strings.EqualFold(strings.TrimSpace(entry.PaymentMode), "CASH") {
		_ = s.sales.RecordShiftCashAdjustment(ctx, entry.AmountPaise, 0)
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
	if orig.SourceType == domain.SourceReversal || orig.ReversalOfEntryID != "" {
		return domain.KhataEntry{}, errors.New("cannot reverse a reversal entry")
	}
	if existingEntries, lErr := s.repo.ListEntriesByCustomer(ctx, sc.TenantID, orig.CustomerID); lErr == nil {
		for _, ex := range existingEntries {
			if ex.ReversalOfEntryID == orig.EntryID {
				return ex, nil
			}
		}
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
	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.SaveCustomer(txCtx, cust); err != nil {
			return err
		}
		return s.repo.AppendEntry(txCtx, rev)
	}); err != nil {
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

func (s *Service) GetCustomerLedgerRange(ctx context.Context, customerID, fromDate, toDate string) ([]domain.KhataEntry, error) {
	entries, err := s.GetCustomerLedger(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if fromDate == "" && toDate == "" {
		return entries, nil
	}
	out := make([]domain.KhataEntry, 0, len(entries))
	for _, e := range entries {
		d := e.CreatedAt.UTC().Format("2006-01-02")
		if fromDate != "" && d < fromDate {
			continue
		}
		if toDate != "" && d > toDate {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *Service) GetCustomerAging(ctx context.Context, customerID string) (domain.AgingSummary, error) {
	entries, err := s.GetCustomerLedger(ctx, customerID)
	if err != nil {
		return domain.AgingSummary{}, err
	}
	return domain.ComputeFIFOaging(customerID, entries, time.Now().UTC()), nil
}

// ExportStatementPDF builds a minimal valid PDF 1.4 statement for the customer's Khatabook ledger.
func (s *Service) ExportStatementPDF(ctx context.Context, customerID, fromDate, toDate string) ([]byte, error) {
	cust, err := s.GetCustomer(ctx, customerID)
	if err != nil {
		return nil, err
	}
	entries, err := s.GetCustomerLedgerRange(ctx, customerID, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	lines := []string{
		fmt.Sprintf("Khata-ERP Customer Statement: %s (%s)", cust.Name, cust.Phone),
		fmt.Sprintf("Current Balance (Paise): %d | Credit Limit (Paise): %d", cust.CurrentBalancePaise, cust.CreditLimitPaise),
		"------------------------------------------------------------",
	}
	for _, e := range entries {
		lines = append(lines, fmt.Sprintf("%s | %s | %s | %d paise | bal=%d",
			e.CreatedAt.UTC().Format("2006-01-02"), e.DocNumber, e.Direction, e.AmountPaise, e.RunningBalancePaise))
	}
	return buildSimplePDF(lines), nil
}

func buildSimplePDF(lines []string) []byte {
	var stream bytes.Buffer
	stream.WriteString("BT\n/F1 10 Tf\n40 760 Td\n14 TL\n")
	for _, ln := range lines {
		esc := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(ln)
		fmt.Fprintf(&stream, "(%s) Tj T*\n", esc)
	}
	stream.WriteString("ET\n")

	objs := []string{
		"1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n",
		"2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n",
		"3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >> endobj\n",
		"4 0 obj << /Type /Font /Subtype /Type1 /BaseFont /Courier >> endobj\n",
		fmt.Sprintf("5 0 obj << /Length %d >> stream\n%sendstream\nendobj\n", stream.Len(), stream.String()),
	}
	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, 0, len(objs))
	for _, o := range objs {
		offsets = append(offsets, out.Len())
		out.WriteString(o)
	}
	xrefStart := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xrefStart)
	return out.Bytes()
}
