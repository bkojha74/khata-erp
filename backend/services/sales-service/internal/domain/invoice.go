package domain

import (
	"errors"
	"fmt"
	"time"

	"github.com/khata-erp/backend/pkg/gst"
	"github.com/khata-erp/backend/pkg/ulid"
)

var (
	ErrEmptyLines      = errors.New("invoice must contain at least one line item")
	ErrPaymentMismatch = errors.New("payment breakdown must equal grand total")
	ErrInvalidReturn   = errors.New("return quantity exceeds sold quantity")
)

type InvoiceStatus string

const (
	InvoiceFinalized           InvoiceStatus = "FINALIZED"
	InvoiceVoided              InvoiceStatus = "VOIDED"
	InvoicePartialReturn       InvoiceStatus = "PARTIAL_RETURN"
	InvoiceFullReturn          InvoiceStatus = "FULL_RETURN"
	InvoiceNeedsReconciliation InvoiceStatus = "NEEDS_RECONCILIATION"
)

type SaleLineRequest struct {
	ItemID         string
	SKU            string
	Name           string
	HSNCode        string
	TaxCategory    gst.TaxCategory
	QtyMilli       int64
	UnitPricePaise int64
	DiscountPaise  int64
	GSTRateBps     int64
	CessBps        int64
	TaxInclusive   bool
	UnitWACPaise   int64
}

type InvoiceOptions struct {
	TxnID               string
	OfflineReceiptRef   string
	CustomerGSTIN       string
	GSTRegime           gst.Regime
	BillDiscountPaise   int64
	EnableRoundOff      bool
	OfflineOrigin       bool
	PriceDriftDetected  bool
	ShiftID             string
	Status              InvoiceStatus
	AutoFillPaymentMode string
}

type InvoiceLine struct {
	ItemID                 string `json:"item_id"`
	SKU                    string `json:"sku"`
	Name                   string `json:"name"`
	HSNCode                string `json:"hsn_code"`
	TaxCategory            string `json:"tax_category,omitempty"`
	QtyMilli               int64  `json:"qty_milli"`
	ReturnedQtyMilli       int64  `json:"returned_qty_milli,omitempty" bson:"returned_qty_milli,omitempty"`
	UnitPricePaise         int64  `json:"unit_price_paise"`
	DiscountPaise          int64  `json:"discount_paise"`
	BillDiscountSharePaise int64  `json:"bill_discount_share_paise,omitempty"`
	TaxablePaise           int64  `json:"taxable_paise"`
	GSTRateBps             int64  `json:"gst_rate_bps"`
	CGSTPaise              int64  `json:"cgst_paise"`
	SGSTPaise              int64  `json:"sgst_paise"`
	IGSTPaise              int64  `json:"igst_paise"`
	CessPaise              int64  `json:"cess_paise,omitempty"`
	LineTotalPaise         int64  `json:"line_total_paise"`
	UnitWACCostPaise       int64  `json:"unit_wac_cost_paise"`
	LineCOGSPaise          int64  `json:"line_cogs_paise"`
	LineGrossProfitPaise   int64  `json:"line_gross_profit_paise"`
}

type PaymentBreakdown struct {
	CashPaise          int64 `json:"cash_paise"`
	DigitalPaise       int64 `json:"digital_paise"`
	CreditToKhataPaise int64 `json:"credit_to_khata_paise"`
}

