package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/gst"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/sales-service/internal/domain"
)

var (
	ErrInvoiceNotFound  = errors.New("sales invoice not found")
	ErrShiftNotFound    = errors.New("cash shift not found")
	ErrConflictNotFound = errors.New("offline conflict not found")
)

type ReservedLine struct {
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

type InventoryClient interface {
	ReserveStock(ctx context.Context, txnID, policy string, lines []ReserveLineReq) ([]ReservedLine, error)
	ConfirmReservation(ctx context.Context, txnID string) error
	ReleaseReservation(ctx context.Context, txnID string) error
	RestoreReturnStock(ctx context.Context, txnID string, lines []ReturnStockReq) error
}

type KhatabookClient interface {
	PostSaleCredit(ctx context.Context, customerID, txnID, invoiceID string, amountPaise int64, enforceLimit bool) error
	ReverseByTxn(ctx context.Context, origTxnID, reversalTxnID, reason string) error
	PostReturnCredit(ctx context.Context, customerID, txnID, invoiceID string, amountPaise int64, reason string) error
}

type TenantConfig struct {
	GSTRegime           string
	StateCode           string
	NegativeStockPolicy string
	EnableRoundOff      bool
}

type TenantConfigClient interface {
	GetTenantConfig(ctx context.Context) (TenantConfig, error)
}

type ReserveLineReq struct {
	ItemID   string `json:"item_id"`
	QtyMilli int64  `json:"qty_milli"`
}

type ReturnStockReq struct {
	ItemID       string `json:"item_id"`
	QtyMilli     int64  `json:"qty_milli"`
	UnitWACPaise int64  `json:"unit_wac_paise"`
}

type Repository interface {
	SaveInvoice(ctx context.Context, inv domain.Invoice) error
	GetInvoice(ctx context.Context, tenantID, invoiceID string) (domain.Invoice, error)
	GetInvoiceByTxn(ctx context.Context, tenantID, txnID string) (domain.Invoice, error)
	ListInvoices(ctx context.Context, tenantID, businessDate string) ([]domain.Invoice, error)

	SaveSaga(ctx context.Context, saga domain.SaleSaga) error
	ListStuckSagas(ctx context.Context, olderThan time.Time) ([]domain.SaleSaga, error)

	SaveReturn(ctx context.Context, ret domain.SalesReturn) error

	SaveShift(ctx context.Context, shift domain.CashShift) error
	GetShift(ctx context.Context, tenantID, shiftID string) (domain.CashShift, error)
	GetOpenShift(ctx context.Context, tenantID, branchID, cashierID string) (domain.CashShift, error)
	ListShifts(ctx context.Context, tenantID, branchID, cashierID, status string) ([]domain.CashShift, error)

	SaveConflict(ctx context.Context, c domain.OfflineConflict) error
	GetConflict(ctx context.Context, tenantID, conflictID string) (domain.OfflineConflict, error)
	ListConflicts(ctx context.Context, tenantID string) ([]domain.OfflineConflict, error)
}

type CreateSaleLineInput struct {
	ItemID         string `json:"item_id"`
	SKU            string `json:"sku"`
	Name           string `json:"name"`
	HSNCode        string `json:"hsn_code"`
	QtyMilli       int64  `json:"qty_milli"`
	UnitPricePaise int64  `json:"unit_price_paise"`
	DiscountPaise  int64  `json:"discount_paise"`
	GSTRateBps     int64  `json:"gst_rate_bps"`
	CessBps        int64  `json:"cess_bps,omitempty"`
	TaxInclusive   bool   `json:"tax_inclusive"`
}

type CreateSaleInput struct {
	TxnID               string                  `json:"txn_id,omitempty"`
	OfflineReceiptRef   string                  `json:"offline_receipt_ref,omitempty"`
	OfflineOrigin       bool                    `json:"offline_origin,omitempty"`
	IdempotencyKey      string                  `json:"idempotency_key,omitempty"`
	DeviceID            string                  `json:"device_id,omitempty"`
	BusinessDate        string                  `json:"business_date,omitempty"`
	CustomerID          string                  `json:"customer_id,omitempty"`
	CustomerGSTIN       string                  `json:"customer_gstin,omitempty"`
	SellerStateCode     string                  `json:"seller_state_code"`
	PlaceOfSupplyState  string                  `json:"place_of_supply_state,omitempty"`
	GSTRegime           gst.Regime              `json:"gst_regime,omitempty"`
	NegativeStockPolicy string                  `json:"negative_stock_policy,omitempty"`
	BillDiscountPaise   int64                   `json:"bill_discount_paise,omitempty"`
	EnableRoundOff      bool                    `json:"enable_round_off,omitempty"`
	EnforceCreditLimit  bool                    `json:"enforce_credit_limit,omitempty"`
	AutoFillPaymentMode string                  `json:"auto_fill_payment_mode,omitempty"`
	Lines               []CreateSaleLineInput   `json:"lines"`
	Payments            domain.PaymentBreakdown `json:"payments"`
}

type ReturnLineInput struct {
	ItemID   string `json:"item_id"`
	QtyMilli int64  `json:"qty_milli"`
}

type ReturnSaleInput struct {
	OriginalInvoiceID string            `json:"original_invoice_id"`
	ReturnType        string            `json:"return_type"` // VOID | PARTIAL_RETURN | FULL_RETURN
	ReasonCode        string            `json:"reason_code"`
	RefundMode        string            `json:"refund_mode"` // CASH | DIGITAL | STORE_CREDIT
	SplitPrecedence   string            `json:"split_precedence,omitempty"`
	ApprovedBy        string            `json:"approved_by,omitempty"`
	Lines             []ReturnLineInput `json:"lines,omitempty"`
}

type Service struct {
	repo      Repository
	inv       InventoryClient
	kha       KhatabookClient
	seq       db.SequenceGenerator
	audit     audit.Publisher
	outbox    outbox.Store
	tx        db.TxRunner
	tenantCfg TenantConfigClient
}

func NewService(repo Repository, inv InventoryClient, kha KhatabookClient, seq db.SequenceGenerator, aud audit.Publisher, ob outbox.Store) *Service {
	return &Service{repo: repo, inv: inv, kha: kha, seq: seq, audit: aud, outbox: ob, tx: db.NoopTxRunner{}}
}

func (s *Service) WithTxRunner(tx db.TxRunner) *Service {
	if tx != nil {
		s.tx = tx
	}
	return s
}

func (s *Service) WithTenantConfigClient(tc TenantConfigClient) *Service {
	s.tenantCfg = tc
	return s
}

func (s *Service) txRunner() db.TxRunner {
	if s.tx == nil {
		return db.NoopTxRunner{}
	}
	return s.tx
}

// CreateSale orchestrates the durable cross-service Sale Saga (INV reserve -> KHA debit -> Invoice + Outbox commit).
func (s *Service) CreateSale(ctx context.Context, in CreateSaleInput) (domain.Invoice, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Invoice{}, err
	}
	if in.TxnID == "" {
		in.TxnID = ulid.New()
	}
	if existing, err := s.repo.GetInvoiceByTxn(ctx, sc.TenantID, in.TxnID); err == nil {
		return existing, nil
	}
	if in.BusinessDate == "" {
		in.BusinessDate = time.Now().UTC().Format("2006-01-02")
	}
	branchID := sc.BranchID
	if branchID == "" {
		branchID = "default"
	}
	if s.tenantCfg != nil {
		if cfg, cErr := s.tenantCfg.GetTenantConfig(ctx); cErr == nil {
			if in.GSTRegime == "" && cfg.GSTRegime != "" {
				in.GSTRegime = gst.Regime(cfg.GSTRegime)
			}
			if in.SellerStateCode == "" && cfg.StateCode != "" {
				in.SellerStateCode = cfg.StateCode
			}
			if in.NegativeStockPolicy == "" && cfg.NegativeStockPolicy != "" {
				in.NegativeStockPolicy = cfg.NegativeStockPolicy
			}
			if !in.EnableRoundOff {
				in.EnableRoundOff = cfg.EnableRoundOff
			}
		}
	}

	now := time.Now().UTC()
	saga := domain.SaleSaga{
		SagaID:    ulid.New(),
		TenantID:  sc.TenantID,
		TxnID:     in.TxnID,
		State:     domain.SagaInitiated,
		CreatedAt: now,
		UpdatedAt: now,
	}
	_ = s.repo.SaveSaga(ctx, saga)

	policy := in.NegativeStockPolicy
	if policy == "" {
		policy = "WARN"
	}
	if in.OfflineOrigin {
		// Offline sales never fail head-of-line on stock; if stock would go negative under BLOCK we quarantine
		policy = "ALLOW_AND_FLAG_RECONCILIATION"
	}

	resReqs := make([]ReserveLineReq, 0, len(in.Lines))
	for _, l := range in.Lines {
		resReqs = append(resReqs, ReserveLineReq{ItemID: l.ItemID, QtyMilli: l.QtyMilli})
	}
	reserved, err := s.inv.ReserveStock(ctx, in.TxnID, policy, resReqs)
	if err != nil {
		saga.State = domain.SagaFailed
		saga.LastError = err.Error()
		saga.UpdatedAt = time.Now().UTC()
		_ = s.repo.SaveSaga(ctx, saga)
		return domain.Invoice{}, err
	}
	saga.State = domain.SagaStockReserved
	saga.UpdatedAt = time.Now().UTC()
	_ = s.repo.SaveSaga(ctx, saga)

	// Map WAC snapshots back onto sale line requests
	wacByItem := make(map[string]ReservedLine, len(reserved))
	for _, rl := range reserved {
		wacByItem[rl.ItemID] = rl
	}
	saleReqs := make([]domain.SaleLineRequest, 0, len(in.Lines))
	for _, l := range in.Lines {
		snap := wacByItem[l.ItemID]
		cat := gst.TaxCategory(snap.TaxCategory)
		if cat == "" {
			cat = gst.CatTaxable
		}
		saleReqs = append(saleReqs, domain.SaleLineRequest{
			ItemID:         l.ItemID,
			SKU:            firstNonEmpty(l.SKU, snap.SKU),
			Name:           firstNonEmpty(l.Name, snap.Name),
			HSNCode:        firstNonEmpty(l.HSNCode, snap.HSNCode),
			TaxCategory:    cat,
			QtyMilli:       l.QtyMilli,
			UnitPricePaise: l.UnitPricePaise,
			DiscountPaise:  l.DiscountPaise,
			GSTRateBps:     l.GSTRateBps,
			CessBps:        l.CessBps,
			TaxInclusive:   l.TaxInclusive,
			UnitWACPaise:   snap.UnitWACPaise,
		})
	}

	invNo := in.TxnID
	if s.seq != nil {
		invNo, _ = s.seq.NextDocNumber(ctx, sc.TenantID, "INV", db.FiscalYearIndia(now))
	}

	var activeShiftID string
	if sh, err := s.repo.GetOpenShift(ctx, sc.TenantID, branchID, sc.ActorID); err == nil {
		activeShiftID = sh.ShiftID
	}

	inv, err := domain.BuildFinalizedInvoiceWithOptions(
		sc.TenantID, branchID, invNo, in.BusinessDate, in.CustomerID, in.SellerStateCode, in.PlaceOfSupplyState, sc.ActorID,
		saleReqs, in.Payments, domain.InvoiceOptions{
			TxnID:               in.TxnID,
			OfflineReceiptRef:   in.OfflineReceiptRef,
			CustomerGSTIN:       in.CustomerGSTIN,
			GSTRegime:           in.GSTRegime,
			BillDiscountPaise:   in.BillDiscountPaise,
			EnableRoundOff:      in.EnableRoundOff,
			OfflineOrigin:       in.OfflineOrigin,
			ShiftID:             activeShiftID,
			AutoFillPaymentMode: in.AutoFillPaymentMode,
		},
	)
	if err != nil {
		_ = s.inv.ReleaseReservation(ctx, in.TxnID)
		saga.State = domain.SagaRolledBack
		saga.LastError = err.Error()
		saga.UpdatedAt = time.Now().UTC()
		_ = s.repo.SaveSaga(ctx, saga)
		return domain.Invoice{}, err
	}

	var conflictReason string
	if in.Payments.CreditToKhataPaise > 0 {
		enforce := in.EnforceCreditLimit && !in.OfflineOrigin
		if err := s.kha.PostSaleCredit(ctx, in.CustomerID, in.TxnID, inv.InvoiceID, in.Payments.CreditToKhataPaise, enforce); err != nil {
			saga.State = domain.SagaCompensating
			saga.LastError = err.Error()
			_ = s.repo.SaveSaga(ctx, saga)
			_ = s.inv.ReleaseReservation(ctx, in.TxnID)
			saga.State = domain.SagaRolledBack
			saga.UpdatedAt = time.Now().UTC()
			_ = s.repo.SaveSaga(ctx, saga)
			return domain.Invoice{}, err
		}
		saga.State = domain.SagaKhataPosted
		_ = s.repo.SaveSaga(ctx, saga)
	}

	if in.OfflineOrigin && in.NegativeStockPolicy == "BLOCK" {
		conflictReason = "OFFLINE_REPLAY_REQUIRES_STOCK_CHECK"
		inv.Status = domain.InvoiceNeedsReconciliation
	}

	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.SaveInvoice(txCtx, inv); err != nil {
			return err
		}
		if conflictReason != "" {
			if err := s.repo.SaveConflict(txCtx, domain.OfflineConflict{
				ConflictID:     ulid.New(),
				TenantID:       sc.TenantID,
				BranchID:       branchID,
				TxnID:          in.TxnID,
				IdempotencyKey: in.IdempotencyKey,
				DeviceID:       in.DeviceID,
				ConflictReason: conflictReason,
				InvoiceID:      inv.InvoiceID,
				Status:         "OPEN",
				CreatedAt:      time.Now().UTC(),
			}); err != nil {
				return err
			}
		}
		if activeShiftID != "" && in.Payments.CashPaise > 0 {
			if sh, err := s.repo.GetShift(txCtx, sc.TenantID, activeShiftID); err == nil {
				sh.CashSalesPaise += in.Payments.CashPaise
				sh.ExpectedCashPaise = sh.OpeningFloatPaise + sh.CashSalesPaise + sh.CashKhataCollectedPaise - sh.CashRefundsPaise - sh.CashDrawerExpensesPaise
				_ = s.repo.SaveShift(txCtx, sh)
			}
		}
		saga.State = domain.SagaCommitted
		saga.UpdatedAt = time.Now().UTC()
		_ = s.repo.SaveSaga(txCtx, saga)
		if s.outbox != nil {
			if obEvt, err := outbox.NewEvent(txCtx, "sales.invoice.finalized", "SaleCompleted", inv.InvoiceID, inv.TxnID, inv); err == nil {
				if err := s.outbox.Append(txCtx, obEvt); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return domain.Invoice{}, err
	}
	if err := s.inv.ConfirmReservation(ctx, in.TxnID); err != nil {
		_ = s.inv.ConfirmReservation(ctx, in.TxnID)
	}

	if s.audit != nil {
		if evt, err := audit.BuildEvent(ctx, "SALE_FINALIZED", "sales_invoice", inv.InvoiceID, inv.TxnID, nil, inv); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
	}
	return inv, nil
}

// RecoverStuckSagas cleans up incomplete Sagas after crashes/timeouts idempotently.
func (s *Service) RecoverStuckSagas(ctx context.Context, maxAge time.Duration) (int, error) {
	cutoff := time.Now().UTC().Add(-maxAge)
	stuck, err := s.repo.ListStuckSagas(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	recovered := 0
	for _, sg := range stuck {
		sCtx := tenant.WithContext(ctx, tenant.SecurityContext{TenantID: sg.TenantID, ActorID: "saga-reconciler"})
		if sg.State == domain.SagaStockReserved || sg.State == domain.SagaCompensating {
			_ = s.inv.ReleaseReservation(sCtx, sg.TxnID)
		}
		if sg.State == domain.SagaKhataPosted {
			_ = s.kha.ReverseByTxn(sCtx, sg.TxnID, ulid.New(), "SAGA_CRASH_RECOVERY")
			_ = s.inv.ReleaseReservation(sCtx, sg.TxnID)
		}
		sg.State = domain.SagaRolledBack
		sg.RetryCount++
		sg.UpdatedAt = time.Now().UTC()
		_ = s.repo.SaveSaga(sCtx, sg)
		recovered++
	}
	return recovered, nil
}

// ReturnOrVoidSale creates a Credit Note / Void, restores stock at original WAC, and applies split-payment refund rules.
func (s *Service) ReturnOrVoidSale(ctx context.Context, in ReturnSaleInput) (domain.SalesReturn, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.SalesReturn{}, err
	}
	inv, err := s.repo.GetInvoice(ctx, sc.TenantID, in.OriginalInvoiceID)
	if err != nil {
		return domain.SalesReturn{}, err
	}
	if inv.BranchID != "" && !sc.HasBranchAccess(inv.BranchID) {
		return domain.SalesReturn{}, auth.ErrPermissionDenied
	}
	if inv.Status == domain.InvoiceVoided || inv.Status == domain.InvoiceFullReturn {
		return domain.SalesReturn{}, domain.ErrInvalidReturn
	}
	in.ReturnType = strings.ToUpper(strings.TrimSpace(in.ReturnType))
	switch in.ReturnType {
	case "VOID", "PARTIAL_RETURN", "FULL_RETURN":
	default:
		return domain.SalesReturn{}, domain.ErrInvalidReturn
	}
	if in.ReturnType == "VOID" {
		if !sc.HasPermission("sales:invoice:void") && sc.PlatformRole != "SOFTWARE_MANAGER" {
			return domain.SalesReturn{}, auth.ErrPermissionDenied
		}
		if strings.TrimSpace(in.ApprovedBy) == "" {
			in.ApprovedBy = sc.ActorID
		}
	}

	retLinesReq := in.Lines
	if in.ReturnType == "VOID" || in.ReturnType == "FULL_RETURN" || len(retLinesReq) == 0 {
		retLinesReq = make([]ReturnLineInput, 0, len(inv.Lines))
		for _, l := range inv.Lines {
			rem := l.QtyMilli - l.ReturnedQtyMilli
			if rem > 0 {
				retLinesReq = append(retLinesReq, ReturnLineInput{ItemID: l.ItemID, QtyMilli: rem})
			}
		}
	}
	if len(retLinesReq) == 0 {
		return domain.SalesReturn{}, domain.ErrInvalidReturn
	}

	idxByItem := make(map[string]int, len(inv.Lines))
	for i, l := range inv.Lines {
		idxByItem[l.ItemID] = i
	}

	var retLines []domain.ReturnLine
	var restoreReqs []ReturnStockReq
	var totalRefund int64

	for _, req := range retLinesReq {
		idx, ok := idxByItem[req.ItemID]
		if !ok {
			return domain.SalesReturn{}, domain.ErrInvalidReturn
		}
		orig := inv.Lines[idx]
		remQty := orig.QtyMilli - orig.ReturnedQtyMilli
		if req.QtyMilli <= 0 || req.QtyMilli > remQty {
			return domain.SalesReturn{}, domain.ErrInvalidReturn
		}
		taxableRev := (orig.TaxablePaise * req.QtyMilli) / orig.QtyMilli
		cgstRev := (orig.CGSTPaise * req.QtyMilli) / orig.QtyMilli
		sgstRev := (orig.SGSTPaise * req.QtyMilli) / orig.QtyMilli
		igstRev := (orig.IGSTPaise * req.QtyMilli) / orig.QtyMilli
		cessRev := (orig.CessPaise * req.QtyMilli) / orig.QtyMilli
		cogsRev := (req.QtyMilli * orig.UnitWACCostPaise) / 1000
		profitRev := taxableRev - cogsRev
		lineRefund := taxableRev + cgstRev + sgstRev + igstRev + cessRev

		retLines = append(retLines, domain.ReturnLine{
			ItemID:              orig.ItemID,
			QtyMilli:            req.QtyMilli,
			UnitWACCostPaise:    orig.UnitWACCostPaise,
			TaxableReversed:     taxableRev,
			CGSTReversed:        cgstRev,
			SGSTReversed:        sgstRev,
			IGSTReversed:        igstRev,
			CessReversed:        cessRev,
			COGSReversedPaise:   cogsRev,
			ProfitReversedPaise: profitRev,
		})
		restoreReqs = append(restoreReqs, ReturnStockReq{
			ItemID:       orig.ItemID,
			QtyMilli:     req.QtyMilli,
			UnitWACPaise: orig.UnitWACCostPaise,
		})
		inv.Lines[idx].ReturnedQtyMilli += req.QtyMilli
		totalRefund += lineRefund
	}

	allReturned := true
	for _, l := range inv.Lines {
		if l.ReturnedQtyMilli < l.QtyMilli {
			allReturned = false
			break
		}
	}
	if allReturned {
		totalRefund += inv.RoundOffPaise
		if totalRefund < 0 {
			totalRefund = 0
		}
	}

	retTxn := ulid.New()
	if err := s.inv.RestoreReturnStock(ctx, retTxn, restoreReqs); err != nil {
		return domain.SalesReturn{}, err
	}

	remainingKhata := inv.Payments.CreditToKhataPaise - inv.ReturnedKhataCreditPaise
	if remainingKhata < 0 {
		remainingKhata = 0
	}
	refund := domain.ComputeSplitRefund(totalRefund, remainingKhata, in.SplitPrecedence, in.RefundMode)
	if refund.KhataCreditReducedPaise > 0 && inv.CustomerID != "" {
		if err := s.kha.PostReturnCredit(ctx, inv.CustomerID, retTxn, inv.InvoiceID, refund.KhataCreditReducedPaise, in.ReasonCode); err != nil {
			return domain.SalesReturn{}, err
		}
		inv.ReturnedKhataCreditPaise += refund.KhataCreditReducedPaise
	}

	cnNo := retTxn
	if s.seq != nil {
		cnNo, _ = s.seq.NextDocNumber(ctx, sc.TenantID, "CN", db.FiscalYearIndia(time.Now().UTC()))
	}

	ret := domain.SalesReturn{
		ReturnID:          ulid.New(),
		TenantID:          sc.TenantID,
		BranchID:          inv.BranchID,
		ShiftID:           inv.ShiftID,
		TxnID:             retTxn,
		CreditNoteNumber:  cnNo,
		OriginalInvoiceID: inv.InvoiceID,
		ReturnType:        in.ReturnType,
		BusinessDate:      time.Now().UTC().Format("2006-01-02"),
		Lines:             retLines,
		TotalRefundPaise:  totalRefund,
		RefundBreakdown:   refund,
		ReasonCode:        in.ReasonCode,
		ApprovedBy:        in.ApprovedBy,
		ActorID:           sc.ActorID,
		CreatedAt:         time.Now().UTC(),
	}
	if in.ReturnType == "VOID" {
		inv.Status = domain.InvoiceVoided
	} else if allReturned || totalRefund >= inv.GrandTotalPaise {
		inv.Status = domain.InvoiceFullReturn
	} else {
		inv.Status = domain.InvoicePartialReturn
	}
	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		if err := s.repo.SaveReturn(txCtx, ret); err != nil {
			return err
		}
		if err := s.repo.SaveInvoice(txCtx, inv); err != nil {
			return err
		}
		if inv.ShiftID != "" && refund.CashRefundPaise > 0 {
			if sh, err := s.repo.GetShift(txCtx, sc.TenantID, inv.ShiftID); err == nil {
				sh.CashRefundsPaise += refund.CashRefundPaise
				sh.ExpectedCashPaise = sh.OpeningFloatPaise + sh.CashSalesPaise + sh.CashKhataCollectedPaise - sh.CashRefundsPaise - sh.CashDrawerExpensesPaise
				_ = s.repo.SaveShift(txCtx, sh)
			}
		}
		if s.outbox != nil {
			if obEvt, err := outbox.NewEvent(txCtx, "sales.invoice.finalized", "SaleReturned", ret.ReturnID, ret.TxnID, ret); err == nil {
				return s.outbox.Append(txCtx, obEvt)
			}
		}
		return nil
	}); err != nil {
		return domain.SalesReturn{}, err
	}
	audAction := "SALE_RETURNED"
	if in.ReturnType == "VOID" {
		audAction = "SALE_VOIDED"
	}
	s.emitAudit(ctx, audAction, "sales_return", ret.ReturnID, ret.TxnID, nil, ret)
	return ret, nil
}

