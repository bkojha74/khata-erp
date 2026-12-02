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
	CashPaise          int64 `json:"cash_paise"`
	DigitalPaise       int64 `json:"digital_paise"`
	CreditToKhataPaise int64 `json:"credit_to_khata_paise"`
}

type DailyProfitSummary struct {
	COGS_Paise           int64 `json:"cogs_paise"`
	GrossProfitPaise     int64 `json:"gross_profit_paise"`
	DamageWriteOffPaise  int64 `json:"damage_write_off_paise"`
	OperatingExpensePaise int64 `json:"operating_expense_paise"`
	NetProfitPaise       int64 `json:"net_profit_paise"`
	GrossMarginBps       int64 `json:"gross_margin_bps"`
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

// DailyEODSnapshot captures the immutable end-of-day Inventory, Sales, and Profit report.
type DailyEODSnapshot struct {
	SnapshotID        string             `json:"snapshot_id" bson:"_id"`
	TenantID          string             `json:"tenant_id" bson:"tenant_id"`
	BranchID          string             `json:"branch_id" bson:"branch_id"`
	BusinessDate      string             `json:"business_date" bson:"business_date"`
	ClosedBy          string             `json:"closed_by" bson:"closed_by"`
	ClosedAt          time.Time          `json:"closed_at" bson:"closed_at"`
	SalesSummary      DailySalesSummary  `json:"sales_summary" bson:"sales_summary"`
	ProfitSummary     DailyProfitSummary `json:"profit_summary" bson:"profit_summary"`
	InventorySnapshot []InventoryEODLine `json:"inventory_snapshot" bson:"inventory_snapshot"`
}

func GenerateEODSnapshot(
	tenantID, branchID, businessDate, closedBy string,
	sales DailySalesSummary,
	cogsPaise, damageWriteOffPaise, opexPaise int64,
	invLines []InventoryEODLine,
) DailyEODSnapshot {
	grossProfit := sales.NetSalesPaise - sales.TaxCollectedPaise - cogsPaise
	netProfit := grossProfit - damageWriteOffPaise - opexPaise
	taxableRev := sales.NetSalesPaise - sales.TaxCollectedPaise
	var marginBps int64
	if taxableRev > 0 {
		marginBps = (grossProfit * 10000) / taxableRev
	}
	return DailyEODSnapshot{
		SnapshotID:   ulid.New(),
		TenantID:     tenantID,
		BranchID:     branchID,
		BusinessDate: businessDate,
		ClosedBy:     closedBy,
		ClosedAt:     time.Now().UTC(),
		SalesSummary: sales,
		ProfitSummary: DailyProfitSummary{
			COGS_Paise:            cogsPaise,
			GrossProfitPaise:      grossProfit,
			DamageWriteOffPaise:   damageWriteOffPaise,
			OperatingExpensePaise: opexPaise,
			NetProfitPaise:        netProfit,
			GrossMarginBps:        marginBps,
		},
		InventorySnapshot: invLines,
	}
}