type Invoice struct {
	InvoiceID                string           `json:"invoice_id" bson:"_id"`
	TenantID                 string           `json:"tenant_id" bson:"tenant_id"`
	BranchID                 string           `json:"branch_id" bson:"branch_id"`
	ShiftID                  string           `json:"shift_id,omitempty" bson:"shift_id,omitempty"`
	TxnID                    string           `json:"txn_id" bson:"txn_id"`
	InvoiceNumber            string           `json:"invoice_number" bson:"invoice_number"`
	OfflineReceiptRef        string           `json:"offline_receipt_ref,omitempty" bson:"offline_receipt_ref,omitempty"`
	BusinessDate             string           `json:"business_date" bson:"business_date"`
	CustomerID               string           `json:"customer_id,omitempty" bson:"customer_id,omitempty"`
	CustomerGSTIN            string           `json:"customer_gstin,omitempty" bson:"customer_gstin,omitempty"`
	PlaceOfSupplyState       string           `json:"place_of_supply_state" bson:"place_of_supply_state"`
	GSTRegimeSnapshot        string           `json:"gst_regime_snapshot,omitempty" bson:"gst_regime_snapshot,omitempty"`
	Lines                    []InvoiceLine    `json:"lines" bson:"lines"`
	TaxableTotalPaise        int64            `json:"taxable_total_paise" bson:"taxable_total_paise"`
	DiscountTotalPaise       int64            `json:"discount_total_paise" bson:"discount_total_paise"`
	TaxTotalPaise            int64            `json:"tax_total_paise" bson:"tax_total_paise"`
	RoundOffPaise            int64            `json:"round_off_paise,omitempty" bson:"round_off_paise,omitempty"`
	GrandTotalPaise          int64            `json:"grand_total_paise" bson:"grand_total_paise"`
	COGSTotalPaise           int64            `json:"cogs_total_paise" bson:"cogs_total_paise"`
	GrossProfitPaise         int64            `json:"gross_profit_paise" bson:"gross_profit_paise"`
	Payments                 PaymentBreakdown `json:"payments" bson:"payments"`
	Status                   InvoiceStatus    `json:"status" bson:"status"`
	OfflineOrigin            bool             `json:"offline_origin,omitempty" bson:"offline_origin,omitempty"`
	PriceDriftDetected       bool             `json:"price_drift_detected,omitempty" bson:"price_drift_detected,omitempty"`
	ReturnedKhataCreditPaise int64            `json:"returned_khata_credit_paise,omitempty" bson:"returned_khata_credit_paise,omitempty"`
	CashierID                string           `json:"cashier_id" bson:"cashier_id"`
	CreatedAt                time.Time        `json:"created_at" bson:"created_at"`
}

type SagaState string

const (
	SagaInitiated     SagaState = "INITIATED"
	SagaStockReserved SagaState = "STOCK_RESERVED"
	SagaKhataPosted   SagaState = "KHATA_POSTED"
	SagaCommitted     SagaState = "COMMITTED"
	SagaCompensating  SagaState = "COMPENSATING"
	SagaRolledBack    SagaState = "ROLLED_BACK"
	SagaFailed        SagaState = "FAILED"
)

type SaleSaga struct {
	SagaID     string    `json:"saga_id" bson:"_id"`
	TenantID   string    `json:"tenant_id" bson:"tenant_id"`
	TxnID      string    `json:"txn_id" bson:"txn_id"`
	State      SagaState `json:"state" bson:"state"`
	LastError  string    `json:"last_error,omitempty" bson:"last_error,omitempty"`
	RetryCount int       `json:"retry_count" bson:"retry_count"`
	CreatedAt  time.Time `json:"created_at" bson:"created_at"`
	UpdatedAt  time.Time `json:"updated_at" bson:"updated_at"`
}

type ReturnLine struct {
	ItemID              string `json:"item_id"`
	QtyMilli            int64  `json:"qty_milli"`
	UnitWACCostPaise    int64  `json:"unit_wac_cost_paise"`
	TaxableReversed     int64  `json:"taxable_reversed_paise"`
	CGSTReversed        int64  `json:"cgst_reversed_paise"`
	SGSTReversed        int64  `json:"sgst_reversed_paise"`
	IGSTReversed        int64  `json:"igst_reversed_paise"`
	CessReversed        int64  `json:"cess_reversed_paise"`
	COGSReversedPaise   int64  `json:"cogs_reversed_paise"`
	ProfitReversedPaise int64  `json:"profit_reversed_paise"`
}

