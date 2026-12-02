package gst

import (
	"errors"
	"math"
)

var (
	ErrNegativeAmount = errors.New("amount cannot be negative")
	ErrInvalidRate    = errors.New("gst rate basis points must be between 0 and 10000")
)

// LineInput represents a single invoice line before tax computation.
// Quantities are in milli-units (1.000 unit = 1000) and money is in paise (₹1 = 100).
type LineInput struct {
	ItemID        string
	HSNCode       string
	QtyMilli      int64
	UnitPricePaise int64
	DiscountPaise int64
	GSTRateBps    int64 // Basis points: 500 = 5%, 1200 = 12%, 1800 = 18%, 2800 = 28%
	TaxInclusive  bool
}

// LineTaxResult holds deterministic integer-paise GST breakdown for one line.
type LineTaxResult struct {
	TaxablePaise int64 `json:"taxable_paise"`
	CGSTPaise    int64 `json:"cgst_paise"`
	SGSTPaise    int64 `json:"sgst_paise"`
	IGSTPaise    int64 `json:"igst_paise"`
	TotalTaxPaise int64 `json:"total_tax_paise"`
	LineTotalPaise int64 `json:"line_total_paise"`
}

// CalculateLine computes deterministic India GST (CGST+SGST for intra-state,
// IGST for inter-state) using integer paise arithmetic with half-up rounding.
func CalculateLine(in LineInput, sellerStateCode, placeOfSupplyState string) (LineTaxResult, error) {
	if in.UnitPricePaise < 0 || in.DiscountPaise < 0 || in.QtyMilli < 0 {
		return LineTaxResult{}, ErrNegativeAmount
	}
	if in.GSTRateBps < 0 || in.GSTRateBps > 10000 {
		return LineTaxResult{}, ErrInvalidRate
	}

	// Gross line = round((QtyMilli * UnitPricePaise) / 1000)
	grossPaise := divRoundHalfUp(in.QtyMilli*in.UnitPricePaise, 1000)
	netBeforeTaxSplit := grossPaise - in.DiscountPaise
	if netBeforeTaxSplit < 0 {
		netBeforeTaxSplit = 0
	}

	var taxablePaise, totalTaxPaise int64
	if in.TaxInclusive {
		// taxable = net * 10000 / (10000 + rate_bps)
		taxablePaise = divRoundHalfUp(netBeforeTaxSplit*10000, 10000+in.GSTRateBps)
		totalTaxPaise = netBeforeTaxSplit - taxablePaise
	} else {
		taxablePaise = netBeforeTaxSplit
		totalTaxPaise = divRoundHalfUp(taxablePaise*in.GSTRateBps, 10000)
	}

	res := LineTaxResult{
		TaxablePaise:   taxablePaise,
		TotalTaxPaise:  totalTaxPaise,
		LineTotalPaise: taxablePaise + totalTaxPaise,
	}

	isIntraState := sellerStateCode != "" && sellerStateCode == placeOfSupplyState
	if isIntraState {
		// Split tax equally into CGST and SGST; odd paise (if any) stays deterministic.
		res.CGSTPaise = totalTaxPaise / 2
		res.SGSTPaise = totalTaxPaise - res.CGSTPaise
	} else {
		res.IGSTPaise = totalTaxPaise
	}

	return res, nil
}

func divRoundHalfUp(numerator, denominator int64) int64 {
	if denominator == 0 {
		return 0
	}
	q := numerator / denominator
	rem := int64(math.Abs(float64(numerator % denominator)))
	if rem*2 >= denominator {
		if numerator >= 0 {
			q++
		} else {
			q--
		}
	}
	return q
}
