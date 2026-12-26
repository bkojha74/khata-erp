package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/sales-service/internal/domain"
)

var (
	ErrOrderNotFound = errors.New("customer order not found")
)

type CustomerOrderRepository interface {
	SaveOrder(ctx context.Context, order domain.CustomerOrder) error
	GetOrder(ctx context.Context, tenantID, orderID string) (domain.CustomerOrder, error)
	ListOrdersByTenant(ctx context.Context, tenantID string) ([]domain.CustomerOrder, error)
	ListOrdersByCustomer(ctx context.Context, customerUserID string) ([]domain.CustomerOrder, error)
}

type CreateOrderInput struct {
	TenantID           string                     `json:"tenant_id"`
	TenantCode         string                     `json:"tenant_code"`
	CompanyName        string                     `json:"company_name"`
	BranchID           string                     `json:"branch_id,omitempty"`
	CustomerUserID     string                     `json:"customer_user_id"`
	CustomerName       string                     `json:"customer_name"`
	CustomerPhone      string                     `json:"customer_phone"`
	CustomerEmail      string                     `json:"customer_email,omitempty"`
	CustomerPostalCode string                     `json:"customer_postal_code,omitempty"`
	DeliveryAddress    string                     `json:"delivery_address,omitempty"`
	FulfillmentType    string                     `json:"fulfillment_type"` // DELIVERY | PICKUP
	PaymentMethod      string                     `json:"payment_method"`   // PAY_ONLINE | PAY_ON_DELIVERY
	OnlinePaymentRef   string                     `json:"online_payment_ref,omitempty"`
	Lines              []domain.CustomerOrderLine `json:"lines"`
}

type UpdateOrderStatusInput struct {
	Status             string `json:"status"`
	ExtraDiscountPaise *int64 `json:"extra_discount_paise,omitempty"`
	DiscountNotes      string `json:"discount_notes,omitempty"`
	PaymentStatus      string `json:"payment_status,omitempty"`
	DeliveryNotes      string `json:"delivery_notes,omitempty"`
}

type InvoiceOrderInput struct {
	ExtraDiscountPaise int64            `json:"extra_discount_paise"`
	LineDiscounts      map[string]int64 `json:"line_discounts,omitempty"`
	DiscountNotes      string           `json:"discount_notes,omitempty"`
	PaymentMode        string           `json:"payment_mode,omitempty"` // DIGITAL | CASH
	MarkDelivered      bool             `json:"mark_delivered,omitempty"`
}

func (s *Service) orderRepo() (CustomerOrderRepository, error) {
	or, ok := s.repo.(CustomerOrderRepository)
	if !ok {
		return nil, errors.New("customer order storage not enabled")
	}
	return or, nil
}

