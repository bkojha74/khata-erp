package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/services/reporting-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/reporting-service/internal/application"
	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
)

func TestReporting_ExpensesEODWatermarkAndCSV(t *testing.T) {
	ob := outbox.NewMemoryStore()
	svc := application.NewService(memory.NewRepo(), ob, audit.NewMemoryPublisher())
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		BranchID: "br_1",
		ActorID:  "usr_acct",
		RoleName: "ACCOUNTANT",
	})

	// Record expense -> also appends a pending outbox event
	if _, err := svc.RecordExpense(ctx, application.RecordExpenseInput{
		BusinessDate: "2026-12-02",
		Category:     "ELECTRICITY",
		Description:  "Shop meter bill",
		AmountPaise:  40000, // ₹400
		PaymentMode:  "CASH_DRAWER",
	}); err != nil {
		t.Fatalf("record expense failed: %v", err)
	}

	cutoff := time.Now().UTC().Add(time.Minute)
	// Attempting EOD close while outbox has pending events must fail consistency guard
	if _, err := svc.CloseDayEOD(ctx, application.CloseDayInput{
		BusinessDate: "2026-12-02",
		CutoffUTC:    &cutoff,
	}); !errors.Is(err, application.ErrPendingOutboxEvents) {
		t.Fatalf("expected ErrPendingOutboxEvents, got %v", err)
	}

	// Mark outbox published, then seal EOD
	pending, _ := ob.ListPending(ctx, 10)
	for _, p := range pending {
		_ = ob.MarkPublished(ctx, p.EventID)
	}

	snap, err := svc.CloseDayEOD(ctx, application.CloseDayInput{
		BusinessDate: "2026-12-02",
		CutoffUTC:    &cutoff,
		SalesSummary: domain.DailySalesSummary{
			InvoiceCount:      5,
			GrossSalesPaise:   1180000,
			NetSalesPaise:     1180000,
			TaxCollectedPaise: 180000,
			CashPaise:         700000,
			DigitalPaise:      480000,
		},
		COGSPaise: 700000,
		InventorySnapshot: []domain.InventoryEODLine{
			{SKU: "RICE-5KG", Name: "Basmati Rice 5kg", OpeningMilli: 10000, ClosingMilli: 8000, ClosingValuePaise: 280000},
		},
	})
	if err != nil {
		t.Fatalf("close EOD failed: %v", err)
	}
	// Gross profit 300000 - Opex 40000 = 260000 Net Profit
	if snap.ProfitSummary.NetProfitPaise != 260000 {
		t.Fatalf("expected net profit 260000, got %d", snap.ProfitSummary.NetProfitPaise)
	}

	csvOut, err := svc.ExportEODCSV(ctx, "2026-12-02")
	if err != nil || !strings.Contains(csvOut, "RICE-5KG") {
		t.Fatalf("unexpected CSV export: %q err=%v", csvOut, err)
	}
}

type stubTenantSched struct {
	list []application.TenantScheduleInfo
}

func (s stubTenantSched) ListActiveTenants(_ context.Context) ([]application.TenantScheduleInfo, error) {
	return s.list, nil
}

func TestReporting_ScheduledEODCutoff(t *testing.T) {
	svc := application.NewService(memory.NewRepo(), outbox.NewMemoryStore(), audit.NewMemoryPublisher())
	svc.WithTenantScheduleClient(stubTenantSched{
		list: []application.TenantScheduleInfo{
			{TenantID: "ten_due", DefaultBranchID: "br_1", Timezone: "UTC", EODCutoffHour: 22},
			{TenantID: "ten_wait", DefaultBranchID: "br_1", Timezone: "UTC", EODCutoffHour: 23},
		},
	})

	now := time.Date(2026, time.December, 10, 22, 15, 0, 0, time.UTC)
	sealed, err := svc.RunScheduledEODCutoff(context.Background(), now)
	if err != nil || sealed != 1 {
		t.Fatalf("expected 1 sealed tenant at 22:15 UTC, got sealed=%d err=%v", sealed, err)
	}
	// Running again must remain idempotent (0 newly sealed)
	sealedAgain, err := svc.RunScheduledEODCutoff(context.Background(), now)
	if err != nil || sealedAgain != 0 {
		t.Fatalf("expected idempotent 0 sealed on repeat run, got %d err=%v", sealedAgain, err)
	}
}