func (s *Service) OpenShift(ctx context.Context, openingFloatPaise int64) (domain.CashShift, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.CashShift{}, err
	}
	branchID := firstNonEmpty(sc.BranchID, "default")
	if existing, err := s.repo.GetOpenShift(ctx, sc.TenantID, branchID, sc.ActorID); err == nil {
		return existing, nil
	}
	sh := domain.CashShift{
		ShiftID:           ulid.New(),
		TenantID:          sc.TenantID,
		BranchID:          branchID,
		CashierID:         sc.ActorID,
		Status:            "OPEN",
		OpeningFloatPaise: openingFloatPaise,
		ExpectedCashPaise: openingFloatPaise,
		OpenedAt:          time.Now().UTC(),
	}
	if err := s.repo.SaveShift(ctx, sh); err != nil {
		return domain.CashShift{}, err
	}
	s.emitAudit(ctx, "SHIFT_OPENED", "cash_shift", sh.ShiftID, sh.ShiftID, nil, sh)
	return sh, nil
}

func (s *Service) ListShifts(ctx context.Context, status string, allScope bool) ([]domain.CashShift, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	branchID := firstNonEmpty(sc.BranchID, "default")
	cashierID := sc.ActorID
	if allScope && (sc.HasPermission("*") || sc.HasPermission("tenant:admin:manage") || sc.HasPermission("reports:profit:read") || sc.HasPermission("sales:invoice:void")) {
		branchID = ""
		cashierID = ""
	}
	return s.repo.ListShifts(ctx, sc.TenantID, branchID, cashierID, status)
}

