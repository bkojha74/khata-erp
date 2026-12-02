package gst

import "testing"

func TestCalculateLine_IntraStateExclusive(t *testing.T) {
	res, err := CalculateLine(LineInput{
		ItemID:         "item-1",
		HSNCode:        "1006",
		QtyMilli:       2000,  // 2.000 units
		UnitPricePaise: 50000, // ₹500.00
		DiscountPaise:  0,
		GSTRateBps:     1800, // 18%
		TaxInclusive:   false,
	}, "27", "27") // Maharashtra -> Maharashtra
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.TaxablePaise != 100000 || res.CGSTPaise != 9000 || res.SGSTPaise != 9000 || res.IGSTPaise != 0 {
		t.Fatalf("unexpected intra-state tax result: %+v", res)
	}
	if res.LineTotalPaise != 118000 {
		t.Fatalf("got total %d, want 118000", res.LineTotalPaise)
	}
}

func TestCalculateLine_InterStateInclusive(t *testing.T) {
	res, err := CalculateLine(LineInput{
		ItemID:         "item-2",
		HSNCode:        "8517",
		QtyMilli:       1000,
		UnitPricePaise: 118000, // ₹1,180.00 MRP inclusive of 18% GST
		DiscountPaise:  0,
		GSTRateBps:     1800,
		TaxInclusive:   true,
	}, "27", "29") // Maharashtra -> Karnataka
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.TaxablePaise != 100000 || res.IGSTPaise != 18000 || res.CGSTPaise != 0 || res.SGSTPaise != 0 {
		t.Fatalf("unexpected inter-state inclusive tax result: %+v", res)
	}
	if res.LineTotalPaise != 118000 {
		t.Fatalf("got total %d, want 118000", res.LineTotalPaise)
	}
}

func TestCalculateLineWithRegime_CompositionExemptAndRoundOff(t *testing.T) {
	res, err := CalculateLineWithRegime(LineInput{
		ItemID:         "item-3",
		QtyMilli:       1000,
		UnitPricePaise: 50000,
		GSTRateBps:     1800,
	}, "27", "", RegimeComposition)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.TotalTaxPaise != 0 || res.LineTotalPaise != 50000 {
		t.Fatalf("expected 0 tax under composition regime, got %+v", res)
	}

	alloc := AllocateBillDiscount([]int64{30000, 70000}, 1000)
	if alloc[0]+alloc[1] != 1000 || alloc[0] != 300 || alloc[1] != 700 {
		t.Fatalf("unexpected bill discount allocation: %+v", alloc)
	}

	rounded, roundOff := RoundToNearestRupee(10060)
	if rounded != 10100 || roundOff != 40 {
		t.Fatalf("expected rounded=10100 roundOff=40, got %d, %d", rounded, roundOff)
	}
}
