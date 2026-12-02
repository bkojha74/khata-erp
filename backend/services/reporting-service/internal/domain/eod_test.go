package domain_test

import (
	"testing"

	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
)

func TestGenerateEODSnapshot_ComputesMarginAndNetProfit(t *testing.T) {
	snap := domain.GenerateEODSnapshot(
		"ten_1", "br_1", "2026-12-02", "usr_mgr",
		domain.DailySalesSummary{
			InvoiceCount:       12,
			GrossSalesPaise:    1180000, // ₹11,800 incl ₹1,800 tax -> ₹10,000 taxable
			NetSalesPaise:      1180000,
			TaxCollectedPaise:  180000,
			CashPaise:          500000,
			DigitalPaise:       380000,
			CreditToKhataPaise: 300000,
		},
		700000, // COGS ₹7,000
		20000,  // Damage ₹200
		30000,  // Opex ₹300
		nil,
	)

	if snap.ProfitSummary.GrossProfitPaise != 300000 {
		t.Fatalf("expected gross profit 300000, got %d", snap.ProfitSummary.GrossProfitPaise)
	}
	if snap.ProfitSummary.NetProfitPaise != 250000 {
		t.Fatalf("expected net profit 250000, got %d", snap.ProfitSummary.NetProfitPaise)
	}
	if snap.ProfitSummary.GrossMarginBps != 3000 {
		t.Fatalf("expected 30%% margin (3000 bps), got %d", snap.ProfitSummary.GrossMarginBps)
	}
}
