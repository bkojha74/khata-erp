package domain

import "time"

type OrderStatus string

const (
	OrderPlaced         OrderStatus = "PLACED"
	OrderPacking        OrderStatus = "PACKING"
	OrderInvoiced       OrderStatus = "INVOICED"
	OrderOutForDelivery OrderStatus = "OUT_FOR_DELIVERY"
	OrderReadyForPickup OrderStatus = "READY_FOR_PICKUP"
	OrderDelivered      OrderStatus = "DELIVERED"
	OrderPickedUp       OrderStatus = "PICKED_UP"
	OrderCancelled      OrderStatus = "CANCELLED"
)

type CustomerOrderLine struct {
	ItemID             string `json:"item_id" bson:"item_id"`
	BranchID           string `json:"branch_id,omitempty" bson:"branch_id,omitempty"`
	SKU                string `json:"sku" bson:"sku"`
	Name               string `json:"name" bson:"name"`
	UOM                string `json:"uom,omitempty" bson:"uom,omitempty"`
	HSNCode            string `json:"hsn_code,omitempty" bson:"hsn_code,omitempty"`
	TaxCategory        string `json:"tax_category,omitempty" bson:"tax_category,omitempty"`
	QtyMilli           int64  `json:"qty_milli" bson:"qty_milli"`
	UnitPricePaise     int64  `json:"unit_price_paise" bson:"unit_price_paise"`
	OfferDiscountPaise int64  `json:"offer_discount_paise" bson:"offer_discount_paise"`
	GSTRateBps         int64  `json:"gst_rate_bps" bson:"gst_rate_bps"`
	CessBps            int64  `json:"cess_bps,omitempty" bson:"cess_bps,omitempty"`
	TaxInclusive       bool   `json:"tax_inclusive" bson:"tax_inclusive"`
	LineTotalPaise     int64  `json:"line_total_paise" bson:"line_total_paise"`
}

type PaymentAttempt struct {
	AttemptID        string    `json:"attempt_id" bson:"attempt_id"`
	Provider         string    `json:"provider" bson:"provider"`
	GatewayOrderID   string    `json:"gateway_order_id,omitempty" bson:"gateway_order_id,omitempty"`
	PaymentID        string    `json:"payment_id,omitempty" bson:"payment_id,omitempty"`
	Method           string    `json:"method,omitempty" bson:"method,omitempty"`
	Status           string    `json:"status" bson:"status"`
	ErrorCode        string    `json:"error_code,omitempty" bson:"error_code,omitempty"`
	ErrorReason      string    `json:"error_reason,omitempty" bson:"error_reason,omitempty"`
	ErrorSource      string    `json:"error_source,omitempty" bson:"error_source,omitempty"`
	ErrorStep        string    `json:"error_step,omitempty" bson:"error_step,omitempty"`
	ErrorDescription string    `json:"error_description,omitempty" bson:"error_description,omitempty"`
	TraceID          string    `json:"trace_id,omitempty" bson:"trace_id,omitempty"`
	RecordedAt       time.Time `json:"recorded_at" bson:"recorded_at"`
}

type CustomerOrder struct {
	OrderID              string              `json:"order_id" bson:"_id"`
	OrderNumber          string              `json:"order_number" bson:"order_number"`
	TenantID             string              `json:"tenant_id" bson:"tenant_id"`
	TenantCode           string              `json:"tenant_code" bson:"tenant_code"`
	CompanyName          string              `json:"company_name" bson:"company_name"`
	BranchID             string              `json:"branch_id,omitempty" bson:"branch_id,omitempty"`
	CustomerUserID       string              `json:"customer_user_id" bson:"customer_user_id"`
	CustomerName         string              `json:"customer_name" bson:"customer_name"`
	CustomerPhone        string              `json:"customer_phone" bson:"customer_phone"`
	CustomerEmail        string              `json:"customer_email,omitempty" bson:"customer_email,omitempty"`
	CustomerPostalCode   string              `json:"customer_postal_code,omitempty" bson:"customer_postal_code,omitempty"`
	DeliveryAddress      string              `json:"delivery_address,omitempty" bson:"delivery_address,omitempty"`
	FulfillmentType      string              `json:"fulfillment_type" bson:"fulfillment_type"` // DELIVERY | PICKUP
	PaymentMethod        string              `json:"payment_method" bson:"payment_method"`     // PAY_ONLINE | PAY_ON_DELIVERY
	PaymentStatus        string              `json:"payment_status" bson:"payment_status"`     // PAID_ONLINE | PENDING_ONLINE | PENDING_ON_DELIVERY | COLLECTED | PAYMENT_FAILED
	PaymentProvider      string              `json:"payment_provider,omitempty" bson:"payment_provider,omitempty"`
	GatewayOrderID       string              `json:"gateway_order_id,omitempty" bson:"gateway_order_id,omitempty"`
	OnlinePaymentRef     string              `json:"online_payment_ref,omitempty" bson:"online_payment_ref,omitempty"`
	PaymentFailureCode   string              `json:"payment_failure_code,omitempty" bson:"payment_failure_code,omitempty"`
	PaymentFailureReason string              `json:"payment_failure_reason,omitempty" bson:"payment_failure_reason,omitempty"`
	PaymentFailureSource string              `json:"payment_failure_source,omitempty" bson:"payment_failure_source,omitempty"`
	PaymentFailureStep   string              `json:"payment_failure_step,omitempty" bson:"payment_failure_step,omitempty"`
	PaymentFailedAt      *time.Time          `json:"payment_failed_at,omitempty" bson:"payment_failed_at,omitempty"`
	PaymentAttempts      []PaymentAttempt    `json:"payment_attempts,omitempty" bson:"payment_attempts,omitempty"`
	Lines                []CustomerOrderLine `json:"lines" bson:"lines"`
	ExtraDiscountPaise   int64               `json:"extra_discount_paise,omitempty" bson:"extra_discount_paise,omitempty"`
	DiscountNotes        string              `json:"discount_notes,omitempty" bson:"discount_notes,omitempty"`
	EstimatedTotal       int64               `json:"estimated_total_paise" bson:"estimated_total_paise"`
	FinalTotalPaise      int64               `json:"final_total_paise" bson:"final_total_paise"`
	Status               OrderStatus         `json:"status" bson:"status"`
	InvoiceID            string              `json:"invoice_id,omitempty" bson:"invoice_id,omitempty"`
	InvoiceNumber        string              `json:"invoice_number,omitempty" bson:"invoice_number,omitempty"`
	DeliveryNotes        string              `json:"delivery_notes,omitempty" bson:"delivery_notes,omitempty"`
	CreatedAt            time.Time           `json:"created_at" bson:"created_at"`
	UpdatedAt            time.Time           `json:"updated_at" bson:"updated_at"`
	CompletedAt          *time.Time          `json:"completed_at,omitempty" bson:"completed_at,omitempty"`
}
