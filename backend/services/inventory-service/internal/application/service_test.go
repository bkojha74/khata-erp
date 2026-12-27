package application_test

import (
	"context"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/inventory-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/inventory-service/internal/application"
)

func TestInventory_PurchaseWAC_ReserveReleaseAndReturn(t *testing.T) {
	svc := application.NewService(memory.NewRepo(), db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		BranchID: "br_1",
		ActorID:  "usr_mgr",
		RoleName: "INVENTORY_MANAGER",
	})

	item, err := svc.CreateItem(ctx, application.CreateItemInput{
		SKU:               "RICE-5KG",
		Name:              "Basmati Rice 5kg",
		HSNCode:           "1006",
		GSTRateBps:        500,
		OpeningStockMilli: 10000,
		OpeningCostPaise:  30000, // ₹300
		SellingPricePaise: 50000,
		ReorderLevelMilli: 5000,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	sup, _ := svc.CreateSupplier(ctx, application.CreateSupplierInput{Name: "Agro Mills", Phone: "9999999999", StateCode: "27"})
	bill, err := svc.RecordPurchaseBill(ctx, application.RecordPurchaseInput{
		SupplierID:        sup.SupplierID,
		SupplierInvoiceNo: "SUP-001",
		BuyerStateCode:    "27",
		PaymentMode:       "CREDIT_PAYABLE",
		Lines: []application.PurchaseLineInput{
			{ItemID: item.ItemID, QtyMilli: 10000, UnitCostPaise: 40000}, // ₹400 -> new WAC ₹350
		},
	})
	if err != nil || bill.ITCTaxTotalPaise != 20000 {
		t.Fatalf("record purchase failed: bill=%+v err=%v", bill, err)
	}

	txnID := ulid.New()
	res, err := svc.ReserveStock(ctx, application.ReserveStockInput{
		TxnID:               txnID,
		NegativeStockPolicy: "BLOCK",
		Lines:               []application.ReserveLineInput{{ItemID: item.ItemID, QtyMilli: 4000}},
	})
	if err != nil || res.Lines[0].UnitWACPaise != 35000 {
		t.Fatalf("reserve failed: res=%+v err=%v", res, err)
	}

	// Idempotent repeat reserve returns identical reservation without double-deducting
	resRepeat, err := svc.ReserveStock(ctx, application.ReserveStockInput{
		TxnID: txnID,
		Lines: []application.ReserveLineInput{{ItemID: item.ItemID, QtyMilli: 4000}},
	})
	if err != nil || resRepeat.ReservationID != res.ReservationID {
		t.Fatalf("expected idempotent reservation, got %+v err=%v", resRepeat, err)
	}

	// Release and confirm stock returned to 20000 milli
	if _, err := svc.ReleaseReservation(ctx, txnID); err != nil {
		t.Fatalf("release failed: %v", err)
	}
	items, _ := svc.ListItems(ctx)
	if items[0].CurrentStockMilli != 20000 {
		t.Fatalf("expected stock restored to 20000, got %d", items[0].CurrentStockMilli)
	}
}

func TestInventory_IsolatesStockByBranch(t *testing.T) {
	svc := application.NewService(memory.NewRepo(), db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	ctxA := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		BranchID: "br_alpha",
		ActorID:  "usr_1",
		RoleName: "INVENTORY_MANAGER",
	})
	ctxB := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1",
		BranchID: "br_beta",
		ActorID:  "usr_2",
		RoleName: "CASHIER",
	})

	itemA, err := svc.CreateItem(ctxA, application.CreateItemInput{
		SKU:               "RICE-A",
		Name:              "Alpha Rice",
		HSNCode:           "1006",
		GSTRateBps:        0,
		OpeningStockMilli: 5000,
		SellingPricePaise: 10000,
	})
	if err != nil {
		t.Fatalf("create branch A item failed: %v", err)
	}

	itemsA, _ := svc.ListItems(ctxA)
	itemsB, _ := svc.ListItems(ctxB)
	if len(itemsA) != 1 || len(itemsB) != 0 {
		t.Fatalf("expected 1 item in branch A and 0 in branch B, got A=%d B=%d", len(itemsA), len(itemsB))
	}

	// Branch B inventory management only sees Branch B items, and cannot manually adjust Branch A's item
	if _, err := svc.AdjustStock(ctxB, application.AdjustStockInput{
		ItemID:        itemA.ItemID,
		QtyDeltaMilli: 1000,
		Type:          "ADJUSTMENT_POS",
		ReasonCode:    "TEST",
	}); err != tenant.ErrCrossBranchAccess {
		t.Fatalf("expected ErrCrossBranchAccess adjusting another branch's item, got %v", err)
	}

	// POS all-branch lookup at Branch B counter sees Branch A's item and can sell/reserve it cleanly
	allAtB, _ := svc.SearchItems(ctxB, "", "", true)
	if len(allAtB) != 1 || allAtB[0].BranchID != "br_alpha" {
		t.Fatalf("expected all-branch POS lookup to include br_alpha item, got %+v", allAtB)
	}
	res, err := svc.ReserveStock(ctxB, application.ReserveStockInput{
		TxnID: ulid.New(),
		Lines: []application.ReserveLineInput{{ItemID: itemA.ItemID, QtyMilli: 1000}},
	})
	if err != nil || len(res.Lines) != 1 {
		t.Fatalf("expected POS sale from Branch B counter to reserve Branch A item, got res=%+v err=%v", res, err)
	}
}

func TestInventory_SupplierPaymentSettlement(t *testing.T) {
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1", BranchID: "br_1", ActorID: "usr_1", RoleName: "INVENTORY_MANAGER",
	})
	svc := application.NewService(memory.NewRepo(), db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())
	it, _ := svc.CreateItem(ctx, application.CreateItemInput{
		SKU: "SUGAR", Name: "Sugar", HSNCode: "1701", GSTRateBps: 500, OpeningStockMilli: 0, SellingPricePaise: 5000,
	})
	sup, _ := svc.CreateSupplier(ctx, application.CreateSupplierInput{Name: "Sweet Mills", Phone: "9888888888", StateCode: "27"})
	bill, err := svc.RecordPurchaseBill(ctx, application.RecordPurchaseInput{
		SupplierID: sup.SupplierID, SupplierInvoiceNo: "SM-10", BusinessDate: "2026-12-26", BuyerStateCode: "27",
		PaymentMode: "CREDIT_PAYABLE",
		Lines:       []application.PurchaseLineInput{{ItemID: it.ItemID, QtyMilli: 1000, UnitCostPaise: 4000}},
	})
	if err != nil || bill.GrandTotalPaise != 4200 {
		t.Fatalf("expected ₹42 payable purchase bill, got %+v err=%v", bill, err)
	}
	updatedSup, pay, err := svc.RecordSupplierPayment(ctx, sup.SupplierID, application.SupplierPaymentInput{
		AmountPaise: 2200, PaymentMode: "BANK_UPI", ReferenceNo: "UTR-991",
	})
	if err != nil || updatedSup.PayableBalancePaise != 2000 || pay.AmountPaise != 2200 {
		t.Fatalf("expected payable reduced to 2000, got sup=%+v pay=%+v err=%v", updatedSup, pay, err)
	}
	if _, _, err := svc.RecordSupplierPayment(ctx, sup.SupplierID, application.SupplierPaymentInput{AmountPaise: 5000}); err == nil {
		t.Fatalf("expected error when supplier payment exceeds payable balance")
	}
}
