package domain_test

import (
	"errors"
	"testing"

	"github.com/khata-erp/backend/services/inventory-service/internal/domain"
)

func TestItem_WeightedAverageCostAndDeduction(t *testing.T) {
	item := &domain.Item{
		ItemID:            "itm_1",
		TenantID:          "ten_1",
		CurrentStockMilli: 10000, // 10 units
		WACCostPaise:      10000, // ₹100.00
	}

	// Purchase 10 more units at ₹200.00 -> new WAC should be ₹150.00 (15000 paise)
	item.ApplyPurchaseIn(10000, 20000)
	if item.CurrentStockMilli != 20000 {
		t.Fatalf("expected 20000 milli stock, got %d", item.CurrentStockMilli)
	}
	if item.WACCostPaise != 15000 {
		t.Fatalf("expected WAC 15000 paise, got %d", item.WACCostPaise)
	}

	cost, err := item.DeductForSale(5000, false)
	if err != nil {
		t.Fatalf("unexpected deduction error: %v", err)
	}
	if cost != 15000 || item.CurrentStockMilli != 15000 {
		t.Fatalf("unexpected post-sale state: cost=%d stock=%d", cost, item.CurrentStockMilli)
	}

	if _, err := item.DeductForSale(99000, false); !errors.Is(err, domain.ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}
}
