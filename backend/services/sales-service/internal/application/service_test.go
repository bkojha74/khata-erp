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

func TestSales_CustomerOrderDiscountInvoiceAndDelivery(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_shop", TenantCode: "kirana-01", BranchID: "br_main", ActorID: "usr_owner", RoleName: "TENANT_ADMIN",
	})
	inv := &stubInv{}
	kha := &stubKha{}
	svc := application.NewService(memory.NewRepo(), inv, kha, db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())

	ord, err := svc.CreateCustomerOrder(ctx, application.CreateOrderInput{
		TenantID:        "ten_shop",
		TenantCode:      "kirana-01",
		CompanyName:     "Kirana 01",
		CustomerUserID:  "cust_1",
		CustomerName:    "Ananya",
		CustomerPhone:   "9811112222",
		DeliveryAddress: "14 MG Road, Mumbai",
		FulfillmentType: "DELIVERY",
		PaymentMethod:   "PAY_ON_DELIVERY",
		Lines: []domain.CustomerOrderLine{{
			ItemID: "itm_1", SKU: "RICE", Name: "Basmati Rice", QtyMilli: 2000, UnitPricePaise: 50000, GSTRateBps: 0, TaxInclusive: true, LineTotalPaise: 100000,
		}},
	})
	if err != nil || ord.Status != domain.OrderPlaced || ord.PaymentStatus != "PENDING_ON_DELIVERY" {
		t.Fatalf("create customer order failed: %+v err=%v", ord, err)
	}

	// Owner applies ₹50 bill offer discount and generates GST invoice
	updatedOrd, generatedInv, err := svc.InvoiceCustomerOrder(ctx, ord.OrderID, application.InvoiceOrderInput{
		ExtraDiscountPaise: 5000,
		DiscountNotes:      "Festive amount discount",
		PaymentMode:        "CASH",
	})
	if err != nil || updatedOrd.InvoiceID == "" || generatedInv.GrandTotalPaise != 95000 || updatedOrd.FinalTotalPaise != 95000 {
		t.Fatalf("expected invoiced order with ₹950.00 final total, got ord=%+v inv=%+v err=%v", updatedOrd, generatedInv, err)
	}

	// Owner marks delivered -> collects payment cleanly
	delivered, err := svc.UpdateCustomerOrderStatus(ctx, ord.OrderID, application.UpdateOrderStatusInput{Status: "DELIVERED"})
	if err != nil || delivered.Status != domain.OrderDelivered || delivered.PaymentStatus != "COLLECTED" {
		t.Fatalf("expected DELIVERED and COLLECTED payment, got %+v err=%v", delivered, err)
	}
}

func TestSales_NegativePaymentAndRepeatedPartialReturnGuards(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_guard", BranchID: "br_1", ActorID: "usr_1", RoleName: "TENANT_ADMIN",
	})
	svc := application.NewService(memory.NewRepo(), &stubInv{}, &stubKha{}, db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())

	if _, err := svc.CreateSale(ctx, application.CreateSaleInput{
		SellerStateCode: "27",
		Lines:           []application.CreateSaleLineInput{{ItemID: "itm_1", QtyMilli: 1000, UnitPricePaise: 10000, GSTRateBps: 0}},
		Payments:        domain.PaymentBreakdown{CashPaise: -5000, DigitalPaise: 15000},
	}); err == nil {
		t.Fatalf("expected error on negative cash payment split")
	}

	sale, err := svc.CreateSale(ctx, application.CreateSaleInput{
		SellerStateCode: "27",
		Lines:           []application.CreateSaleLineInput{{ItemID: "itm_1", QtyMilli: 2000, UnitPricePaise: 10000, GSTRateBps: 0}},
		Payments:        domain.PaymentBreakdown{CashPaise: 20000},
	})
	if err != nil {
		t.Fatalf("create sale failed: %v", err)
	}
	if _, err := svc.ReturnOrVoidSale(ctx, application.ReturnSaleInput{
		OriginalInvoiceID: sale.InvoiceID, ReturnType: "PARTIAL_RETURN", ReasonCode: "R1",
		Lines: []application.ReturnLineInput{{ItemID: "itm_1", QtyMilli: 1500}},
	}); err != nil {
		t.Fatalf("first partial return failed: %v", err)
	}
	if _, err := svc.ReturnOrVoidSale(ctx, application.ReturnSaleInput{
		OriginalInvoiceID: sale.InvoiceID, ReturnType: "PARTIAL_RETURN", ReasonCode: "R2",
		Lines: []application.ReturnLineInput{{ItemID: "itm_1", QtyMilli: 1000}},
	}); !errors.Is(err, domain.ErrInvalidReturn) {
		t.Fatalf("expected ErrInvalidReturn when cumulative return exceeds original qty, got %v", err)
	}
}

