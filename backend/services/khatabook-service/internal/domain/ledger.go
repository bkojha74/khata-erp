package domain

import (
	"errors"
	"time"

	"github.com/khata-erp/backend/pkg/ulid"
)

var ErrInvalidAmount = errors.New("ledger entry amount must be strictly positive")

type Direction string

const (
	DirectionDebit  Direction = "DEBIT"  // "You Gave" / Udhaar (increases customer receivable)
	DirectionCredit Direction = "CREDIT" // "You Got" / Jama (reduces customer receivable)
)

type SourceType string

const (
	SourceCreditSale SourceType = "CREDIT_SALE"
	SourceManualGave SourceType = "MANUAL_GAVE"
	SourcePaymentGot SourceType = "PAYMENT_GOT"
	SourceReversal   SourceType = "REVERSAL"
)

type Customer struct {
	CustomerID          string    `json:"customer_id" bson:"_id"`
	TenantID            string    `json:"tenant_id" bson:"tenant_id"`
	BranchID            string    `json:"branch_id" bson:"branch_id"`
	Name                string    `json:"name" bson:"name"`
	Phone               string    `json:"phone" bson:"phone"`
	StateCode           string    `json:"state_code" bson:"state_code"`
	CreditLimitPaise    int64     `json:"credit_limit_paise" bson:"credit_limit_paise"`
	CurrentBalancePaise int64     `json:"current_balance_paise" bson:"current_balance_paise"`
	LastActivityAt      time.Time `json:"last_activity_at" bson:"last_activity_at"`
}

// KhataEntry is an append-only immutable customer ledger entry.
type KhataEntry struct {
	EntryID            string     `json:"entry_id" bson:"_id"`
	TenantID           string     `json:"tenant_id" bson:"tenant_id"`
	BranchID           string     `json:"branch_id" bson:"branch_id"`
	CustomerID         string     `json:"customer_id" bson:"customer_id"`
	TxnID              string     `json:"txn_id" bson:"txn_id"`
	Direction          Direction  `json:"direction" bson:"direction"`
	AmountPaise        int64      `json:"amount_paise" bson:"amount_paise"`
	RunningBalancePaise int64     `json:"running_balance_paise" bson:"running_balance_paise"`
	SourceType         SourceType `json:"source_type" bson:"source_type"`
	PaymentMode        string     `json:"payment_mode,omitempty" bson:"payment_mode,omitempty"`
	Notes              string     `json:"notes,omitempty" bson:"notes,omitempty"`
	ReversalOfEntryID  string     `json:"reversal_of_entry_id,omitempty" bson:"reversal_of_entry_id,omitempty"`
	ActorID            string     `json:"actor_id" bson:"actor_id"`
	CreatedAt          time.Time  `json:"created_at" bson:"created_at"`
}

// PostEntry appends an immutable entry and updates customer running balance atomically.
func (c *Customer) PostEntry(txnID string, dir Direction, amountPaise int64, src SourceType, paymentMode, notes, actorID string) (KhataEntry, error) {
	if amountPaise <= 0 {
		return KhataEntry{}, ErrInvalidAmount
	}
	if dir == DirectionDebit {
		c.CurrentBalancePaise += amountPaise
	} else {
		c.CurrentBalancePaise -= amountPaise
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
