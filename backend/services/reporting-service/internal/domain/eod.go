package domain

import (
	"sort"
	"strings"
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

type PurchaseITCLineInput struct {
	TaxablePaise int64 `json:"taxable_paise"`
	CGSTPaise    int64 `json:"cgst_paise"`
	SGSTPaise    int64 `json:"sgst_paise"`
	IGSTPaise    int64 `json:"igst_paise"`
	CessPaise    int64 `json:"cess_paise"`
}

type PurchaseITCInput struct {
	PurchaseID        string                 `json:"purchase_id"`
	BranchID          string                 `json:"branch_id"`
	BusinessDate      string                 `json:"business_date"`
	TaxableTotalPaise int64                  `json:"taxable_total_paise"`
	ITCTaxTotalPaise  int64                  `json:"itc_tax_total_paise"`
	Lines             []PurchaseITCLineInput `json:"lines"`
}

type GSTTaxBreakdown struct {
	TaxablePaise  int64 `json:"taxable_paise"`
	CGSTPaise     int64 `json:"cgst_paise"`
	SGSTPaise     int64 `json:"sgst_paise"`
	IGSTPaise     int64 `json:"igst_paise"`
	CessPaise     int64 `json:"cess_paise"`
	TotalTaxPaise int64 `json:"total_tax_paise"`
}

// MonthlyGSTReport summarizes GSTR-3B output GST collected, purchase Input Tax Credit (ITC),
// and net tax payable to the tax department for a calendar month (YYYY-MM).
type MonthlyGSTReport struct {
	TenantID             string           `json:"tenant_id"`
	Month                string           `json:"month"`
	InvoiceCount         int64            `json:"invoice_count"`
	ReturnCount          int64            `json:"return_count"`
	PurchaseBillCount    int64            `json:"purchase_bill_count"`
	B2BCount             int64            `json:"b2b_count"`
	B2CCount             int64            `json:"b2c_count"`
	OutputTax            GSTTaxBreakdown  `json:"output_tax"`
	InputTaxCredit       GSTTaxBreakdown  `json:"input_tax_credit"`
	NetTaxPayable        GSTTaxBreakdown  `json:"net_tax_payable"`
	TotalNetPayablePaise int64            `json:"total_net_payable_paise"`
	ITCCarryForwardPaise int64            `json:"itc_carry_forward_paise"`
	Status               string           `json:"status"` // TAX_DUE | ITC_SURPLUS | NIL_FILING
	RateBreakdown        []GSTRRateBucket `json:"rate_breakdown"`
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

type ProfitDimension struct {
	Key              string `json:"key"`
	Label            string `json:"label"`
	RevenuePaise     int64  `json:"revenue_paise"`
	COGSPaise        int64  `json:"cogs_paise"`
	GrossProfitPaise int64  `json:"gross_profit_paise"`
	MarginBps        int64  `json:"margin_bps"`
	InvoiceCount     int64  `json:"invoice_count,omitempty"`
}

type ProfitBreakdownReport struct {
	TenantID           string             `json:"tenant_id"`
	BranchID           string             `json:"branch_id"`
	BusinessDate       string             `json:"business_date"`
	Summary            DailyProfitSummary `json:"summary"`
	ByItem             []ProfitDimension  `json:"by_item"`
	ByCategory         []ProfitDimension  `json:"by_category"`
	ByCashier          []ProfitDimension  `json:"by_cashier"`
	ByPaymentMode      []ProfitDimension  `json:"by_payment_mode"`
	CashCollectedPaise int64              `json:"cash_collected_paise"`
	CreditIssuedPaise  int64              `json:"credit_issued_paise"`
}

type ProjectedSaleLine struct {
	ItemID               string `json:"item_id" bson:"item_id"`
	SKU                  string `json:"sku" bson:"sku"`
	Name                 string `json:"name" bson:"name"`
	TaxCategory          string `json:"tax_category,omitempty" bson:"tax_category,omitempty"`
	QtyMilli             int64  `json:"qty_milli" bson:"qty_milli"`
	TaxablePaise         int64  `json:"taxable_paise" bson:"taxable_paise"`
	GSTRateBps           int64  `json:"gst_rate_bps" bson:"gst_rate_bps"`
	CGSTPaise            int64  `json:"cgst_paise" bson:"cgst_paise"`
	SGSTPaise            int64  `json:"sgst_paise" bson:"sgst_paise"`
	IGSTPaise            int64  `json:"igst_paise" bson:"igst_paise"`
	CessPaise            int64  `json:"cess_paise,omitempty" bson:"cess_paise,omitempty"`
	LineTotalPaise       int64  `json:"line_total_paise" bson:"line_total_paise"`
	LineCOGSPaise        int64  `json:"line_cogs_paise" bson:"line_cogs_paise"`
	LineGrossProfitPaise int64  `json:"line_gross_profit_paise" bson:"line_gross_profit_paise"`
}

type ProjectedPayment struct {
	CashPaise          int64 `json:"cash_paise" bson:"cash_paise"`
	DigitalPaise       int64 `json:"digital_paise" bson:"digital_paise"`
	CreditToKhataPaise int64 `json:"credit_to_khata_paise" bson:"credit_to_khata_paise"`
}

// ProjectedSale stores an invoice or return projection for real-time GSTR & profit reporting.
type ProjectedSale struct {
	InvoiceID         string              `json:"invoice_id" bson:"_id"`
	TenantID          string              `json:"tenant_id" bson:"tenant_id"`
	BranchID          string              `json:"branch_id" bson:"branch_id"`
	BusinessDate      string              `json:"business_date" bson:"business_date"`
	CustomerGSTIN     string              `json:"customer_gstin,omitempty" bson:"customer_gstin,omitempty"`
	CashierID         string              `json:"cashier_id" bson:"cashier_id"`
	Status            string              `json:"status" bson:"status"`
	TaxableTotalPaise int64               `json:"taxable_total_paise" bson:"taxable_total_paise"`
	TaxTotalPaise     int64               `json:"tax_total_paise" bson:"tax_total_paise"`
	RoundOffPaise     int64               `json:"round_off_paise,omitempty" bson:"round_off_paise,omitempty"`
	GrandTotalPaise   int64               `json:"grand_total_paise" bson:"grand_total_paise"`
	COGSTotalPaise    int64               `json:"cogs_total_paise" bson:"cogs_total_paise"`
	Payments          ProjectedPayment    `json:"payments" bson:"payments"`
	Lines             []ProjectedSaleLine `json:"lines" bson:"lines"`
}

// ComputeGSTRSummary aggregates GST rate buckets and B2B/B2C counts from sales.
func ComputeGSTRSummary(tenantID, businessDate string, sales []ProjectedSale) GSTRSummary {
	out := GSTRSummary{
		TenantID:     tenantID,
		BusinessDate: businessDate,
	}
	buckets := make(map[int64]*GSTRRateBucket)
	for _, s := range sales {
		if s.Status == "VOIDED" {
			continue
		}
		if s.GrandTotalPaise > 0 {
			if s.CustomerGSTIN != "" {
				out.B2BCount++
			} else {
				out.B2CCount++
			}
		}
		out.TotalTaxable += s.TaxableTotalPaise
		out.TotalTax += s.TaxTotalPaise
		for _, ln := range s.Lines {
			b, ok := buckets[ln.GSTRateBps]
			if !ok {
				b = &GSTRRateBucket{GSTRateBps: ln.GSTRateBps}
				buckets[ln.GSTRateBps] = b
			}
			b.TaxablePaise += ln.TaxablePaise
			b.CGSTPaise += ln.CGSTPaise
			b.SGSTPaise += ln.SGSTPaise
			b.IGSTPaise += ln.IGSTPaise
			b.CessPaise += ln.CessPaise
		}
	}
	rates := make([]int64, 0, len(buckets))
	for rate := range buckets {
		rates = append(rates, rate)
	}
	sort.Slice(rates, func(i, j int) bool { return rates[i] < rates[j] })
	out.RateBreakdown = make([]GSTRRateBucket, 0, len(rates))
	for _, rate := range rates {
		out.RateBreakdown = append(out.RateBreakdown, *buckets[rate])
	}
	return out
}

// ComputeMonthlyGSTReport aggregates Output GST on sales minus Input Tax Credit (ITC) on purchases
// for a given YYYY-MM month to calculate net tax payable to the tax department.
func ComputeMonthlyGSTReport(tenantID, month string, sales []ProjectedSale, purchases []PurchaseITCInput) MonthlyGSTReport {
	out := MonthlyGSTReport{
		TenantID: tenantID,
		Month:    month,
	}
	buckets := make(map[int64]*GSTRRateBucket)

	for _, s := range sales {
		if s.Status == "VOIDED" {
			continue
		}
		if month != "" && !strings.HasPrefix(s.BusinessDate, month) {
			continue
		}
		if s.GrandTotalPaise < 0 {
			out.ReturnCount++
		} else {
			out.InvoiceCount++
			if s.CustomerGSTIN != "" {
				out.B2BCount++
			} else {
				out.B2CCount++
			}
		}
		out.OutputTax.TaxablePaise += s.TaxableTotalPaise
		if len(s.Lines) > 0 {
			for _, ln := range s.Lines {
				out.OutputTax.CGSTPaise += ln.CGSTPaise
				out.OutputTax.SGSTPaise += ln.SGSTPaise
				out.OutputTax.IGSTPaise += ln.IGSTPaise
				out.OutputTax.CessPaise += ln.CessPaise

				b, ok := buckets[ln.GSTRateBps]
				if !ok {
					b = &GSTRRateBucket{GSTRateBps: ln.GSTRateBps}
					buckets[ln.GSTRateBps] = b
				}
				b.TaxablePaise += ln.TaxablePaise
				b.CGSTPaise += ln.CGSTPaise
				b.SGSTPaise += ln.SGSTPaise
				b.IGSTPaise += ln.IGSTPaise
				b.CessPaise += ln.CessPaise
			}
		} else {
			// Credit-note projections without line breakdown still adjust CGST/SGST evenly.
			out.OutputTax.CGSTPaise += s.TaxTotalPaise / 2
			out.OutputTax.SGSTPaise += s.TaxTotalPaise - (s.TaxTotalPaise / 2)
		}
		out.OutputTax.TotalTaxPaise += s.TaxTotalPaise
	}
	if out.OutputTax.TotalTaxPaise < 0 {
		out.OutputTax.TotalTaxPaise = 0
	}

	for _, p := range purchases {
		if month != "" && !strings.HasPrefix(p.BusinessDate, month) {
			continue
		}
		out.PurchaseBillCount++
		out.InputTaxCredit.TaxablePaise += p.TaxableTotalPaise
		if len(p.Lines) > 0 {
			for _, ln := range p.Lines {
				out.InputTaxCredit.CGSTPaise += ln.CGSTPaise
				out.InputTaxCredit.SGSTPaise += ln.SGSTPaise
				out.InputTaxCredit.IGSTPaise += ln.IGSTPaise
				out.InputTaxCredit.CessPaise += ln.CessPaise
			}
		} else {
			out.InputTaxCredit.CGSTPaise += p.ITCTaxTotalPaise / 2
			out.InputTaxCredit.SGSTPaise += p.ITCTaxTotalPaise - (p.ITCTaxTotalPaise / 2)
		}
		out.InputTaxCredit.TotalTaxPaise += p.ITCTaxTotalPaise
	}

	diff := func(a, b int64) int64 {
		if a > b {
			return a - b
		}
		return 0
	}
	out.NetTaxPayable = GSTTaxBreakdown{
		TaxablePaise: out.OutputTax.TaxablePaise,
		CGSTPaise:    diff(out.OutputTax.CGSTPaise, out.InputTaxCredit.CGSTPaise),
		SGSTPaise:    diff(out.OutputTax.SGSTPaise, out.InputTaxCredit.SGSTPaise),
		IGSTPaise:    diff(out.OutputTax.IGSTPaise, out.InputTaxCredit.IGSTPaise),
		CessPaise:    diff(out.OutputTax.CessPaise, out.InputTaxCredit.CessPaise),
	}
	netTotal := out.OutputTax.TotalTaxPaise - out.InputTaxCredit.TotalTaxPaise
	if netTotal > 0 {
		out.TotalNetPayablePaise = netTotal
		out.NetTaxPayable.TotalTaxPaise = netTotal
		out.Status = "TAX_DUE"
	} else if netTotal < 0 {
		out.ITCCarryForwardPaise = -netTotal
		out.Status = "ITC_SURPLUS"
	} else {
		out.Status = "NIL_FILING"
	}

	rates := make([]int64, 0, len(buckets))
	for rate := range buckets {
		rates = append(rates, rate)
	}
	sort.Slice(rates, func(i, j int) bool { return rates[i] < rates[j] })
	out.RateBreakdown = make([]GSTRRateBucket, 0, len(rates))
	for _, rate := range rates {
		out.RateBreakdown = append(out.RateBreakdown, *buckets[rate])
	}
	return out
}

// ComputeProfitBreakdown builds multi-dimensional profit analytics and accrual vs cash summaries.
func ComputeProfitBreakdown(tenantID, branchID, businessDate string, sales []ProjectedSale, opexPaise int64) ProfitBreakdownReport {
	byItem := make(map[string]*ProfitDimension)
	byCat := make(map[string]*ProfitDimension)
	byCashier := make(map[string]*ProfitDimension)
	payMap := map[string]*ProfitDimension{
		"CASH":         {Key: "CASH", Label: "Cash"},
		"DIGITAL":      {Key: "DIGITAL", Label: "Digital / UPI / Card"},
		"CREDIT_KHATA": {Key: "CREDIT_KHATA", Label: "Credit to Khata"},
	}

	var totalRev, totalCOGS, cashCollected, creditIssued int64
	addDim := func(m map[string]*ProfitDimension, key, label string, rev, cogs int64, count int64) {
		if key == "" {
			key = "UNKNOWN"
			label = "Unknown"
		}
		d, ok := m[key]
		if !ok {
			d = &ProfitDimension{Key: key, Label: label}
			m[key] = d
		}
		d.RevenuePaise += rev
		d.COGSPaise += cogs
		d.GrossProfitPaise = d.RevenuePaise - d.COGSPaise
		if d.RevenuePaise > 0 {
			d.MarginBps = (d.GrossProfitPaise * 10000) / d.RevenuePaise
		}
		d.InvoiceCount += count
	}

	for _, s := range sales {
		if s.Status == "VOIDED" {
			continue
		}
		totalRev += s.TaxableTotalPaise
		totalCOGS += s.COGSTotalPaise
		cashCollected += s.Payments.CashPaise + s.Payments.DigitalPaise
		creditIssued += s.Payments.CreditToKhataPaise

		addDim(byCashier, s.CashierID, s.CashierID, s.TaxableTotalPaise, s.COGSTotalPaise, 1)

		payMap["CASH"].RevenuePaise += s.Payments.CashPaise
		payMap["DIGITAL"].RevenuePaise += s.Payments.DigitalPaise
		payMap["CREDIT_KHATA"].RevenuePaise += s.Payments.CreditToKhataPaise
		if s.Payments.CashPaise > 0 {
			payMap["CASH"].InvoiceCount++
		}
		if s.Payments.DigitalPaise > 0 {
			payMap["DIGITAL"].InvoiceCount++
		}
		if s.Payments.CreditToKhataPaise > 0 {
			payMap["CREDIT_KHATA"].InvoiceCount++
		}

		for _, ln := range s.Lines {
			label := ln.Name
			if label == "" {
				label = ln.SKU
			}
			addDim(byItem, ln.ItemID, label, ln.TaxablePaise, ln.LineCOGSPaise, 1)
			cat := ln.TaxCategory
			if cat == "" {
				cat = "GENERAL"
			}
			addDim(byCat, cat, cat, ln.TaxablePaise, ln.LineCOGSPaise, 1)
		}
	}

	toSorted := func(m map[string]*ProfitDimension) []ProfitDimension {
		out := make([]ProfitDimension, 0, len(m))
		for _, v := range m {
			out = append(out, *v)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].GrossProfitPaise == out[j].GrossProfitPaise {
				return out[i].Key < out[j].Key
			}
			return out[i].GrossProfitPaise > out[j].GrossProfitPaise
		})
		return out
	}

	grossProfit := totalRev - totalCOGS
	var marginBps int64
	if totalRev > 0 {
		marginBps = (grossProfit * 10000) / totalRev
	}
	return ProfitBreakdownReport{
		TenantID:     tenantID,
		BranchID:     branchID,
		BusinessDate: businessDate,
		Summary: DailyProfitSummary{
			NetTaxableRevenuePaise: totalRev,
			COGS_Paise:             totalCOGS,
			GrossProfitPaise:       grossProfit,
			OperatingExpensePaise:  opexPaise,
			NetProfitPaise:         grossProfit - opexPaise,
			GrossMarginBps:         marginBps,
			CashCollectedPaise:     cashCollected,
		},
		ByItem:             toSorted(byItem),
		ByCategory:         toSorted(byCat),
		ByCashier:          toSorted(byCashier),
		ByPaymentMode:      []ProfitDimension{*payMap["CASH"], *payMap["DIGITAL"], *payMap["CREDIT_KHATA"]},
		CashCollectedPaise: cashCollected,
		CreditIssuedPaise:  creditIssued,
	}
}