type RefundBreakdown struct {
	KhataCreditReducedPaise int64 `json:"khata_credit_reduced_paise"`
	CashRefundPaise         int64 `json:"cash_refund_paise"`
	DigitalRefundPaise      int64 `json:"digital_refund_paise"`
	StoreCreditPaise        int64 `json:"store_credit_paise"`
}

type SalesReturn struct {
	ReturnID          string          `json:"return_id" bson:"_id"`
	TenantID          string          `json:"tenant_id" bson:"tenant_id"`
	BranchID          string          `json:"branch_id" bson:"branch_id"`
	ShiftID           string          `json:"shift_id,omitempty" bson:"shift_id,omitempty"`
	TxnID             string          `json:"txn_id" bson:"txn_id"`
	CreditNoteNumber  string          `json:"credit_note_number" bson:"credit_note_number"`
	OriginalInvoiceID string          `json:"original_invoice_id" bson:"original_invoice_id"`
	ReturnType        string          `json:"return_type" bson:"return_type"` // VOID | PARTIAL_RETURN | FULL_RETURN
	BusinessDate      string          `json:"business_date" bson:"business_date"`
	Lines             []ReturnLine    `json:"lines" bson:"lines"`
	TotalRefundPaise  int64           `json:"total_refund_paise" bson:"total_refund_paise"`
	RefundBreakdown   RefundBreakdown `json:"refund_breakdown" bson:"refund_breakdown"`
	ReasonCode        string          `json:"reason_code" bson:"reason_code"`
	ApprovedBy        string          `json:"approved_by,omitempty" bson:"approved_by,omitempty"`
	ActorID           string          `json:"actor_id" bson:"actor_id"`
	CreatedAt         time.Time       `json:"created_at" bson:"created_at"`
}

type CashShift struct {
	ShiftID                 string     `json:"shift_id" bson:"_id"`
	TenantID                string     `json:"tenant_id" bson:"tenant_id"`
	BranchID                string     `json:"branch_id" bson:"branch_id"`
	CashierID               string     `json:"cashier_id" bson:"cashier_id"`
	Status                  string     `json:"status" bson:"status"` // OPEN | CLOSED
	OpeningFloatPaise       int64      `json:"opening_float_paise" bson:"opening_float_paise"`
	CashSalesPaise          int64      `json:"cash_sales_paise" bson:"cash_sales_paise"`
	CashKhataCollectedPaise int64      `json:"cash_khata_collected_paise" bson:"cash_khata_collected_paise"`
	CashRefundsPaise        int64      `json:"cash_refunds_paise" bson:"cash_refunds_paise"`
	CashDrawerExpensesPaise int64      `json:"cash_drawer_expenses_paise" bson:"cash_drawer_expenses_paise"`
	ExpectedCashPaise       int64      `json:"expected_cash_paise" bson:"expected_cash_paise"`
	CountedCashPaise        int64      `json:"counted_cash_paise" bson:"counted_cash_paise"`
	VariancePaise           int64      `json:"variance_paise" bson:"variance_paise"`
	OpenedAt                time.Time  `json:"opened_at" bson:"opened_at"`
	ClosedAt                *time.Time `json:"closed_at,omitempty" bson:"closed_at,omitempty"`
}