func TestReporting_HandlePubSubSaleReturned(t *testing.T) {
	repo := memory.NewRepo()
	svc := application.NewService(repo, outbox.NewMemoryStore(), audit.NewMemoryPublisher())
	evt := outbox.Event{
		EventType:   "SaleReturned",
		AggregateID: "ret_1",
		TenantID:    "ten_1",
		Payload: []byte(`{
			"return_id":"ret_1","original_invoice_id":"inv_1","tenant_id":"ten_1","branch_id":"br_1",
			"business_date":"2026-12-10","total_refund_paise":52500,"return_type":"PARTIAL_RETURN","actor_id":"usr_1",
			"lines":[{"cgst_reversed_paise":1250,"sgst_reversed_paise":1250,"igst_reversed_paise":0,"cess_reversed_paise":0,"cogs_reversed_paise":35000}],
			"refund_breakdown":{"khata_credit_reduced_paise":52500,"cash_refund_paise":0,"digital_refund_paise":0}
		}`),
	}
	if err := svc.HandlePubSubEvent(context.Background(), evt); err != nil {
		t.Fatalf("HandlePubSubEvent failed: %v", err)
	}
	tctx := tenant.WithContext(context.Background(), tenant.SecurityContext{TenantID: "ten_1", BranchID: "br_1"})
	snap, err := svc.CloseDayEOD(tctx, application.CloseDayInput{BusinessDate: "2026-12-10"})
	if err != nil {
		t.Fatalf("CloseDayEOD failed: %v", err)
	}
	if snap.SalesSummary.ReturnsPaise != 52500 || snap.SalesSummary.TaxCollectedPaise != -2500 || snap.ProfitSummary.COGS_Paise != -35000 {
		t.Fatalf("unexpected projected return summary: %+v %+v", snap.SalesSummary, snap.ProfitSummary)
	}
}

type stubShiftAdjuster struct {
	drawerExpenses int64
}

func (s *stubShiftAdjuster) RecordShiftCashAdjustment(_ context.Context, _ int64, cashDrawerExpensesPaise int64) error {
	s.drawerExpenses += cashDrawerExpensesPaise
	return nil
}

func TestReporting_CashDrawerExpenseAndCSVExports(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{TenantID: "ten_csv", BranchID: "br_1", ActorID: "usr_1"})
	svc := application.NewService(memory.NewRepo(), outbox.NewMemoryStore(), audit.NewMemoryPublisher())
	stubShift := &stubShiftAdjuster{}
	svc.WithSalesShiftClient(stubShift)

	if _, err := svc.RecordExpense(ctx, application.RecordExpenseInput{
		BusinessDate: "2026-12-26", Category: "TEA", Description: "Counter snacks", AmountPaise: 15000, PaymentMode: "CASH_DRAWER",
	}); err != nil {
		t.Fatalf("record expense failed: %v", err)
	}
	if stubShift.drawerExpenses != 15000 {
		t.Fatalf("expected 15000 drawer expense forwarded to shift, got %d", stubShift.drawerExpenses)
	}
	gstrCSV, err := svc.ExportGSTRCSV(ctx, "2026-12-26")
	if err != nil || !strings.Contains(gstrCSV, "GST Rate (%)") {
		t.Fatalf("unexpected gstr csv: %q err=%v", gstrCSV, err)
	}
	profitCSV, err := svc.ExportProfitCSV(ctx, "2026-12-26")
	if err != nil || !strings.Contains(profitCSV, "SUMMARY") {
		t.Fatalf("unexpected profit csv: %q err=%v", profitCSV, err)
	}
}
