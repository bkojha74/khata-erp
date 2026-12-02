package gst

import (
	"errors"
	"math"
)

var (
	ErrNegativeAmount = errors.New("amount cannot be negative")
	ErrInvalidRate    = errors.New("gst rate basis points must be between 0 and 10000")
)

type Regime string

const (
	RegimeRegular      Regime = "REGULAR"
	RegimeComposition  Regime = "COMPOSITION"
	RegimeUnregistered Regime = "UNREGISTERED"
)

type TaxCategory string

const (
	CatTaxable  TaxCategory = "TAXABLE"
	CatExempt   TaxCategory = "EXEMPT"
	CatNilRated TaxCategory = "NIL_RATED"
	CatNonGST   TaxCategory = "NON_GST"
)

// LineInput represents a single invoice line before tax computation.
// Quantities are in milli-units (1.000 unit = 1000) and money is in paise (₹1 = 100).
type LineInput struct {
	ItemID            string
	HSNCode           string
	TaxCategory       TaxCategory // Empty defaults to TAXABLE
	QtyMilli          int64
	UnitPricePaise    int64
	DiscountPaise     int64
	BillDiscountPaise int64 // Pro-rated bill-level discount allocated to this line
	GSTRateBps        int64 // Basis points: 500 = 5%, 1200 = 12%, 1800 = 18%, 2800 = 28%
	CessBps           int64 // Optional compensation cess in basis points
	TaxInclusive      bool
}

// LineTaxResult holds deterministic integer-paise GST breakdown for one line.
type LineTaxResult struct {
	TaxablePaise   int64 `json:"taxable_paise"`
	CGSTPaise      int64 `json:"cgst_paise"`
	SGSTPaise      int64 `json:"sgst_paise"`
	IGSTPaise      int64 `json:"igst_paise"`
	CessPaise      int64 `json:"cess_paise"`
	TotalTaxPaise  int64 `json:"total_tax_paise"`
	LineTotalPaise int64 `json:"line_total_paise"`
}

// CalculateLine computes deterministic India GST (CGST+SGST for intra-state,
// IGST for inter-state) using integer paise arithmetic with half-up rounding under REGULAR regime.
func CalculateLine(in LineInput, sellerStateCode, placeOfSupplyState string) (LineTaxResult, error) {
	return CalculateLineWithRegime(in, sellerStateCode, placeOfSupplyState, RegimeRegular)
}

// CalculateLineWithRegime computes India GST honoring tenant GST regime, tax category,
// pre-tax line + pro-rated bill discounts, optional cess, and walk-in B2C state defaults.
func CalculateLineWithRegime(in LineInput, sellerStateCode, placeOfSupplyState string, regime Regime) (LineTaxResult, error) {
	if in.UnitPricePaise < 0 || in.DiscountPaise < 0 || in.BillDiscountPaise < 0 || in.QtyMilli < 0 {
		return LineTaxResult{}, ErrNegativeAmount
	}
	if in.GSTRateBps < 0 || in.GSTRateBps > 10000 || in.CessBps < 0 || in.CessBps > 10000 {
		return LineTaxResult{}, ErrInvalidRate
	}
	if regime == "" {
		regime = RegimeRegular
	}
	cat := in.TaxCategory
	if cat == "" {
		cat = CatTaxable
	}
	if placeOfSupplyState == "" {
		placeOfSupplyState = sellerStateCode
	}

	// Gross line = round((QtyMilli * UnitPricePaise) / 1000)
	grossPaise := divRoundHalfUp(in.QtyMilli*in.UnitPricePaise, 1000)
	netBeforeTaxSplit := grossPaise - in.DiscountPaise - in.BillDiscountPaise
	if netBeforeTaxSplit < 0 {
		netBeforeTaxSplit = 0
	}

	if regime != RegimeRegular || cat != CatTaxable {
		return LineTaxResult{
			TaxablePaise:   netBeforeTaxSplit,
			LineTotalPaise: netBeforeTaxSplit,
		}, nil
	}

	var taxablePaise, gstPaise, cessPaise int64
	combinedRate := in.GSTRateBps + in.CessBps
	if in.TaxInclusive {
		// taxable = net * 10000 / (10000 + gst_bps + cess_bps)
		taxablePaise = divRoundHalfUp(netBeforeTaxSplit*10000, 10000+combinedRate)
		totalCombinedTax := netBeforeTaxSplit - taxablePaise
		if combinedRate > 0 && in.CessBps > 0 {
			cessPaise = divRoundHalfUp(totalCombinedTax*in.CessBps, combinedRate)
			gstPaise = totalCombinedTax - cessPaise
		} else {
			gstPaise = totalCombinedTax
		}
	} else {
		taxablePaise = netBeforeTaxSplit
		gstPaise = divRoundHalfUp(taxablePaise*in.GSTRateBps, 10000)
		if in.CessBps > 0 {
			cessPaise = divRoundHalfUp(taxablePaise*in.CessBps, 10000)
		}
	}

	res := LineTaxResult{
		TaxablePaise:   taxablePaise,
		CessPaise:      cessPaise,
		TotalTaxPaise:  gstPaise,
		LineTotalPaise: taxablePaise + gstPaise + cessPaise,
	}

	isIntraState := sellerStateCode != "" && sellerStateCode == placeOfSupplyState
	if isIntraState {
		// Split tax equally into CGST and SGST; odd paise (if any) stays deterministic.
		res.CGSTPaise = gstPaise / 2
		res.SGSTPaise = gstPaise - res.CGSTPaise
	} else {
		res.IGSTPaise = gstPaise
	}

	return res, nil
}

// AllocateBillDiscount distributes a bill-level discount proportionally across lines
// in integer paise so the allocated parts sum exactly to billDiscountPaise.
func AllocateBillDiscount(lineNets []int64, billDiscountPaise int64) []int64 {
	alloc := make([]int64, len(lineNets))
	if billDiscountPaise <= 0 || len(lineNets) == 0 {
		return alloc
	}
	var total int64
	for _, n := range lineNets {
		if n > 0 {
			total += n
		}
	}
	if total <= 0 {
		return alloc
	}
	if billDiscountPaise > total {
		billDiscountPaise = total
	}
	var assigned int64
	for i, n := range lineNets {
		if n <= 0 {
			continue
		}
		share := (n * billDiscountPaise) / total
		alloc[i] = share
		assigned += share
	}
	rem := billDiscountPaise - assigned
	for i := 0; i < len(lineNets) && rem > 0; i++ {
		if alloc[i] < lineNets[i] {
			alloc[i]++
			rem--
		}
	}
	return alloc
}

// RoundToNearestRupee rounds paise to the nearest ₹1 (100 paise) using half-up
// and returns (roundedTotalPaise, roundOffPaise).
func RoundToNearestRupee(paise int64) (roundedTotalPaise int64, roundOffPaise int64) {
	rem := paise % 100
	if rem == 0 {
		return paise, 0
	}
	if rem >= 50 {
		roundOffPaise = 100 - rem
	} else if rem <= -50 {
		roundOffPaise = -100 - rem
	} else {
		roundOffPaise = -rem
	}
	return paise + roundOffPaise, roundOffPaise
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
