package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/sales-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/sales-service/internal/application"
	"github.com/khata-erp/backend/services/sales-service/internal/domain"
)

type stubInv struct {
	reserved int
	released int
	restored int
}

func (s *stubInv) ReserveStock(_ context.Context, _ string, _ string, lines []application.ReserveLineReq) ([]application.ReservedLine, error) {
	s.reserved++
	out := make([]application.ReservedLine, 0, len(lines))
	for _, l := range lines {
		out = append(out, application.ReservedLine{
			ItemID:       l.ItemID,
			SKU:          "RICE-5KG",
			Name:         "Basmati Rice",
			HSNCode:      "1006",
			UnitWACPaise: 35000,
		})
	}
	return out, nil
}
func (s *stubInv) ConfirmReservation(_ context.Context, _ string) error { return nil }
func (s *stubInv) ReleaseReservation(_ context.Context, _ string) error {
	s.released++
	return nil
}
func (s *stubInv) RestoreReturnStock(_ context.Context, _ string, _ []application.ReturnStockReq) error {
	s.restored++
	return nil
}

type stubKha struct {
	failCredit bool
	debits     int64
	credits    int64
}

func (k *stubKha) PostSaleCredit(_ context.Context, _, _, _ string, amt int64, _ bool) error {
	if k.failCredit {
		return errors.New("credit limit exceeded")
	}
	k.debits += amt
	return nil
}
func (k *stubKha) ReverseByTxn(_ context.Context, _, _, _ string) error { return nil }
func (k *stubKha) PostReturnCredit(_ context.Context, _, _, _ string, amt int64, _ string) error {
	k.credits += amt
	return nil
}

func TestSales_SagaCompensation_ShiftAndReturn(t *testing.T) {
	inv := &stubInv{}
	kha := &stubKha{failCredit: true}
	svc := application.NewService(memory.NewRepo(), inv, kha, db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		BranchID: "br_1",
		ActorID:  "usr_cashier",
		RoleName: "CASHIER",
	})

	// 1) Khata failure triggers compensating ReleaseReservation
	_, err := svc.CreateSale(ctx, application.CreateSaleInput{
		CustomerID:      "cus_1",
		SellerStateCode: "27",
		Lines:           []application.CreateSaleLineInput{{ItemID: "itm_1", QtyMilli: 2000, UnitPricePaise: 50000, GSTRateBps: 500}},
		Payments:        domain.PaymentBreakdown{CashPaise: 50000, CreditToKhataPaise: 55000},
	})
	if err == nil || inv.released != 1 {
		t.Fatalf("expected Saga rollback with release=1, got err=%v released=%d", err, inv.released)
	}

	// 2) Open shift, verify ListShifts & OpenShift idempotency, complete sale, then partial return (KHATA_FIRST reduces Khata first)
	kha.failCredit = false
	sh, _ := svc.OpenShift(ctx, 100000)
	shDup, _ := svc.OpenShift(ctx, 200000)
	if shDup.ShiftID != sh.ShiftID {
		t.Fatalf("expected OpenShift to reuse open shift %s, got %s", sh.ShiftID, shDup.ShiftID)
	}
	listed, err := svc.ListShifts(ctx, "OPEN", false)
	if err != nil || len(listed) != 1 || listed[0].ShiftID != sh.ShiftID {
		t.Fatalf("expected 1 open shift in ListShifts, got %+v err=%v", listed, err)
	}
	sale, err := svc.CreateSale(ctx, application.CreateSaleInput{
		CustomerID:      "cus_1",
		SellerStateCode: "27",
		Lines:           []application.CreateSaleLineInput{{ItemID: "itm_1", QtyMilli: 2000, UnitPricePaise: 50000, GSTRateBps: 500}},
		Payments:        domain.PaymentBreakdown{CashPaise: 50000, CreditToKhataPaise: 55000},
	})
	if err != nil || sale.GrandTotalPaise != 105000 {
		t.Fatalf("sale failed: %+v err=%v", sale, err)
	}

	ret, err := svc.ReturnOrVoidSale(ctx, application.ReturnSaleInput{
		OriginalInvoiceID: sale.InvoiceID,
		ReturnType:        "PARTIAL_RETURN",
		ReasonCode:        "DAMAGED_BAG",
		Lines:             []application.ReturnLineInput{{ItemID: "itm_1", QtyMilli: 1000}}, // ₹525 refund
	})
	if err != nil || inv.restored != 1 || ret.RefundBreakdown.KhataCreditReducedPaise != 52500 {
		t.Fatalf("unexpected partial return: %+v err=%v", ret, err)
	}

	closed, _ := svc.CloseShift(ctx, sh.ShiftID, 150000)
	if closed.VariancePaise != 0 {
		t.Fatalf("expected 0 variance (100000 float + 50000 cash sale), got %d", closed.VariancePaise)
	}
}
