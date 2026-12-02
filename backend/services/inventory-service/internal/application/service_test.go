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