type OfflineConflict struct {
	ConflictID     string    `json:"conflict_id" bson:"_id"`
	TenantID       string    `json:"tenant_id" bson:"tenant_id"`
	BranchID       string    `json:"branch_id" bson:"branch_id"`
	TxnID          string    `json:"txn_id" bson:"txn_id"`
	IdempotencyKey string    `json:"idempotency_key,omitempty" bson:"idempotency_key,omitempty"`
	DeviceID       string    `json:"device_id,omitempty" bson:"device_id,omitempty"`
	ConflictReason string    `json:"conflict_reason" bson:"conflict_reason"`
	InvoiceID      string    `json:"invoice_id,omitempty" bson:"invoice_id,omitempty"`
	Status         string    `json:"status" bson:"status"` // OPEN | RESOLVED | VOIDED
	ResolvedBy     string    `json:"resolved_by,omitempty" bson:"resolved_by,omitempty"`
	ResolutionNote string    `json:"resolution_note,omitempty" bson:"resolution_note,omitempty"`
	CreatedAt      time.Time `json:"created_at" bson:"created_at"`
}

// BuildFinalizedInvoice computes GST, COGS, and Gross Profit deterministically.
func BuildFinalizedInvoice(
	tenantID, branchID, invoiceNumber, businessDate, customerID, sellerState, supplyState, cashierID string,
	reqs []SaleLineRequest,
	payments PaymentBreakdown,
) (Invoice, error) {
	return BuildFinalizedInvoiceWithOptions(
		tenantID, branchID, invoiceNumber, businessDate, customerID, sellerState, supplyState, cashierID,
		reqs, payments, InvoiceOptions{},
	)
}

