package application

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/auth"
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
	GetOrderByID(ctx context.Context, orderID string) (domain.CustomerOrder, error)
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
	PaymentStatus      string                     `json:"payment_status,omitempty"`
	PaymentProvider    string                     `json:"payment_provider,omitempty"`
	GatewayOrderID     string                     `json:"gateway_order_id,omitempty"`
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
	if scErr == nil {
		if sc.RoleName != "CUSTOMER" && sc.PlatformRole != "SOFTWARE_MANAGER" && sc.TenantID != "" && sc.TenantID != "marketplace" {
			tid = sc.TenantID
		} else if tid == "" {
			tid = sc.TenantID
		}
		if sc.RoleName == "CUSTOMER" && sc.ActorID != "" {
			if custUID := strings.TrimSpace(in.CustomerUserID); custUID != "" && custUID != sc.ActorID {
				return domain.CustomerOrder{}, auth.ErrPermissionDenied
			}
			in.CustomerUserID = sc.ActorID
		}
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
		// Always initialize PAY_ONLINE orders as PENDING_ONLINE; only verified payment callbacks transition to PAID_ONLINE.
		payStatus = "PENDING_ONLINE"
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
		if ln.QtyMilli <= 0 || ln.UnitPricePaise < 0 || ln.OfferDiscountPaise < 0 || ln.LineTotalPaise < 0 {
			return domain.CustomerOrder{}, errors.New("invalid order line quantity or amount")
		}
		computed := (ln.QtyMilli * ln.UnitPricePaise) / 1000
		if ln.LineTotalPaise > 0 && ln.LineTotalPaise != computed {
			// Preserve explicit item offer discount calculation when <= computed gross, otherwise clamp cleanly.
			if ln.LineTotalPaise > computed {
				ln.LineTotalPaise = computed
			}
		} else if ln.LineTotalPaise == 0 {
			ln.LineTotalPaise = computed
		}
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
		PaymentProvider:    strings.ToLower(strings.TrimSpace(in.PaymentProvider)),
		GatewayOrderID:     strings.TrimSpace(in.GatewayOrderID),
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

func authorizeOrderAccess(ctx context.Context, ord domain.CustomerOrder) error {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return auth.ErrPermissionDenied
	}
	if sc.PlatformRole == "SOFTWARE_MANAGER" || sc.RoleName == "SYSTEM_WEBHOOK" || sc.RoleName == "SYSTEM" {
		return nil
	}
	if sc.RoleName == "CUSTOMER" {
		if ord.CustomerUserID != "" && ord.CustomerUserID == sc.ActorID {
			return nil
		}
		return auth.ErrPermissionDenied
	}
	if sc.TenantID != "" && sc.TenantID == ord.TenantID && sc.HasBranchAccess(ord.BranchID) {
		return nil
	}
	return auth.ErrPermissionDenied
}

func (s *Service) GetCustomerOrderByID(ctx context.Context, orderID string) (domain.CustomerOrder, error) {
	or, err := s.orderRepo()
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	ord, err := or.GetOrderByID(ctx, strings.TrimSpace(orderID))
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	if err := authorizeOrderAccess(ctx, ord); err != nil {
		return domain.CustomerOrder{}, err
	}
	return ord, nil
}

type UpdateOrderPaymentInput struct {
	PaymentStatus      string `json:"payment_status"`
	PaymentProvider    string `json:"payment_provider,omitempty"`
	GatewayOrderID     string `json:"gateway_order_id,omitempty"`
	OnlinePaymentRef   string `json:"online_payment_ref,omitempty"`
	WebhookAmountPaise int64  `json:"webhook_amount_paise,omitempty"`
	WebhookCurrency    string `json:"webhook_currency,omitempty"`
	Method             string `json:"method,omitempty"`
	ErrorCode          string `json:"error_code,omitempty"`
	ErrorReason        string `json:"error_reason,omitempty"`
	ErrorSource        string `json:"error_source,omitempty"`
	ErrorStep          string `json:"error_step,omitempty"`
	ErrorDescription   string `json:"error_description,omitempty"`
	TraceID            string `json:"trace_id,omitempty"`
}

