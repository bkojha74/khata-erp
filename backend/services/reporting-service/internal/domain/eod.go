package domain

import (
	"time"

	"github.com/khata-erp/backend/pkg/ulid"
)

type DailySalesSummary struct {
	InvoiceCount       int64 `json:"invoice_count"`
	GrossSalesPaise    int64 `json:"gross_sales_paise"`
	ReturnsPaise       int64 `json:"returns_paise"`
	NetSalesPaise      int64 `json:"net_sales_paise"`
	TaxCollectedPaise  int64 `json:"tax_collected_paise"`
	RoundOffNetPaise   int64 `json:"round_off_net_paise,omitempty"`
	CashPaise          int64 `json:"cash_paise"`
	DigitalPaise       int64 `json:"digital_paise"`
	CreditToKhataPaise int64 `json:"credit_to_khata_paise"`
}

type DailyProfitSummary struct {
	NetTaxableRevenuePaise int64 `json:"net_taxable_revenue_paise"`
	COGS_Paise             int64 `json:"cogs_paise"`
	GrossProfitPaise       int64 `json:"gross_profit_paise"`
	DamageWriteOffPaise    int64 `json:"damage_write_off_paise"`
	OperatingExpensePaise  int64 `json:"operating_expense_paise"`
	NetProfitPaise         int64 `json:"net_profit_paise"`
	GrossMarginBps         int64 `json:"gross_margin_bps"`
	CashCollectedPaise     int64 `json:"cash_collected_paise,omitempty"`
}

type InventoryEODLine struct {
	ItemID            string `json:"item_id"`
	SKU               string `json:"sku"`
	Name              string `json:"name"`
	OpeningMilli      int64  `json:"opening_milli"`
	PurchasedInMilli  int64  `json:"purchased_in_milli"`
	SoldOutMilli      int64  `json:"sold_out_milli"`
	AdjustedMilli     int64  `json:"adjusted_milli"`
	ClosingMilli      int64  `json:"closing_milli"`
	ClosingValuePaise int64  `json:"closing_value_paise"`
}

type CashReconciliation struct {
	ShiftIDs          []string `json:"shift_ids,omitempty"`
	ExpectedCashPaise int64    `json:"expected_cash_paise"`
	CountedCashPaise  int64    `json:"counted_cash_paise"`
	VariancePaise     int64    `json:"variance_paise"`
}

// DailyEODSnapshot captures the immutable end-of-day Inventory, Sales, and Profit report.
type DailyEODSnapshot struct {
	SnapshotID         string             `json:"snapshot_id" bson:"_id"`
	TenantID           string             `json:"tenant_id" bson:"tenant_id"`
	BranchID           string             `json:"branch_id" bson:"branch_id"`
	BusinessDate       string             `json:"business_date" bson:"business_date"`
	ClosedBy           string             `json:"closed_by" bson:"closed_by"`
	ClosedAt           time.Time          `json:"closed_at" bson:"closed_at"`
	SalesSummary       DailySalesSummary  `json:"sales_summary" bson:"sales_summary"`
	ProfitSummary      DailyProfitSummary `json:"profit_summary" bson:"profit_summary"`
	CashReconciliation CashReconciliation `json:"cash_reconciliation" bson:"cash_reconciliation"`
	InventorySnapshot  []InventoryEODLine `json:"inventory_snapshot" bson:"inventory_snapshot"`
}

type Expense struct {
	ExpenseID    string    `json:"expense_id" bson:"_id"`
	TenantID     string    `json:"tenant_id" bson:"tenant_id"`
	BranchID     string    `json:"branch_id" bson:"branch_id"`
	TxnID        string    `json:"txn_id" bson:"txn_id"`
	BusinessDate string    `json:"business_date" bson:"business_date"`
	Category     string    `json:"category" bson:"category"`
	Description  string    `json:"description" bson:"description"`
	AmountPaise  int64     `json:"amount_paise" bson:"amount_paise"`
	PaymentMode  string    `json:"payment_mode" bson:"payment_mode"` // CASH_DRAWER | PETTY_CASH | BANK_UPI
	ShiftID      string    `json:"shift_id,omitempty" bson:"shift_id,omitempty"`
	ActorID      string    `json:"actor_id" bson:"actor_id"`
	CreatedAt    time.Time `json:"created_at" bson:"created_at"`
}

type GSTRRateBucket struct {
	GSTRateBps   int64 `json:"gst_rate_bps"`
	TaxablePaise int64 `json:"taxable_paise"`
	CGSTPaise    int64 `json:"cgst_paise"`
	SGSTPaise    int64 `json:"sgst_paise"`
	IGSTPaise    int64 `json:"igst_paise"`
	CessPaise    int64 `json:"cess_paise"`
}

type GSTRSummary struct {
	TenantID      string           `json:"tenant_id"`
	BusinessDate  string           `json:"business_date"`
	B2BCount      int64            `json:"b2b_count"`
	B2CCount      int64            `json:"b2c_count"`
	TotalTaxable  int64            `json:"total_taxable_paise"`
	TotalTax      int64            `json:"total_tax_paise"`
	RateBreakdown []GSTRRateBucket `json:"rate_breakdown"`
}

func GenerateEODSnapshot(
	tenantID, branchID, businessDate, closedBy string,
	sales DailySalesSummary,
	cogsPaise, damageWriteOffPaise, opexPaise int64,
	invLines []InventoryEODLine,
) DailyEODSnapshot {
	taxableRev := sales.NetSalesPaise - sales.TaxCollectedPaise - sales.RoundOffNetPaise
	grossProfit := taxableRev - cogsPaise
	netProfit := grossProfit - damageWriteOffPaise - opexPaise
	var marginBps int64
	if taxableRev > 0 {
		marginBps = (grossProfit * 10000) / taxableRev
	}
	cashCollected := sales.CashPaise + sales.DigitalPaise
	return DailyEODSnapshot{
		SnapshotID:   ulid.New(),
		TenantID:     tenantID,
		BranchID:     branchID,
		BusinessDate: businessDate,
		ClosedBy:     closedBy,
		ClosedAt:     time.Now().UTC(),
		SalesSummary: sales,
		ProfitSummary: DailyProfitSummary{
			NetTaxableRevenuePaise: taxableRev,
			COGS_Paise:             cogsPaise,
			GrossProfitPaise:       grossProfit,
			DamageWriteOffPaise:    damageWriteOffPaise,
			OperatingExpensePaise:  opexPaise,
			NetProfitPaise:         netProfit,
			GrossMarginBps:         marginBps,
			CashCollectedPaise:     cashCollected,
		},
		InventorySnapshot: invLines,
	}
}