// BuildFinalizedInvoiceWithOptions supports GST regimes, pro-rated bill discounts, ₹1 round-off, and offline metadata.
func BuildFinalizedInvoiceWithOptions(
	tenantID, branchID, invoiceNumber, businessDate, customerID, sellerState, supplyState, cashierID string,
	reqs []SaleLineRequest,
	payments PaymentBreakdown,
	opts InvoiceOptions,
) (Invoice, error) {
	if len(reqs) == 0 {
		return Invoice{}, ErrEmptyLines
	}
	if payments.CashPaise < 0 || payments.DigitalPaise < 0 || payments.CreditToKhataPaise < 0 {
		return Invoice{}, fmt.Errorf("%w: negative payment amounts are not allowed", ErrPaymentMismatch)
	}
	if opts.TxnID == "" {
		opts.TxnID = ulid.New()
	}
	if opts.GSTRegime == "" {
		opts.GSTRegime = gst.RegimeRegular
	}
	if supplyState == "" {
		supplyState = sellerState
	}
	if opts.Status == "" {
		opts.Status = InvoiceFinalized
	}

	lineNets := make([]int64, len(reqs))
	for i, r := range reqs {
		gross := (r.QtyMilli * r.UnitPricePaise) / 1000
		net := gross - r.DiscountPaise
		if net < 0 {
			net = 0
		}
		lineNets[i] = net
	}
	billShares := gst.AllocateBillDiscount(lineNets, opts.BillDiscountPaise)

	inv := Invoice{
		InvoiceID:          ulid.New(),
		TenantID:           tenantID,
		BranchID:           branchID,
		ShiftID:            opts.ShiftID,
		TxnID:              opts.TxnID,
		InvoiceNumber:      invoiceNumber,
		OfflineReceiptRef:  opts.OfflineReceiptRef,
		BusinessDate:       businessDate,
		CustomerID:         customerID,
		CustomerGSTIN:      opts.CustomerGSTIN,
		PlaceOfSupplyState: supplyState,
		GSTRegimeSnapshot:  string(opts.GSTRegime),
		Lines:              make([]InvoiceLine, 0, len(reqs)),
		Payments:           payments,
		Status:             opts.Status,
		OfflineOrigin:      opts.OfflineOrigin,
		PriceDriftDetected: opts.PriceDriftDetected,
		CashierID:          cashierID,
		CreatedAt:          time.Now().UTC(),
	}

	for i, r := range reqs {
		taxRes, err := gst.CalculateLineWithRegime(gst.LineInput{
			ItemID:            r.ItemID,
			HSNCode:           r.HSNCode,
			TaxCategory:       r.TaxCategory,
			QtyMilli:          r.QtyMilli,
			UnitPricePaise:    r.UnitPricePaise,
			DiscountPaise:     r.DiscountPaise,
			BillDiscountPaise: billShares[i],
			GSTRateBps:        r.GSTRateBps,
			CessBps:           r.CessBps,
			TaxInclusive:      r.TaxInclusive,
		}, sellerState, supplyState, opts.GSTRegime)
		if err != nil {
			return Invoice{}, err
		}
		lineCOGS := (r.QtyMilli * r.UnitWACPaise) / 1000
		lineProfit := taxRes.TaxablePaise - lineCOGS

		inv.Lines = append(inv.Lines, InvoiceLine{
			ItemID:                 r.ItemID,
			SKU:                    r.SKU,
			Name:                   r.Name,
			HSNCode:                r.HSNCode,
			TaxCategory:            string(r.TaxCategory),
			QtyMilli:               r.QtyMilli,
			UnitPricePaise:         r.UnitPricePaise,
			DiscountPaise:          r.DiscountPaise,
			BillDiscountSharePaise: billShares[i],
			TaxablePaise:           taxRes.TaxablePaise,
			GSTRateBps:             r.GSTRateBps,
			CGSTPaise:              taxRes.CGSTPaise,
			SGSTPaise:              taxRes.SGSTPaise,
			IGSTPaise:              taxRes.IGSTPaise,
			CessPaise:              taxRes.CessPaise,
			LineTotalPaise:         taxRes.LineTotalPaise,
			UnitWACCostPaise:       r.UnitWACPaise,
			LineCOGSPaise:          lineCOGS,
			LineGrossProfitPaise:   lineProfit,
		})
		inv.TaxableTotalPaise += taxRes.TaxablePaise
		inv.DiscountTotalPaise += r.DiscountPaise + billShares[i]
		inv.TaxTotalPaise += taxRes.TotalTaxPaise + taxRes.CessPaise
		inv.GrandTotalPaise += taxRes.LineTotalPaise
		inv.COGSTotalPaise += lineCOGS
		inv.GrossProfitPaise += lineProfit
	}

	if opts.EnableRoundOff {
		rounded, ro := gst.RoundToNearestRupee(inv.GrandTotalPaise)
		inv.GrandTotalPaise = rounded
		inv.RoundOffPaise = ro
	}

	paid := inv.Payments.CashPaise + inv.Payments.DigitalPaise + inv.Payments.CreditToKhataPaise
	if paid == 0 && opts.AutoFillPaymentMode != "" {
		switch opts.AutoFillPaymentMode {
		case "DIGITAL", "UPI", "ONLINE":
			inv.Payments.DigitalPaise = inv.GrandTotalPaise
		default:
			inv.Payments.CashPaise = inv.GrandTotalPaise
		}
		paid = inv.GrandTotalPaise
	}
	if paid != inv.GrandTotalPaise {
		return Invoice{}, fmt.Errorf("%w (paid=%d paise, grand_total=%d paise)", ErrPaymentMismatch, paid, inv.GrandTotalPaise)
	}
	return inv, nil
}

// ComputeSplitRefund resolves split-payment refund order deterministically (KHATA_FIRST by default).
func ComputeSplitRefund(refundPaise, openKhataCreditPaise int64, precedence, cashOrDigitalMode string) RefundBreakdown {
	var out RefundBreakdown
	rem := refundPaise
	if precedence != "CASH_FIRST" && openKhataCreditPaise > 0 && rem > 0 {
		khataCut := openKhataCreditPaise
		if khataCut > rem {
			khataCut = rem
		}
		out.KhataCreditReducedPaise = khataCut
		rem -= khataCut
	}
	if rem > 0 {
		switch cashOrDigitalMode {
		case "DIGITAL", "UPI", "BANK":
			out.DigitalRefundPaise = rem
		case "STORE_CREDIT":
			out.StoreCreditPaise = rem
		default:
			out.CashRefundPaise = rem
		}
	}
	return out
}
