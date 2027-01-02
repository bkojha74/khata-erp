package domain

import (
	"errors"
	"time"
)

var (
	ErrInsufficientStock = errors.New("insufficient stock for requested sale/adjustment")
	ErrNegativeQuantity  = errors.New("quantity must be strictly positive")
)

type MovementType string

const (
	MoveOpening       MovementType = "OPENING"
	MovePurchaseIn    MovementType = "PURCHASE_IN"
	MoveSaleOut       MovementType = "SALE_OUT"
	MoveReturnIn      MovementType = "RETURN_IN"
	MoveAdjustPos     MovementType = "ADJUSTMENT_POS"
	MoveAdjustNeg     MovementType = "ADJUSTMENT_NEG"
	MoveDamageWriteOf MovementType = "DAMAGE"
	MoveTransferOut   MovementType = "TRANSFER_OUT"
	MoveTransferIn    MovementType = "TRANSFER_IN"
)

type Item struct {
	ItemID             string    `json:"item_id" bson:"_id"`
	TenantID           string    `json:"tenant_id" bson:"tenant_id"`
	BranchID           string    `json:"branch_id" bson:"branch_id"`
	SKU                string    `json:"sku" bson:"sku"`
	Barcode            string    `json:"barcode,omitempty" bson:"barcode,omitempty"`
	Name               string    `json:"name" bson:"name"`
	Category           string    `json:"category,omitempty" bson:"category,omitempty"`
	HSNCode            string    `json:"hsn_code" bson:"hsn_code"`
	TaxCategory        string    `json:"tax_category" bson:"tax_category"` // TAXABLE | EXEMPT | NIL_RATED | NON_GST
	GSTRateBps         int64     `json:"gst_rate_bps" bson:"gst_rate_bps"`
	CessBps            int64     `json:"cess_bps,omitempty" bson:"cess_bps,omitempty"`
	UOM                string    `json:"uom" bson:"uom"`
	CurrentStockMilli  int64     `json:"current_stock_milli" bson:"current_stock_milli"`
	ReorderLevelMilli  int64     `json:"reorder_level_milli" bson:"reorder_level_milli"`
	WACCostPaise       int64     `json:"wac_cost_paise" bson:"wac_cost_paise"`
	SellingPricePaise  int64     `json:"selling_price_paise" bson:"selling_price_paise"`
	OfferLabel         string    `json:"offer_label,omitempty" bson:"offer_label,omitempty"`
	OfferDiscountBps   int64     `json:"offer_discount_bps,omitempty" bson:"offer_discount_bps,omitempty"`
	OfferDiscountPaise int64     `json:"offer_discount_paise,omitempty" bson:"offer_discount_paise,omitempty"`
	ImageURL           string    `json:"image_url,omitempty" bson:"image_url,omitempty"`
	TaxInclusive       bool      `json:"tax_inclusive" bson:"tax_inclusive"`
	Active             bool      `json:"active" bson:"active"`
	SchemaVersion      int       `json:"schema_version" bson:"schema_version"`
	UpdatedAt          time.Time `json:"updated_at" bson:"updated_at"`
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

type ReservationStatus string

const (
	ResReserved  ReservationStatus = "RESERVED"
	ResConfirmed ReservationStatus = "CONFIRMED"
	ResReleased  ReservationStatus = "RELEASED"
)

type ReservationLine struct {
	ItemID       string `json:"item_id"`
	SKU          string `json:"sku"`
	Name         string `json:"name"`
	HSNCode      string `json:"hsn_code"`
	TaxCategory  string `json:"tax_category"`
	GSTRateBps   int64  `json:"gst_rate_bps"`
	CessBps      int64  `json:"cess_bps"`
	TaxInclusive bool   `json:"tax_inclusive"`
	QtyMilli     int64  `json:"qty_milli"`
	UnitWACPaise int64  `json:"unit_wac_paise"`
}

type StockReservation struct {
	ReservationID string            `json:"reservation_id" bson:"_id"`
	TenantID      string            `json:"tenant_id" bson:"tenant_id"`
	BranchID      string            `json:"branch_id" bson:"branch_id"`
	TxnID         string            `json:"txn_id" bson:"txn_id"`
	Lines         []ReservationLine `json:"lines" bson:"lines"`
	Status        ReservationStatus `json:"status" bson:"status"`
	ExpiresAt     time.Time         `json:"expires_at" bson:"expires_at"`
	CreatedAt     time.Time         `json:"created_at" bson:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at" bson:"updated_at"`
}

type Supplier struct {
	SupplierID          string    `json:"supplier_id" bson:"_id"`
	TenantID            string    `json:"tenant_id" bson:"tenant_id"`
	BranchID            string    `json:"branch_id" bson:"branch_id"`
	Name                string    `json:"name" bson:"name"`
	Phone               string    `json:"phone" bson:"phone"`
	PhoneHash           string    `json:"-" bson:"phone_hash,omitempty"`
	GSTIN               string    `json:"gstin,omitempty" bson:"gstin,omitempty"`
	StateCode           string    `json:"state_code" bson:"state_code"`
	PayableBalancePaise int64     `json:"payable_balance_paise" bson:"payable_balance_paise"`
	Active              bool      `json:"active" bson:"active"`
	CreatedAt           time.Time `json:"created_at" bson:"created_at"`
}

type SupplierPayment struct {
	PaymentID   string    `json:"payment_id" bson:"_id"`
	TenantID    string    `json:"tenant_id" bson:"tenant_id"`
	BranchID    string    `json:"branch_id" bson:"branch_id"`
	SupplierID  string    `json:"supplier_id" bson:"supplier_id"`
	AmountPaise int64     `json:"amount_paise" bson:"amount_paise"`
	PaymentMode string    `json:"payment_mode" bson:"payment_mode"` // CASH | BANK_UPI
	ReferenceNo string    `json:"reference_no,omitempty" bson:"reference_no,omitempty"`
	Notes       string    `json:"notes,omitempty" bson:"notes,omitempty"`
	ActorID     string    `json:"actor_id" bson:"actor_id"`
	CreatedAt   time.Time `json:"created_at" bson:"created_at"`
}

type PurchaseLine struct {
	ItemID         string `json:"item_id"`
	QtyMilli       int64  `json:"qty_milli"`
	UnitCostPaise  int64  `json:"unit_cost_paise"`
	TaxablePaise   int64  `json:"taxable_paise"`
	CGSTPaise      int64  `json:"cgst_paise"`
	SGSTPaise      int64  `json:"sgst_paise"`
	IGSTPaise      int64  `json:"igst_paise"`
	CessPaise      int64  `json:"cess_paise"`
	LineTotalPaise int64  `json:"line_total_paise"`
}

type PurchaseBill struct {
	PurchaseID        string         `json:"purchase_id" bson:"_id"`
	TenantID          string         `json:"tenant_id" bson:"tenant_id"`
	BranchID          string         `json:"branch_id" bson:"branch_id"`
	TxnID             string         `json:"txn_id" bson:"txn_id"`
	DocNumber         string         `json:"doc_number" bson:"doc_number"`
	SupplierID        string         `json:"supplier_id" bson:"supplier_id"`
	SupplierInvoiceNo string         `json:"supplier_invoice_no" bson:"supplier_invoice_no"`
	BusinessDate      string         `json:"business_date" bson:"business_date"`
	Lines             []PurchaseLine `json:"lines" bson:"lines"`
	TaxableTotalPaise int64          `json:"taxable_total_paise" bson:"taxable_total_paise"`
	ITCTaxTotalPaise  int64          `json:"itc_tax_total_paise" bson:"itc_tax_total_paise"`
	GrandTotalPaise   int64          `json:"grand_total_paise" bson:"grand_total_paise"`
	PaymentMode       string         `json:"payment_mode" bson:"payment_mode"` // CASH | BANK_UPI | CREDIT_PAYABLE
	ActorID           string         `json:"actor_id" bson:"actor_id"`
	CreatedAt         time.Time      `json:"created_at" bson:"created_at"`
}

type TransferStatus string

const (
	TransferInTransit TransferStatus = "IN_TRANSIT"
	TransferReceived  TransferStatus = "RECEIVED"
	TransferCancelled TransferStatus = "CANCELLED"
)

type StockTransferLine struct {
	SourceItemID string `json:"source_item_id" bson:"source_item_id"`
	DestItemID   string `json:"dest_item_id,omitempty" bson:"dest_item_id,omitempty"`
	SKU          string `json:"sku" bson:"sku"`
	Name         string `json:"name" bson:"name"`
	UOM          string `json:"uom" bson:"uom"`
	QtyMilli     int64  `json:"qty_milli" bson:"qty_milli"`
	UnitWACPaise int64  `json:"unit_wac_paise" bson:"unit_wac_paise"`
	ValuePaise   int64  `json:"value_paise" bson:"value_paise"`
}

// StockTransfer tracks stock moved between branches with in-transit isolation and WAC preservation.
type StockTransfer struct {
	TransferID      string              `json:"transfer_id" bson:"_id"`
	TenantID        string              `json:"tenant_id" bson:"tenant_id"`
	DocNumber       string              `json:"doc_number" bson:"doc_number"`
	TxnID           string              `json:"txn_id" bson:"txn_id"`
	FromBranchID    string              `json:"from_branch_id" bson:"from_branch_id"`
	ToBranchID      string              `json:"to_branch_id" bson:"to_branch_id"`
	Status          TransferStatus      `json:"status" bson:"status"`
	Lines           []StockTransferLine `json:"lines" bson:"lines"`
	TotalQtyMilli   int64               `json:"total_qty_milli" bson:"total_qty_milli"`
	TotalValuePaise int64               `json:"total_value_paise" bson:"total_value_paise"`
	Notes           string              `json:"notes,omitempty" bson:"notes,omitempty"`
	CreatedBy       string              `json:"created_by" bson:"created_by"`
	ReceivedBy      string              `json:"received_by,omitempty" bson:"received_by,omitempty"`
	CancelledBy     string              `json:"cancelled_by,omitempty" bson:"cancelled_by,omitempty"`
	CreatedAt       time.Time           `json:"created_at" bson:"created_at"`
	ReceivedAt      *time.Time          `json:"received_at,omitempty" bson:"received_at,omitempty"`
	CancelledAt     *time.Time          `json:"cancelled_at,omitempty" bson:"cancelled_at,omitempty"`
	UpdatedAt       time.Time           `json:"updated_at" bson:"updated_at"`
}

// ApplyPurchaseIn recalculates Weighted Average Cost (WAC) deterministically in integer paise.
func (i *Item) ApplyPurchaseIn(qtyMilli int64, purchaseUnitCostPaise int64) {
	if qtyMilli <= 0 {
		return
	}
	existingStock := i.CurrentStockMilli
	if existingStock < 0 {
		existingStock = 0
	}
	existingVal := (existingStock * i.WACCostPaise) / 1000
	incomingVal := (qtyMilli * purchaseUnitCostPaise) / 1000
	newStock := i.CurrentStockMilli + qtyMilli
	if newStock > 0 {
		denom := existingStock + qtyMilli
		i.WACCostPaise = ((existingVal + incomingVal) * 1000) / denom
	}
	i.CurrentStockMilli = newStock
	i.UpdatedAt = time.Now().UTC()
}

// ApplyReturnIn restores returned stock at the original invoice line's WAC cost snapshot.
func (i *Item) ApplyReturnIn(qtyMilli int64, originalUnitWACPaise int64) {
	i.ApplyPurchaseIn(qtyMilli, originalUnitWACPaise)
}

// DeductForSale subtracts stock and returns the WAC unit cost snapshot for accurate COGS/Profit.
func (i *Item) DeductForSale(qtyMilli int64, allowNegative bool) (unitWACPaise int64, err error) {
	if qtyMilli <= 0 {
		return 0, ErrNegativeQuantity
	}
	if !allowNegative && i.CurrentStockMilli < qtyMilli {
		return 0, ErrInsufficientStock
	}
	i.CurrentStockMilli -= qtyMilli
	i.UpdatedAt = time.Now().UTC()
	return i.WACCostPaise, nil
}
