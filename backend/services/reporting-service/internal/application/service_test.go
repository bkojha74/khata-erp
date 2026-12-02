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