func (s *Service) UpdateCustomerOrderPayment(ctx context.Context, orderID string, in UpdateOrderPaymentInput) (domain.CustomerOrder, error) {
	or, err := s.orderRepo()
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	ord, err := or.GetOrderByID(ctx, strings.TrimSpace(orderID))
	if err != nil {
		return domain.CustomerOrder{}, err
	}
	if err := authorizeOrderAccess(ctx, ord); err != nil {
		return domain.CustomerOrder{}, err
	}
	if ord.Status == domain.OrderCancelled {
		return domain.CustomerOrder{}, errors.New("cancelled order cannot accept payment updates")
	}
	if !strings.EqualFold(ord.PaymentMethod, "PAY_ONLINE") {
		return domain.CustomerOrder{}, errors.New("payment updates apply only to PAY_ONLINE orders")
	}
	now := time.Now().UTC()
	ps := strings.ToUpper(strings.TrimSpace(in.PaymentStatus))
	switch ps {
	case "", "PENDING_ONLINE", "PAID_ONLINE", "PAYMENT_FAILED":
	default:
		return domain.CustomerOrder{}, errors.New("invalid payment_status")
	}
	// Do not modify or append failed attempts once the order is already PAID_ONLINE.
	if ord.PaymentStatus == "PAID_ONLINE" {
		return ord, nil
	}
	if ps == "PAID_ONLINE" {
		if in.WebhookAmountPaise > 0 && ord.EstimatedTotal > 0 && in.WebhookAmountPaise != ord.EstimatedTotal {
			return domain.CustomerOrder{}, fmt.Errorf("payment amount mismatch: got %d, expected %d", in.WebhookAmountPaise, ord.EstimatedTotal)
		}
		if ord.PaymentStatus == "PENDING_ONLINE" && ord.GatewayOrderID != "" && strings.TrimSpace(in.GatewayOrderID) != "" && ord.GatewayOrderID != strings.TrimSpace(in.GatewayOrderID) {
			return domain.CustomerOrder{}, errors.New("gateway_order_id mismatch")
		}
	}
	if ps != "" {
		ord.PaymentStatus = ps
	}
	if p := strings.ToLower(strings.TrimSpace(in.PaymentProvider)); p != "" {
		ord.PaymentProvider = p
	}
	if gid := strings.TrimSpace(in.GatewayOrderID); gid != "" {
		ord.GatewayOrderID = gid
	}
	if ref := strings.TrimSpace(in.OnlinePaymentRef); ref != "" {
		ord.OnlinePaymentRef = ref
	}

	errDesc := strings.TrimSpace(in.ErrorDescription)
	if errDesc == "" {
		errDesc = strings.TrimSpace(in.ErrorReason)
	}
	if ps == "PAYMENT_FAILED" && ord.PaymentStatus != "PAID_ONLINE" {
		ord.PaymentFailureCode = strings.TrimSpace(in.ErrorCode)
		ord.PaymentFailureReason = errDesc
		ord.PaymentFailureSource = strings.TrimSpace(in.ErrorSource)
		ord.PaymentFailureStep = strings.TrimSpace(in.ErrorStep)
		failedAt := now
		ord.PaymentFailedAt = &failedAt
	} else if ps == "PAID_ONLINE" {
		ord.PaymentFailureCode = ""
		ord.PaymentFailureReason = ""
		ord.PaymentFailureSource = ""
		ord.PaymentFailureStep = ""
		ord.PaymentFailedAt = nil
	}

	if ps == "PAYMENT_FAILED" || ps == "PAID_ONLINE" || errDesc != "" || strings.TrimSpace(in.OnlinePaymentRef) != "" {
		attemptStatus := ps
		if attemptStatus == "" {
			attemptStatus = ord.PaymentStatus
		}
		attempt := domain.PaymentAttempt{
			AttemptID:        ulid.New(),
			Provider:         firstNonEmpty(strings.ToLower(strings.TrimSpace(in.PaymentProvider)), ord.PaymentProvider),
			GatewayOrderID:   firstNonEmpty(strings.TrimSpace(in.GatewayOrderID), ord.GatewayOrderID),
			PaymentID:        strings.TrimSpace(in.OnlinePaymentRef),
			Method:           strings.TrimSpace(in.Method),
			Status:           attemptStatus,
			ErrorCode:        strings.TrimSpace(in.ErrorCode),
			ErrorReason:      strings.TrimSpace(in.ErrorReason),
			ErrorSource:      strings.TrimSpace(in.ErrorSource),
			ErrorStep:        strings.TrimSpace(in.ErrorStep),
			ErrorDescription: errDesc,
			TraceID:          strings.TrimSpace(in.TraceID),
			RecordedAt:       now,
		}
		dupIdx := -1
		if attempt.PaymentID != "" {
			for i := len(ord.PaymentAttempts) - 1; i >= 0; i-- {
				if ord.PaymentAttempts[i].PaymentID == attempt.PaymentID && ord.PaymentAttempts[i].Status == attempt.Status {
					dupIdx = i
					break
				}
			}
		}
		if dupIdx >= 0 {
			if attempt.ErrorCode != "" {
				ord.PaymentAttempts[dupIdx].ErrorCode = attempt.ErrorCode
			}
			if attempt.ErrorReason != "" {
				ord.PaymentAttempts[dupIdx].ErrorReason = attempt.ErrorReason
			}
			if attempt.ErrorSource != "" {
				ord.PaymentAttempts[dupIdx].ErrorSource = attempt.ErrorSource
			}
			if attempt.ErrorStep != "" {
				ord.PaymentAttempts[dupIdx].ErrorStep = attempt.ErrorStep
			}
			if attempt.ErrorDescription != "" {
				ord.PaymentAttempts[dupIdx].ErrorDescription = attempt.ErrorDescription
			}
			if attempt.Method != "" {
				ord.PaymentAttempts[dupIdx].Method = attempt.Method
			}
			if attempt.TraceID != "" {
				ord.PaymentAttempts[dupIdx].TraceID = attempt.TraceID
			}
			ord.PaymentAttempts[dupIdx].RecordedAt = now
		} else {
			ord.PaymentAttempts = append(ord.PaymentAttempts, attempt)
			if len(ord.PaymentAttempts) > 25 {
				ord.PaymentAttempts = ord.PaymentAttempts[len(ord.PaymentAttempts)-25:]
			}
		}
	}

	ord.UpdatedAt = now
	if err := or.SaveOrder(ctx, ord); err != nil {
		return domain.CustomerOrder{}, err
	}

	auditCtx := ctx
	if ord.TenantID != "" {
		sc, sErr := tenant.FromContext(ctx)
		if sErr != nil {
			sc = tenant.SecurityContext{
				TenantID: ord.TenantID,
				BranchID: ord.BranchID,
				ActorID:  "payment_gateway",
				RoleName: "SYSTEM",
				TraceID:  strings.TrimSpace(in.TraceID),
			}
		} else {
			if sc.TenantID == "" || sc.TenantID == "marketplace" {
				sc.TenantID = ord.TenantID
				if sc.BranchID == "" {
					sc.BranchID = ord.BranchID
				}
			}
			if sc.TraceID == "" && strings.TrimSpace(in.TraceID) != "" {
				sc.TraceID = strings.TrimSpace(in.TraceID)
			}
		}
		auditCtx = tenant.WithContext(ctx, sc)
	}
	auditAction := "ORDER_PAYMENT_UPDATED"
	if ps == "PAYMENT_FAILED" {
		auditAction = "ORDER_PAYMENT_FAILED"
	}
	s.emitAudit(auditCtx, auditAction, "customer_order", ord.OrderID, ord.OrderNumber, nil, map[string]any{
		"payment_status":    ord.PaymentStatus,
		"payment_provider":  ord.PaymentProvider,
		"gateway_order_id":  ord.GatewayOrderID,
		"payment_id":        strings.TrimSpace(in.OnlinePaymentRef),
		"method":            strings.TrimSpace(in.Method),
		"error_code":        strings.TrimSpace(in.ErrorCode),
		"error_reason":      strings.TrimSpace(in.ErrorReason),
		"error_source":      strings.TrimSpace(in.ErrorSource),
		"error_step":        strings.TrimSpace(in.ErrorStep),
		"error_description": errDesc,
		"trace_id":          strings.TrimSpace(in.TraceID),
	})
	return ord, nil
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
	if sc, scErr := tenant.FromContext(ctx); scErr == nil && sc.BranchID != "" && ord.BranchID != "" && ord.BranchID != "default" && !sc.HasBranchAccess(ord.BranchID) {
		return domain.CustomerOrder{}, tenant.ErrCrossBranchAccess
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
	if sc, scErr := tenant.FromContext(ctx); scErr == nil && sc.BranchID != "" && ord.BranchID != "" && ord.BranchID != "default" && !sc.HasBranchAccess(ord.BranchID) {
		return domain.CustomerOrder{}, domain.Invoice{}, tenant.ErrCrossBranchAccess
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