func TestSales_ShiftCashAdjustmentRecalculatesExpectedCash(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_shift", BranchID: "br_1", ActorID: "cashier_1", RoleName: "CASHIER",
	})
	aud := audit.NewMemoryPublisher()
	svc := application.NewService(memory.NewRepo(), &stubInv{}, &stubKha{}, db.NewMemorySequenceGenerator(), aud, outbox.NewMemoryStore())
	sh, err := svc.OpenShift(ctx, 100000)
	if err != nil || sh.ExpectedCashPaise != 100000 {
		t.Fatalf("open shift failed: %+v err=%v", sh, err)
	}
	sh, updated, err := svc.ApplyShiftCashAdjustment(ctx, application.ShiftCashAdjustmentInput{
		CashKhataCollectedPaise: 25000,
		CashDrawerExpensesPaise: 5000,
	})
	if err != nil || !updated || sh.CashKhataCollectedPaise != 25000 || sh.CashDrawerExpensesPaise != 5000 || sh.ExpectedCashPaise != 120000 {
		t.Fatalf("unexpected adjusted shift: %+v updated=%v err=%v", sh, updated, err)
	}
	closed, err := svc.CloseShift(ctx, sh.ShiftID, 120000)
	if err != nil || closed.VariancePaise != 0 {
		t.Fatalf("close shift failed: %+v err=%v", closed, err)
	}
}

func TestSales_CustomerOrderPaymentFailureTracebackAndTenantAudit(t *testing.T) {
	aud := audit.NewMemoryPublisher()
	svc := application.NewService(memory.NewRepo(), &stubInv{}, &stubKha{}, db.NewMemorySequenceGenerator(), aud, outbox.NewMemoryStore())
	custCtx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_shop1", BranchID: "br_1", ActorID: "cust_1", RoleName: "CUSTOMER",
	})
	ord, err := svc.CreateCustomerOrder(custCtx, application.CreateOrderInput{
		TenantID:        "ten_shop1",
		TenantCode:      "shop1",
		CompanyName:     "Shop One",
		BranchID:        "br_1",
		CustomerUserID:  "cust_1",
		CustomerName:    "Raj",
		CustomerPhone:   "9876543210",
		FulfillmentType: "PICKUP",
		PaymentMethod:   "PAY_ONLINE",
		PaymentStatus:   "PENDING_ONLINE",
		PaymentProvider: "razorpay",
		Lines: []domain.CustomerOrderLine{
			{ItemID: "itm_1", SKU: "RICE", Name: "Rice", QtyMilli: 1000, UnitPricePaise: 10000, LineTotalPaise: 10000},
		},
	})
	if err != nil {
		t.Fatalf("create customer order failed: %v", err)
	}

	// Simulate webhook call with generic "marketplace" context; service must anchor audit log to ord.TenantID.
	whCtx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "marketplace", ActorID: "payment_webhook_razorpay", RoleName: "SYSTEM_WEBHOOK",
	})
	failedOrd, err := svc.UpdateCustomerOrderPayment(whCtx, ord.OrderID, application.UpdateOrderPaymentInput{
		PaymentStatus:    "PAYMENT_FAILED",
		PaymentProvider:  "razorpay",
		GatewayOrderID:   "order_gw_1",
		OnlinePaymentRef: "pay_fail_1",
		Method:           "upi",
		ErrorCode:        "GATEWAY_ERROR",
		ErrorReason:      "issuer_bank_down",
		ErrorSource:      "bank",
		ErrorStep:        "payment_authorization",
		ErrorDescription: "SBI UPI bank server busy",
		TraceID:          "trace_fail_1",
	})
	if err != nil {
		t.Fatalf("update payment failure failed: %v", err)
	}
	if failedOrd.PaymentStatus != "PAYMENT_FAILED" || failedOrd.PaymentFailureSource != "bank" || len(failedOrd.PaymentAttempts) != 1 {
		t.Fatalf("unexpected failed order state: %+v", failedOrd)
	}

	shopEvents := aud.ListByTenant("ten_shop1")
	foundFailAudit := false
	for _, ev := range shopEvents {
		if ev.Action == "ORDER_PAYMENT_FAILED" && ev.TxnID == ord.OrderNumber {
			foundFailAudit = true
			break
		}
	}
	if !foundFailAudit {
		t.Fatalf("expected ORDER_PAYMENT_FAILED anchored to ten_shop1, got events=%+v", shopEvents)
	}

	// Retry succeeds -> clears current failure banner while preserving full attempt history.
	paidOrd, err := svc.UpdateCustomerOrderPayment(whCtx, ord.OrderID, application.UpdateOrderPaymentInput{
		PaymentStatus:    "PAID_ONLINE",
		PaymentProvider:  "razorpay",
		GatewayOrderID:   "order_gw_2",
		OnlinePaymentRef: "pay_ok_2",
		Method:           "upi",
		TraceID:          "trace_ok_2",
	})
	if err != nil {
		t.Fatalf("update payment success failed: %v", err)
	}
	if paidOrd.PaymentStatus != "PAID_ONLINE" || paidOrd.PaymentFailureReason != "" || len(paidOrd.PaymentAttempts) != 2 {
		t.Fatalf("expected PAID_ONLINE with 2 attempts and cleared failure summary, got %+v", paidOrd)
	}
}

