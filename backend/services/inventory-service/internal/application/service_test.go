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
	"github.com/khata-erp/backend/services/inventory-service/internal/domain"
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

func TestInventory_InterBranchStockTransferDispatchReceiveAndCancel(t *testing.T) {
	ctxAlpha := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1", BranchID: "br_alpha", ActorID: "mgr_alpha", RoleName: "INVENTORY_MANAGER",
	})
	ctxBeta := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID: "ten_1", BranchID: "br_beta", ActorID: "mgr_beta", RoleName: "INVENTORY_MANAGER",
	})
	svc := application.NewService(memory.NewRepo(), db.NewMemorySequenceGenerator(), audit.NewMemoryPublisher(), outbox.NewMemoryStore())

	srcItem, err := svc.CreateItem(ctxAlpha, application.CreateItemInput{
		SKU: "ATT-10KG", Name: "Atta 10kg", HSNCode: "1101", GSTRateBps: 0,
		OpeningStockMilli: 10000, OpeningCostPaise: 32000, SellingPricePaise: 40000,
	})
	if err != nil {
		t.Fatalf("create source item: %v", err)
	}

	// 1. Dispatch 4 units from br_alpha -> br_beta (auto-provisions SKU in br_beta on receive)
	tr, err := svc.CreateStockTransfer(ctxAlpha, application.CreateTransferInput{
		ToBranchID: "br_beta",
		Notes:      "Weekly godown refill",
		Lines:      []application.TransferLineInput{{ItemID: srcItem.ItemID, QtyMilli: 4000}},
	})
	if err != nil || tr.Status != domain.TransferInTransit || tr.TotalQtyMilli != 4000 || tr.TotalValuePaise != 128000 {
		t.Fatalf("CreateStockTransfer failed: tr=%+v err=%v", tr, err)
	}
	alphaItems, _ := svc.ListItems(ctxAlpha)
	if len(alphaItems) != 1 || alphaItems[0].CurrentStockMilli != 6000 {
		t.Fatalf("expected source branch stock reduced to 6000, got %+v", alphaItems)
	}

	// Wrong branch cannot receive a transfer addressed to br_beta.
	if _, err := svc.ReceiveStockTransfer(ctxAlpha, tr.TransferID); err != tenant.ErrCrossBranchAccess {
		t.Fatalf("expected ErrCrossBranchAccess when br_alpha tries to receive br_beta transfer, got %v", err)
	}

	// 2. Destination branch receives transfer -> creates br_beta SKU with 4 units and preserves WAC 32000.
	received, err := svc.ReceiveStockTransfer(ctxBeta, tr.TransferID)
	if err != nil || received.Status != domain.TransferReceived || received.Lines[0].DestItemID == "" {
		t.Fatalf("ReceiveStockTransfer failed: tr=%+v err=%v", received, err)
	}
	betaItems, _ := svc.ListItems(ctxBeta)
	if len(betaItems) != 1 || betaItems[0].CurrentStockMilli != 4000 || betaItems[0].WACCostPaise != 32000 || betaItems[0].SKU != "ATT-10KG" {
		t.Fatalf("expected destination item provisioned with 4000 qty & WAC 32000, got %+v", betaItems)
	}
	// Duplicate receive fails cleanly.
	if _, err := svc.ReceiveStockTransfer(ctxBeta, tr.TransferID); err != application.ErrTransferFinalized {
		t.Fatalf("expected ErrTransferFinalized on double receive, got %v", err)
	}

	// 3. Dispatch 2 more units and cancel -> stock returns to br_alpha (6000 -> 4000 -> 6000).
	tr2, err := svc.CreateStockTransfer(ctxAlpha, application.CreateTransferInput{
		ToBranchID: "br_beta",
		Lines:      []application.TransferLineInput{{ItemID: srcItem.ItemID, QtyMilli: 2000}},
	})
	if err != nil {
		t.Fatalf("second transfer failed: %v", err)
	}
	cancelled, err := svc.CancelStockTransfer(ctxAlpha, tr2.TransferID, "Van breakdown")
	if err != nil || cancelled.Status != domain.TransferCancelled {
		t.Fatalf("CancelStockTransfer failed: %+v err=%v", cancelled, err)
	}
	alphaAfter, _ := svc.ListItems(ctxAlpha)
	if alphaAfter[0].CurrentStockMilli != 6000 {
		t.Fatalf("expected cancelled transfer stock restored to 6000, got %d", alphaAfter[0].CurrentStockMilli)
	}
	if _, err := svc.ListStockTransfers(ctxAlpha, "BOGUS_STATUS", false); err == nil {
		t.Fatalf("expected invalid transfer status filter to return an error")
	}
}
