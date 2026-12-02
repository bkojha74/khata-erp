package domain

import (
	"errors"
	"time"

	"github.com/khata-erp/backend/pkg/gst"
	"github.com/khata-erp/backend/pkg/ulid"
)

var (
	ErrEmptyLines      = errors.New("invoice must contain at least one line item")
	ErrPaymentMismatch = errors.New("payment breakdown must equal grand total")
)

type InvoiceStatus string

const (
	InvoiceFinalized InvoiceStatus = "FINALIZED"
	InvoiceVoided    InvoiceStatus = "VOIDED"
)

type SaleLineRequest struct {
	ItemID         string
	SKU            string
	Name           string
	HSNCode        string
	QtyMilli       int64
	UnitPricePaise int64
	DiscountPaise  int64
	GSTRateBps     int64
	TaxInclusive   bool
	UnitWACPaise   int64
}

type InvoiceLine struct {
	ItemID               string `json:"item_id"`
	SKU                  string `json:"sku"`
	Name                 string `json:"name"`
	HSNCode              string `json:"hsn_code"`
	QtyMilli             int64  `json:"qty_milli"`
	UnitPricePaise       int64  `json:"unit_price_paise"`
	DiscountPaise        int64  `json:"discount_paise"`
	TaxablePaise         int64  `json:"taxable_paise"`
	CGSTPaise            int64  `json:"cgst_paise"`
	SGSTPaise            int64  `json:"sgst_paise"`
	IGSTPaise            int64  `json:"igst_paise"`
	LineTotalPaise       int64  `json:"line_total_paise"`
	UnitWACCostPaise     int64  `json:"unit_wac_cost_paise"`
	LineCOGSPaise        int64  `json:"line_cogs_paise"`
	LineGrossProfitPaise int64  `json:"line_gross_profit_paise"`
}

type PaymentBreakdown struct {
	CashPaise          int64 `json:"cash_paise"`
	DigitalPaise       int64 `json:"digital_paise"`
	CreditToKhataPaise int64 `json:"credit_to_khata_paise"`
}

type Invoice struct {
	InvoiceID          string           `json:"invoice_id"`
	TenantID           string           `json:"tenant_id"`
	BranchID           string           `json:"branch_id"`
	TxnID              string           `json:"txn_id"`
	InvoiceNumber      string           `json:"invoice_number"`
	BusinessDate       string           `json:"business_date"`
	CustomerID         string           `json:"customer_id,omitempty"`
	PlaceOfSupplyState string           `json:"place_of_supply_state"`
	Lines              []InvoiceLine    `json:"lines"`
	TaxableTotalPaise  int64            `json:"taxable_total_paise"`
	TaxTotalPaise      int64            `json:"tax_total_paise"`
	GrandTotalPaise    int64            `json:"grand_total_paise"`
	COGSTotalPaise     int64            `json:"cogs_total_paise"`
	GrossProfitPaise   int64            `json:"gross_profit_paise"`
	Payments           PaymentBreakdown `json:"payments"`
	Status             InvoiceStatus    `json:"status"`
	CashierID          string           `json:"cashier_id"`
	CreatedAt          time.Time        `json:"created_at"`
}

// BuildFinalizedInvoice computes GST, COGS, and Gross Profit deterministically.
func BuildFinalizedInvoice(
	tenantID, branchID, invoiceNumber, businessDate, customerID, sellerState, supplyState, cashierID string,
	reqs []SaleLineRequest,
	payments PaymentBreakdown,
) (Invoice, error) {
	if len(reqs) == 0 {
		return Invoice{}, ErrEmptyLines
	}
	inv := Invoice{
		InvoiceID:          ulid.New(),
		TenantID:           tenantID,
		BranchID:           branchID,
		TxnID:              ulid.New(),
		InvoiceNumber:      invoiceNumber,
		BusinessDate:       businessDate,
		CustomerID:         customerID,
		PlaceOfSupplyState: supplyState,
		Lines:              make([]InvoiceLine, 0, len(reqs)),
		Payments:           payments,
		Status:             InvoiceFinalized,
		CashierID:          cashierID,
		CreatedAt:          time.Now().UTC(),
	}

	for _, r := range reqs {
		taxRes, err := gst.CalculateLine(gst.LineInput{
			ItemID:         r.ItemID,
			HSNCode:        r.HSNCode,
			QtyMilli:       r.QtyMilli,
			UnitPricePaise: r.UnitPricePaise,
			DiscountPaise:  r.DiscountPaise,
			GSTRateBps:     r.GSTRateBps,
			TaxInclusive:   r.TaxInclusive,
		}, sellerState, supplyState)
		if err != nil {
			return Invoice{}, err
		}
		lineCOGS := (r.QtyMilli * r.UnitWACPaise) / 1000
		lineProfit := taxRes.TaxablePaise - lineCOGS

		inv.Lines = append(inv.Lines, InvoiceLine{
			ItemID:               r.ItemID,
			SKU:                  r.SKU,
			Name:                 r.Name,
			HSNCode:              r.HSNCode,
			QtyMilli:             r.QtyMilli,
			UnitPricePaise:       r.UnitPricePaise,
			DiscountPaise:        r.DiscountPaise,
			TaxablePaise:         taxRes.TaxablePaise,
			CGSTPaise:            taxRes.CGSTPaise,
			SGSTPaise:            taxRes.SGSTPaise,
			IGSTPaise:            taxRes.IGSTPaise,
			LineTotalPaise:       taxRes.LineTotalPaise,
			UnitWACCostPaise:     r.UnitWACPaise,
			LineCOGSPaise:        lineCOGS,
			LineGrossProfitPaise: lineProfit,
		})
		inv.TaxableTotalPaise += taxRes.TaxablePaise
		inv.TaxTotalPaise += taxRes.TotalTaxPaise
		inv.GrandTotalPaise += taxRes.LineTotalPaise
		inv.COGSTotalPaise += lineCOGS
		inv.GrossProfitPaise += lineProfit
	}

	paid := payments.CashPaise + payments.DigitalPaise + payments.CreditToKhataPaise
	if paid != inv.GrandTotalPaise {
		return Invoice{}, ErrPaymentMismatch
	}
	return inv, nil
}