func (s *Service) CloseShift(ctx context.Context, shiftID string, countedCashPaise int64) (domain.CashShift, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.CashShift{}, err
	}
	sh, err := s.repo.GetShift(ctx, sc.TenantID, shiftID)
	if err != nil {
		return domain.CashShift{}, err
	}
	if sh.CashierID != "" && sh.CashierID != sc.ActorID && !sc.HasPermission("*") && !sc.HasPermission("tenant:admin:manage") {
		return domain.CashShift{}, tenant.ErrCrossBranchAccess
	}
	if sc.BranchID != "" && sh.BranchID != "" && sh.BranchID != "default" && !sc.HasBranchAccess(sh.BranchID) {
		return domain.CashShift{}, tenant.ErrCrossBranchAccess
	}
	before := sh
	now := time.Now().UTC()
	sh.Status = "CLOSED"
	sh.CountedCashPaise = countedCashPaise
	sh.VariancePaise = countedCashPaise - sh.ExpectedCashPaise
	sh.ClosedAt = &now
	if err := s.repo.SaveShift(ctx, sh); err != nil {
		return domain.CashShift{}, err
	}
	s.emitAudit(ctx, "SHIFT_CLOSED", "cash_shift", sh.ShiftID, sh.ShiftID, before, sh)
	return sh, nil
}

