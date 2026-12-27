package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/khatabook-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/khatabook-service/internal/application"
	"github.com/khata-erp/backend/services/khatabook-service/internal/domain"
)

func TestKhatabook_CreditLimitIdempotencyAndAging(t *testing.T) {
	svc := application.NewService(memory.NewRepo(), db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		BranchID: "br_1",
		ActorID:  "usr_cashier",
		RoleName: "CASHIER",
	})

	cust, err := svc.CreateCustomer(ctx, application.CreateCustomerInput{
		Name:             "Ramesh Kirana",
		Phone:            "9876500001",
		StateCode:        "27",
		CreditLimitPaise: 100000, // ₹1,000 limit
	})
	if err != nil {
		t.Fatalf("create customer: %v", err)
	}

	txnID := ulid.New()
	e1, err := svc.PostEntry(ctx, application.PostEntryInput{
		CustomerID:         cust.CustomerID,
		TxnID:              txnID,
		Direction:          domain.DirectionDebit,
		AmountPaise:        60000,
		SourceType:         domain.SourceCreditSale,
		EnforceCreditLimit: true,
	})
	if err != nil || e1.RunningBalancePaise != 60000 {
		t.Fatalf("post debit failed: %+v err=%v", e1, err)
	}

	// Idempotent repeat
	e1Dup, _ := svc.PostEntry(ctx, application.PostEntryInput{
		CustomerID:  cust.CustomerID,
		TxnID:       txnID,
		Direction:   domain.DirectionDebit,
		AmountPaise: 60000,
		SourceType:  domain.SourceCreditSale,
	})
	if e1Dup.EntryID != e1.EntryID {
		t.Fatalf("expected idempotent entry replay")
	}

	// Exceed credit limit -> refused
	if _, err := svc.PostEntry(ctx, application.PostEntryInput{
		CustomerID:         cust.CustomerID,
		Direction:          domain.DirectionDebit,
		AmountPaise:        50000,
		SourceType:         domain.SourceCreditSale,
		EnforceCreditLimit: true,
	}); !errors.Is(err, domain.ErrCreditLimitExceeded) {
		t.Fatalf("expected ErrCreditLimitExceeded, got %v", err)
	}

	// Partial payment -> ₹400 remaining in 0-15 aging bucket
	_, _ = svc.PostEntry(ctx, application.PostEntryInput{
		CustomerID:  cust.CustomerID,
		Direction:   domain.DirectionCredit,
		AmountPaise: 20000,
		SourceType:  domain.SourcePaymentGot,
		PaymentMode: "UPI",
	})
	aging, err := svc.GetCustomerAging(ctx, cust.CustomerID)
	if err != nil || aging.TotalReceivable != 40000 || aging.Bucket0To15Paise != 40000 {
		t.Fatalf("unexpected aging result: %+v err=%v", aging, err)
	}
}

type stubKhataShift struct {
	cashCollected int64
}

func (s *stubKhataShift) RecordShiftCashAdjustment(_ context.Context, cashKhataCollectedPaise, _ int64) error {
	s.cashCollected += cashKhataCollectedPaise
	return nil
}

func TestKhata_CashPaymentUpdatesOpenShift(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{TenantID: "ten_1", BranchID: "br_1", ActorID: "cashier_1"})
	svc := application.NewService(memory.NewRepo(), db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	sh := &stubKhataShift{}
	svc.WithSalesClient(sh)

	cust, err := svc.CreateCustomer(ctx, application.CreateCustomerInput{Name: "Meena", Phone: "9888877777", StateCode: "27"})
	if err != nil {
		t.Fatalf("create customer failed: %v", err)
	}
	if _, err := svc.PostEntry(ctx, application.PostEntryInput{
		CustomerID: cust.CustomerID, Direction: domain.DirectionCredit, AmountPaise: 30000, SourceType: domain.SourcePaymentGot, PaymentMode: "CASH",
	}); err != nil {
		t.Fatalf("post cash entry failed: %v", err)
	}
	if sh.cashCollected != 30000 {
		t.Fatalf("expected 30000 forwarded to sales shift, got %d", sh.cashCollected)
	}
}
