package domain_test

import (
	"testing"

	"github.com/khata-erp/backend/services/sales-service/internal/domain"
)

func TestBuildFinalizedInvoice_SplitPaymentAndProfit(t *testing.T) {
	inv, err := domain.BuildFinalizedInvoice(
		"ten_1", "br_1", "INV/26-27/000001", "2026-12-02", "cus_1", "27", "27", "usr_cashier",
		[]domain.SaleLineRequest{
			{
				ItemID:         "itm_1",
				SKU:            "RICE-5KG",
				Name:           "Basmati Rice 5kg",
				HSNCode:        "1006",
				QtyMilli:       2000,   // 2 bags
				UnitPricePaise: 50000,  // ₹500 taxable price
				GSTRateBps:     500,    // 5% GST -> ₹25/bag = ₹50 total tax
				UnitWACPaise:   38000,  // ₹380 cost -> COGS = ₹760
			},
		},
		domain.PaymentBreakdown{
			CashPaise:          50000,
			CreditToKhataPaise: 55000, // Remaining ₹550 posted to Customer Khatabook
		},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if inv.GrandTotalPaise != 105000 {
		t.Fatalf("expected grand total 105000, got %d", inv.GrandTotalPaise)
	}
	if inv.COGSTotalPaise != 76000 || inv.GrossProfitPaise != 24000 {
		t.Fatalf("expected COGS=76000 and GrossProfit=24000, got COGS=%d Profit=%d", inv.COGSTotalPaise, inv.GrossProfitPaise)
	}
}