type ShiftCashAdjustmentInput struct {
	ShiftID                 string `json:"shift_id,omitempty"`
	CashKhataCollectedPaise int64  `json:"cash_khata_collected_paise,omitempty"`
	CashDrawerExpensesPaise int64  `json:"cash_drawer_expenses_paise,omitempty"`
}

// ApplyShiftCashAdjustment updates the active cashier shift drawer expectations when cash Khata recoveries
// or cash-drawer operating expenses are recorded. Returns updated=false if no open shift is present.
func (s *Service) ApplyShiftCashAdjustment(ctx context.Context, in ShiftCashAdjustmentInput) (domain.CashShift, bool, error) {
	if in.CashKhataCollectedPaise <= 0 && in.CashDrawerExpensesPaise <= 0 {
		return domain.CashShift{}, false, nil
	}
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.CashShift{}, false, err
	}
	branchID := firstNonEmpty(sc.BranchID, "default")
	var sh domain.CashShift
	if strings.TrimSpace(in.ShiftID) != "" {
		found, getErr := s.repo.GetShift(ctx, sc.TenantID, strings.TrimSpace(in.ShiftID))
		if getErr != nil {
			return domain.CashShift{}, false, getErr
		}
		sh = found
	} else if open, openErr := s.repo.GetOpenShift(ctx, sc.TenantID, branchID, sc.ActorID); openErr == nil {
		sh = open
	} else {
		allOpen, listErr := s.repo.ListShifts(ctx, sc.TenantID, "", "", "OPEN")
		if listErr != nil || len(allOpen) == 0 {
			return domain.CashShift{}, false, nil
		}
		matched := false
		for _, cand := range allOpen {
			if cand.BranchID == branchID || branchID == "default" {
				sh = cand
				matched = true
				break
			}
		}
		if !matched {
			sh = allOpen[0]
		}
	}
	if sh.Status != "OPEN" {
		return domain.CashShift{}, false, nil
	}
	before := sh
	sh.CashKhataCollectedPaise += in.CashKhataCollectedPaise
	sh.CashDrawerExpensesPaise += in.CashDrawerExpensesPaise
	sh.ExpectedCashPaise = sh.OpeningFloatPaise + sh.CashSalesPaise + sh.CashKhataCollectedPaise - sh.CashRefundsPaise - sh.CashDrawerExpensesPaise
	if err := s.repo.SaveShift(ctx, sh); err != nil {
		return domain.CashShift{}, false, err
	}
	s.emitAudit(ctx, "SHIFT_CASH_ADJUSTED", "cash_shift", sh.ShiftID, sh.ShiftID, before, sh)
	return sh, true, nil
}