func TestSales_SecurityGuardsOrderIDORPaymentAndVoidRBAC(t *testing.T) {
	svc := application.NewService(memory.NewRepo(), &stubInv{}, &stubKha{}, db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	cust1Ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_sec1", BranchID: "br_1", ActorID: "cust_1", RoleName: "CUSTOMER",
	})
	cust2Ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_sec1", BranchID: "br_1", ActorID: "cust_2", RoleName: "CUSTOMER",
	})

	// 1. PAY_ONLINE order must initialize as PENDING_ONLINE even if PAID_ONLINE is requested.
	ord, err := svc.CreateCustomerOrder(cust1Ctx, application.CreateOrderInput{
		TenantID:        "ten_sec1",
		TenantCode:      "sec1",
		CustomerUserID:  "cust_1",
		CustomerName:    "Buyer",
		CustomerPhone:   "9876543210",
		FulfillmentType: "PICKUP",
		PaymentMethod:   "PAY_ONLINE",
		PaymentStatus:   "PAID_ONLINE",
		Lines:           []domain.CustomerOrderLine{{ItemID: "i1", SKU: "S1", Name: "N1", QtyMilli: 1000, UnitPricePaise: 5000, LineTotalPaise: 5000}},
	})
	if err != nil || ord.PaymentStatus != "PENDING_ONLINE" {
		t.Fatalf("expected PAY_ONLINE to start PENDING_ONLINE, got status=%s err=%v", ord.PaymentStatus, err)
	}

	// 2. Customer 2 cannot read or mutate Customer 1's order.
	if _, err := svc.GetCustomerOrderByID(cust2Ctx, ord.OrderID); err == nil {
		t.Fatalf("expected IDOR error when cust_2 reads cust_1 order")
	}
	if _, err := svc.UpdateCustomerOrderPayment(cust2Ctx, ord.OrderID, application.UpdateOrderPaymentInput{PaymentStatus: "PAID_ONLINE"}); err == nil {
		t.Fatalf("expected IDOR error when cust_2 updates cust_1 payment")
	}

	// 3. Cashier without sales:invoice:void cannot void even by supplying arbitrary ApprovedBy.
	adminCtx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_sec1", BranchID: "br_1", ActorID: "adm_1", RoleName: "TENANT_ADMIN", Permissions: map[string]struct{}{"*": {}},
	})
	sale, err := svc.CreateSale(adminCtx, application.CreateSaleInput{
		SellerStateCode: "27",
		Lines:           []application.CreateSaleLineInput{{ItemID: "i1", QtyMilli: 1000, UnitPricePaise: 5000, GSTRateBps: 0}},
		Payments:        domain.PaymentBreakdown{CashPaise: 5000},
	})
	if err != nil {
		t.Fatalf("create sale failed: %v", err)
	}
	cashierCtx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_sec1", BranchID: "br_1", ActorID: "cash_1", RoleName: "CASHIER", Permissions: map[string]struct{}{"sales:return:create": {}},
	})
	if _, err := svc.ReturnOrVoidSale(cashierCtx, application.ReturnSaleInput{
		OriginalInvoiceID: sale.InvoiceID,
		ReturnType:        "VOID",
		ReasonCode:        "ERR",
		ApprovedBy:        "self-supplied",
	}); err == nil {
		t.Fatalf("expected VOID rejection when caller lacks sales:invoice:void")
	}
}