func (s *Service) CreateCustomerOrder(ctx context.Context, in CreateOrderInput) (domain.CustomerOrder, error) {
	or, err := s.orderRepo()
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	sc, scErr := tenant.FromContext(ctx)
	tid := strings.TrimSpace(in.TenantID)
	if tid == "" && scErr == nil {
		tid = sc.TenantID
	}
	if tid == "" {
		return domain.CustomerOrder{}, errors.New("tenant_id is required")
	}
	if len(in.Lines) == 0 {
		return domain.CustomerOrder{}, domain.ErrEmptyLines
	}

	fulfillment := strings.ToUpper(strings.TrimSpace(in.FulfillmentType))
	if fulfillment != "PICKUP" {
		fulfillment = "DELIVERY"
	}
	if fulfillment == "DELIVERY" && strings.TrimSpace(in.DeliveryAddress) == "" {
		return domain.CustomerOrder{}, errors.New("delivery_address is required for doorstep delivery")
	}

	payMethod := strings.ToUpper(strings.TrimSpace(in.PaymentMethod))
	if payMethod != "PAY_ONLINE" {
		payMethod = "PAY_ON_DELIVERY"
	}
	payStatus := "PENDING_ON_DELIVERY"
	if payMethod == "PAY_ONLINE" {
		payStatus = "PAID_ONLINE"
	}

	now := time.Now().UTC()
	ordID := ulid.New()
	ordNo := fmt.Sprintf("ORD-%s", ordID[len(ordID)-6:])
	if s.seq != nil {
		if gen, seqErr := s.seq.NextDocNumber(ctx, tid, "ORD", db.FiscalYearIndia(now)); seqErr == nil && gen != "" {
			ordNo = gen
		}
	}

	var estTotal int64
	lines := make([]domain.CustomerOrderLine, len(in.Lines))
	for i, ln := range in.Lines {
		lines[i] = ln
		estTotal += ln.LineTotalPaise
	}

	branchID := strings.TrimSpace(in.BranchID)
	if branchID == "" {
		branchID = "default"
	}

	ord := domain.CustomerOrder{
		OrderID:            ordID,
		OrderNumber:        ordNo,
		TenantID:           tid,
		TenantCode:         strings.TrimSpace(in.TenantCode),
		CompanyName:        strings.TrimSpace(in.CompanyName),
		BranchID:           branchID,
		CustomerUserID:     strings.TrimSpace(in.CustomerUserID),
		CustomerName:       strings.TrimSpace(in.CustomerName),
		CustomerPhone:      strings.TrimSpace(in.CustomerPhone),
		CustomerEmail:      strings.TrimSpace(in.CustomerEmail),
		CustomerPostalCode: strings.TrimSpace(in.CustomerPostalCode),
		DeliveryAddress:    strings.TrimSpace(in.DeliveryAddress),
		FulfillmentType:    fulfillment,
		PaymentMethod:      payMethod,
		PaymentStatus:      payStatus,
		OnlinePaymentRef:   strings.TrimSpace(in.OnlinePaymentRef),
		Lines:              lines,
		EstimatedTotal:     estTotal,
		FinalTotalPaise:    estTotal,
		Status:             domain.OrderPlaced,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := or.SaveOrder(ctx, ord); err != nil {
		return domain.CustomerOrder{}, err
	}
	s.emitAudit(ctx, "ORDER_PLACED", "customer_order", ord.OrderID, ord.OrderNumber, nil, ord)
	return ord, nil
}

func (s *Service) ListTenantOrders(ctx context.Context) ([]domain.CustomerOrder, error) {
	or, err := s.orderRepo()
	if err != nil {
		return nil, err
	}
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := or.ListOrdersByTenant(ctx, tid)
	if err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list, nil
}

func (s *Service) ListCustomerOrders(ctx context.Context, customerUserID string) ([]domain.CustomerOrder, error) {
	or, err := s.orderRepo()
	if err != nil {
		return nil, err
	}
	list, err := or.ListOrdersByCustomer(ctx, strings.TrimSpace(customerUserID))
	if err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	return list, nil
}

func (s *Service) UpdateCustomerOrderStatus(ctx context.Context, orderID string, in UpdateOrderStatusInput) (domain.CustomerOrder, error) {
	or, err := s.orderRepo()
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	ord, err := or.GetOrder(ctx, tid, orderID)
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	if next := domain.OrderStatus(strings.ToUpper(strings.TrimSpace(in.Status))); next != "" {
		ord.Status = next
		if next == domain.OrderDelivered || next == domain.OrderPickedUp {
			now := time.Now().UTC()
			ord.CompletedAt = &now
			if ord.PaymentStatus == "PENDING_ON_DELIVERY" {
				ord.PaymentStatus = "COLLECTED"
			}
		}
	}
	if in.ExtraDiscountPaise != nil && *in.ExtraDiscountPaise >= 0 {
		ord.ExtraDiscountPaise = *in.ExtraDiscountPaise
		final := ord.EstimatedTotal - ord.ExtraDiscountPaise
		if final < 0 {
			final = 0
		}
		ord.FinalTotalPaise = final
	}
	if strings.TrimSpace(in.DiscountNotes) != "" {
		ord.DiscountNotes = strings.TrimSpace(in.DiscountNotes)
	}
	if ps := strings.ToUpper(strings.TrimSpace(in.PaymentStatus)); ps != "" {
		ord.PaymentStatus = ps
	}
	if strings.TrimSpace(in.DeliveryNotes) != "" {
		ord.DeliveryNotes = strings.TrimSpace(in.DeliveryNotes)
	}
	ord.UpdatedAt = time.Now().UTC()
	if err := or.SaveOrder(ctx, ord); err != nil {
		return domain.CustomerOrder{}, err
	}
	s.emitAudit(ctx, "ORDER_STATUS_UPDATED", "customer_order", ord.OrderID, ord.OrderNumber, nil, ord)
	return ord, nil
}

func (s *Service) InvoiceCustomerOrder(ctx context.Context, orderID string, in InvoiceOrderInput) (domain.CustomerOrder, domain.Invoice, error) {
	or, err := s.orderRepo()
	if err != nil {
		return domain.CustomerOrder{}, domain.Invoice{}, err
	}
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return domain.CustomerOrder{}, domain.Invoice{}, err
	}
	ord, err := or.GetOrder(ctx, tid, orderID)
	if err != nil {
		return domain.CustomerOrder{}, domain.Invoice{}, err
	}
	if ord.Status == domain.OrderCancelled {
		return domain.CustomerOrder{}, domain.Invoice{}, errors.New("cannot invoice a cancelled order")
	}
	if ord.InvoiceID != "" {
		inv, getErr := s.repo.GetInvoice(ctx, tid, ord.InvoiceID)
		if getErr == nil {
			return ord, inv, nil
		}
	}

	extraDisc := in.ExtraDiscountPaise
	if extraDisc < 0 {
		extraDisc = 0
	}
	saleLines := make([]CreateSaleLineInput, 0, len(ord.Lines))
	for i := range ord.Lines {
		ln := &ord.Lines[i]
		lineDisc := ln.OfferDiscountPaise
		if override, ok := in.LineDiscounts[ln.ItemID]; ok && override >= 0 {
			lineDisc = override
			ln.OfferDiscountPaise = override
		}
		saleLines = append(saleLines, CreateSaleLineInput{
			ItemID:         ln.ItemID,
			SKU:            ln.SKU,
			Name:           ln.Name,
			HSNCode:        ln.HSNCode,
			QtyMilli:       ln.QtyMilli,
			UnitPricePaise: ln.UnitPricePaise,
			DiscountPaise:  lineDisc,
			GSTRateBps:     ln.GSTRateBps,
			CessBps:        ln.CessBps,
			TaxInclusive:   ln.TaxInclusive,
		})
	}

	payMode := strings.ToUpper(strings.TrimSpace(in.PaymentMode))
	if payMode == "" {
		if ord.PaymentMethod == "PAY_ONLINE" {
			payMode = "DIGITAL"
		} else {
			payMode = "CASH"
		}
	}

	inv, err := s.CreateSale(ctx, CreateSaleInput{
		OfflineReceiptRef:   ord.OrderNumber,
		IdempotencyKey:      "ord-inv-" + ord.OrderID,
		BillDiscountPaise:   extraDisc,
		AutoFillPaymentMode: payMode,
		Lines:               saleLines,
	})
	if err != nil {
		return domain.CustomerOrder{}, domain.Invoice{}, err
	}

	now := time.Now().UTC()
	ord.ExtraDiscountPaise = extraDisc
	if strings.TrimSpace(in.DiscountNotes) != "" {
		ord.DiscountNotes = strings.TrimSpace(in.DiscountNotes)
	}
	ord.FinalTotalPaise = inv.GrandTotalPaise
	ord.InvoiceID = inv.InvoiceID
	ord.InvoiceNumber = inv.InvoiceNumber
	if in.MarkDelivered {
		if ord.FulfillmentType == "PICKUP" {
			ord.Status = domain.OrderPickedUp
		} else {
			ord.Status = domain.OrderDelivered
		}
		ord.CompletedAt = &now
		if ord.PaymentStatus == "PENDING_ON_DELIVERY" {
			ord.PaymentStatus = "COLLECTED"
		}
	} else {
		ord.Status = domain.OrderInvoiced
	}
	ord.UpdatedAt = now
	if err := or.SaveOrder(ctx, ord); err != nil {
		return domain.CustomerOrder{}, inv, err
	}
	s.emitAudit(ctx, "ORDER_INVOICED", "customer_order", ord.OrderID, inv.TxnID, nil, map[string]any{"order": ord, "invoice_id": inv.InvoiceID})
	return ord, inv, nil
}
