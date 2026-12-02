package domain_test

import (
	"testing"

	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/khatabook-service/internal/domain"
)

func TestCustomerLedger_AppendOnlyAndReversal(t *testing.T) {
	cust := &domain.Customer{
		CustomerID: "cus_1",
		TenantID:   "ten_1",
		BranchID:   "br_1",
		Name:       "Ramesh Kirana",
	}

	e1, err := cust.PostEntry(ulid.New(), domain.DirectionDebit, 50000, domain.SourceCreditSale, "", "Credit Bill #1", "usr_1")
	if err != nil {
		t.Fatalf("post debit failed: %v", err)
	}
	if e1.RunningBalancePaise != 50000 {
		t.Fatalf("want balance 50000, got %d", e1.RunningBalancePaise)
	}

	e2, err := cust.PostEntry(ulid.New(), domain.DirectionCredit, 20000, domain.SourcePaymentGot, "UPI", "Part payment", "usr_1")
	if err != nil {
		t.Fatalf("post credit failed: %v", err)
	}
	if e2.RunningBalancePaise != 30000 {
		t.Fatalf("want balance 30000, got %d", e2.RunningBalancePaise)
	}

	rev, err := cust.ReverseEntry(e1, ulid.New(), "Voided bill", "usr_mgr")
	if err != nil {
		t.Fatalf("reverse entry failed: %v", err)
	}
	if rev.ReversalOfEntryID != e1.EntryID || cust.CurrentBalancePaise != -20000 {
		t.Fatalf("unexpected reversal result: rev=%+v balance=%d", rev, cust.CurrentBalancePaise)
	}
}
