package domain

import (
	"errors"
	"time"
)

var ErrInsufficientStock = errors.New("insufficient stock for requested sale/adjustment")

type MovementType string

const (
	MovePurchaseIn    MovementType = "PURCHASE_IN"
	MoveSaleOut       MovementType = "SALE_OUT"
	MoveReturnIn      MovementType = "RETURN_IN"
	MoveAdjustPos     MovementType = "ADJUSTMENT_POS"
	MoveAdjustNeg     MovementType = "ADJUSTMENT_NEG"
	MoveDamageWriteOf MovementType = "DAMAGE"
)

type Item struct {
	ItemID            string    `json:"item_id" bson:"_id"`
	TenantID          string    `json:"tenant_id" bson:"tenant_id"`
	BranchID          string    `json:"branch_id" bson:"branch_id"`
	SKU               string    `json:"sku" bson:"sku"`
	Name              string    `json:"name" bson:"name"`
	HSNCode           string    `json:"hsn_code" bson:"hsn_code"`
	GSTRateBps        int64     `json:"gst_rate_bps" bson:"gst_rate_bps"`
	UOM               string    `json:"uom" bson:"uom"`
	CurrentStockMilli int64     `json:"current_stock_milli" bson:"current_stock_milli"`
	ReorderLevelMilli int64     `json:"reorder_level_milli" bson:"reorder_level_milli"`
	WACCostPaise      int64     `json:"wac_cost_paise" bson:"wac_cost_paise"`
	SellingPricePaise int64     `json:"selling_price_paise" bson:"selling_price_paise"`
	Active            bool      `json:"active" bson:"active"`
	SchemaVersion     int       `json:"schema_version" bson:"schema_version"`
	UpdatedAt         time.Time `json:"updated_at" bson:"updated_at"`
}

// StockMovement is an immutable ledger row recording every inventory change.
type StockMovement struct {
	MovementID        string       `json:"movement_id" bson:"_id"`
	TenantID          string       `json:"tenant_id" bson:"tenant_id"`
	BranchID          string       `json:"branch_id" bson:"branch_id"`
	ItemID            string       `json:"item_id" bson:"item_id"`
	TxnID             string       `json:"txn_id" bson:"txn_id"`
	Type              MovementType `json:"type" bson:"type"`
	QtyDeltaMilli     int64        `json:"qty_delta_milli" bson:"qty_delta_milli"`
	BalanceAfterMilli int64        `json:"balance_after_milli" bson:"balance_after_milli"`
	UnitCostPaise     int64        `json:"unit_cost_paise" bson:"unit_cost_paise"`
	ReasonCode        string       `json:"reason_code" bson:"reason_code"`
	ActorID           string       `json:"actor_id" bson:"actor_id"`
	CreatedAt         time.Time    `json:"created_at" bson:"created_at"`
}

// ApplyPurchaseIn recalculates Weighted Average Cost (WAC) deterministically in integer paise.
func (i *Item) ApplyPurchaseIn(qtyMilli int64, purchaseUnitCostPaise int64) {
	if qtyMilli <= 0 {
		return
	}
	existingVal := (i.CurrentStockMilli * i.WACCostPaise) / 1000
	incomingVal := (qtyMilli * purchaseUnitCostPaise) / 1000
	newStock := i.CurrentStockMilli + qtyMilli
	if newStock > 0 {
		i.WACCostPaise = ((existingVal + incomingVal) * 1000) / newStock
	}
	i.CurrentStockMilli = newStock
	i.UpdatedAt = time.Now().UTC()
}

// DeductForSale subtracts stock and returns the WAC unit cost snapshot for accurate COGS/Profit.
func (i *Item) DeductForSale(qtyMilli int64, allowNegative bool) (unitWACPaise int64, err error) {
	if !allowNegative && i.CurrentStockMilli < qtyMilli {
		return 0, ErrInsufficientStock
	}
	i.CurrentStockMilli -= qtyMilli
	i.UpdatedAt = time.Now().UTC()
	return i.WACCostPaise, nil
}