func (s *Service) ListInvoices(ctx context.Context, businessDate string) ([]domain.Invoice, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListInvoices(ctx, tid, businessDate)
}

func (s *Service) GetInvoice(ctx context.Context, invoiceID string) (domain.Invoice, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return domain.Invoice{}, err
	}
	return s.repo.GetInvoice(ctx, tid, invoiceID)
}

func (s *Service) ListOfflineConflicts(ctx context.Context) ([]domain.OfflineConflict, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListConflicts(ctx, tid)
}

func (s *Service) ResolveOfflineConflict(ctx context.Context, conflictID, note string) (domain.OfflineConflict, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.OfflineConflict{}, err
	}
	c, err := s.repo.GetConflict(ctx, sc.TenantID, conflictID)
	if err != nil {
		return domain.OfflineConflict{}, err
	}
	before := c
	c.Status = "RESOLVED"
	c.ResolvedBy = sc.ActorID
	c.ResolutionNote = note
	if err := s.repo.SaveConflict(ctx, c); err != nil {
		return domain.OfflineConflict{}, err
	}
	if c.InvoiceID != "" {
		if inv, err := s.repo.GetInvoice(ctx, sc.TenantID, c.InvoiceID); err == nil && inv.Status == domain.InvoiceNeedsReconciliation {
			inv.Status = domain.InvoiceFinalized
			_ = s.repo.SaveInvoice(ctx, inv)
		}
	}
	s.emitAudit(ctx, "OFFLINE_CONFLICT_RESOLVED", "offline_conflict", c.ConflictID, c.TxnID, before, c)
	return c, nil
}

func (s *Service) emitAudit(ctx context.Context, action, entityType, entityID, txnID string, before, after any) {
	if s.audit == nil {
		return
	}
	if evt, err := audit.BuildEvent(ctx, action, entityType, entityID, txnID, before, after); err == nil {
		_ = s.audit.Publish(ctx, evt)
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
