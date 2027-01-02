package domain

import (
	"errors"
	"time"

	"github.com/khata-erp/backend/pkg/ulid"
)

var (
	ErrInvalidAmount       = errors.New("ledger entry amount must be strictly positive")
	ErrCreditLimitExceeded = errors.New("customer credit limit exceeded")
)

type Direction string

const (
	DirectionDebit  Direction = "DEBIT"  // "You Gave" / Udhaar (increases customer receivable)
	DirectionCredit Direction = "CREDIT" // "You Got" / Jama (reduces customer receivable)
)

type SourceType string

const (
	SourceCreditSale   SourceType = "CREDIT_SALE"
	SourceManualGave   SourceType = "MANUAL_GAVE"
	SourcePaymentGot   SourceType = "PAYMENT_GOT"
	SourceReturnCredit SourceType = "RETURN_CREDIT"
	SourceReversal     SourceType = "REVERSAL"
)

type Customer struct {
	CustomerID          string    `json:"customer_id" bson:"_id"`
	TenantID            string    `json:"tenant_id" bson:"tenant_id"`
	BranchID            string    `json:"branch_id" bson:"branch_id"`
	Name                string    `json:"name" bson:"name"`
	Phone               string    `json:"phone" bson:"phone"`
	PhoneHash           string    `json:"-" bson:"phone_hash,omitempty"`
	PhoneSearchTokens   []string  `json:"-" bson:"phone_search_tokens,omitempty"`
	GSTIN               string    `json:"gstin,omitempty" bson:"gstin,omitempty"`
	StateCode           string    `json:"state_code" bson:"state_code"`
	CreditLimitPaise    int64     `json:"credit_limit_paise" bson:"credit_limit_paise"`
	CurrentBalancePaise int64     `json:"current_balance_paise" bson:"current_balance_paise"`
	LastActivityAt      time.Time `json:"last_activity_at" bson:"last_activity_at"`
}

// KhataEntry is an append-only immutable customer ledger entry.
type KhataEntry struct {
	EntryID             string     `json:"entry_id" bson:"_id"`
	TenantID            string     `json:"tenant_id" bson:"tenant_id"`
	BranchID            string     `json:"branch_id" bson:"branch_id"`
	CustomerID          string     `json:"customer_id" bson:"customer_id"`
	TxnID               string     `json:"txn_id" bson:"txn_id"`
	DocNumber           string     `json:"doc_number,omitempty" bson:"doc_number,omitempty"`
	Direction           Direction  `json:"direction" bson:"direction"`
	AmountPaise         int64      `json:"amount_paise" bson:"amount_paise"`
	RunningBalancePaise int64      `json:"running_balance_paise" bson:"running_balance_paise"`
	SourceType          SourceType `json:"source_type" bson:"source_type"`
	PaymentMode         string     `json:"payment_mode,omitempty" bson:"payment_mode,omitempty"`
	LinkedInvoiceID     string     `json:"linked_invoice_id,omitempty" bson:"linked_invoice_id,omitempty"`
	Notes               string     `json:"notes,omitempty" bson:"notes,omitempty"`
	ReversalOfEntryID   string     `json:"reversal_of_entry_id,omitempty" bson:"reversal_of_entry_id,omitempty"`
	ActorID             string     `json:"actor_id" bson:"actor_id"`
	CreatedAt           time.Time  `json:"created_at" bson:"created_at"`
}

type AgingSummary struct {
	CustomerID         string `json:"customer_id"`
	TotalReceivable    int64  `json:"total_receivable_paise"`
	AdvanceCreditPaise int64  `json:"advance_credit_paise"`
	Bucket0To15Paise   int64  `json:"bucket_0_15_paise"`
	Bucket16To30Paise  int64  `json:"bucket_16_30_paise"`
	Bucket31To60Paise  int64  `json:"bucket_31_60_paise"`
	Bucket60PlusPaise  int64  `json:"bucket_60_plus_paise"`
}

// PostEntry appends an immutable entry and updates customer running balance atomically.
func (c *Customer) PostEntry(txnID string, dir Direction, amountPaise int64, src SourceType, paymentMode, notes, actorID string) (KhataEntry, error) {
	if amountPaise <= 0 {
		return KhataEntry{}, ErrInvalidAmount
	}
	switch dir {
	case DirectionDebit:
		c.CurrentBalancePaise += amountPaise
	case DirectionCredit:
		c.CurrentBalancePaise -= amountPaise
	default:
		return KhataEntry{}, errors.New("direction must be DEBIT or CREDIT")
	}
	now := time.Now().UTC()
	c.LastActivityAt = now

	return KhataEntry{
		EntryID:             ulid.New(),
		TenantID:            c.TenantID,
		BranchID:            c.BranchID,
		CustomerID:          c.CustomerID,
		TxnID:               txnID,
		Direction:           dir,
		AmountPaise:         amountPaise,
		RunningBalancePaise: c.CurrentBalancePaise,
		SourceType:          src,
		PaymentMode:         paymentMode,
		Notes:               notes,
		ActorID:             actorID,
		CreatedAt:           now,
	}, nil
}

// ReverseEntry creates an explicit compensating entry rather than mutating or deleting history.
func (c *Customer) ReverseEntry(orig KhataEntry, txnID, reason, actorID string) (KhataEntry, error) {
	revDir := DirectionCredit
	if orig.Direction == DirectionCredit {
		revDir = DirectionDebit
	}
	entry, err := c.PostEntry(txnID, revDir, orig.AmountPaise, SourceReversal, orig.PaymentMode, reason, actorID)
	if err != nil {
		return KhataEntry{}, err
	}
	entry.ReversalOfEntryID = orig.EntryID
	return entry, nil
}

// ComputeFIFOaging allocates cumulative credits against oldest debits (FIFO) to bucket open receivables.
func ComputeFIFOaging(customerID string, entries []KhataEntry, now time.Time) AgingSummary {
	type openDebit struct {
		remaining int64
		createdAt time.Time
	}
	var debits []openDebit
	var totalCredits int64
	for _, e := range entries {
		if e.Direction == DirectionDebit {
			debits = append(debits, openDebit{remaining: e.AmountPaise, createdAt: e.CreatedAt})
		} else {
			totalCredits += e.AmountPaise
		}
	}
	for i := range debits {
		if totalCredits <= 0 {
			break
		}
		if totalCredits >= debits[i].remaining {
			totalCredits -= debits[i].remaining
			debits[i].remaining = 0
		} else {
			debits[i].remaining -= totalCredits
			totalCredits = 0
		}
	}

	res := AgingSummary{CustomerID: customerID}
	if totalCredits > 0 {
		res.AdvanceCreditPaise = totalCredits
	}
	for _, d := range debits {
		if d.remaining <= 0 {
			continue
		}
		res.TotalReceivable += d.remaining
		days := int(now.Sub(d.createdAt).Hours() / 24)
		switch {
		case days <= 15:
			res.Bucket0To15Paise += d.remaining
		case days <= 30:
			res.Bucket16To30Paise += d.remaining
		case days <= 60:
			res.Bucket31To60Paise += d.remaining
		default:
			res.Bucket60PlusPaise += d.remaining
		}
	}
	return res
}
