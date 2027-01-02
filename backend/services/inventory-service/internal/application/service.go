package application

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/db"
	"github.com/khata-erp/backend/pkg/gst"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/inventory-service/internal/domain"
)

var (
	ErrItemNotFound        = errors.New("inventory item not found")
	ErrSupplierNotFound    = errors.New("supplier not found")
	ErrReservationNotFound = errors.New("stock reservation not found")
	ErrReservationReleased = errors.New("stock reservation already released")
	ErrTransferNotFound    = errors.New("stock transfer not found")
	ErrTransferFinalized   = errors.New("stock transfer is no longer IN_TRANSIT")
)

type Repository interface {
	SaveItem(ctx context.Context, item domain.Item) error
	GetItem(ctx context.Context, tenantID, itemID string) (domain.Item, error)
	ListItems(ctx context.Context, tenantID, branchID string) ([]domain.Item, error)

	AppendMovement(ctx context.Context, mov domain.StockMovement) error
	ListMovements(ctx context.Context, tenantID, branchID, itemID string) ([]domain.StockMovement, error)

	SaveReservation(ctx context.Context, res domain.StockReservation) error
	GetReservationByTxn(ctx context.Context, tenantID, txnID string) (domain.StockReservation, error)
	ListExpiredReservations(ctx context.Context, before time.Time) ([]domain.StockReservation, error)

	SaveSupplier(ctx context.Context, s domain.Supplier) error
	GetSupplier(ctx context.Context, tenantID, supplierID string) (domain.Supplier, error)
	ListSuppliers(ctx context.Context, tenantID string) ([]domain.Supplier, error)

	SavePurchaseBill(ctx context.Context, bill domain.PurchaseBill) error
	ListPurchaseBills(ctx context.Context, tenantID, branchID, businessDate string) ([]domain.PurchaseBill, error)

	SaveTransfer(ctx context.Context, tr domain.StockTransfer) error
	GetTransfer(ctx context.Context, tenantID, transferID string) (domain.StockTransfer, error)
	ListTransfers(ctx context.Context, tenantID, branchID, status string) ([]domain.StockTransfer, error)
}

type QuotaChecker interface {
	CheckQuota(ctx context.Context, tenantID, resource string, currentCount int) error
}

type UpdateItemInput struct {
	Name               *string `json:"name,omitempty"`
	Barcode            *string `json:"barcode,omitempty"`
	Category           *string `json:"category,omitempty"`
	UOM                *string `json:"uom,omitempty"`
	HSNCode            *string `json:"hsn_code,omitempty"`
	TaxCategory        *string `json:"tax_category,omitempty"`
	GSTRateBps         *int64  `json:"gst_rate_bps,omitempty"`
	CessBps            *int64  `json:"cess_bps,omitempty"`
	TaxInclusive       *bool   `json:"tax_inclusive,omitempty"`
	WACCostPaise       *int64  `json:"wac_cost_paise,omitempty"`
	SellingPricePaise  *int64  `json:"selling_price_paise,omitempty"`
	OfferLabel         *string `json:"offer_label,omitempty"`
	OfferDiscountBps   *int64  `json:"offer_discount_bps,omitempty"`
	OfferDiscountPaise *int64  `json:"offer_discount_paise,omitempty"`
	ImageURL           *string `json:"image_url,omitempty"`
	ReorderLevelMilli  *int64  `json:"reorder_level_milli,omitempty"`
	Active             *bool   `json:"active,omitempty"`
}

type CreateItemInput struct {
	SKU                string `json:"sku"`
	Barcode            string `json:"barcode,omitempty"`
	Name               string `json:"name"`
	Category           string `json:"category,omitempty"`
	HSNCode            string `json:"hsn_code"`
	TaxCategory        string `json:"tax_category,omitempty"`
	GSTRateBps         int64  `json:"gst_rate_bps"`
	CessBps            int64  `json:"cess_bps,omitempty"`
	UOM                string `json:"uom"`
	OpeningStockMilli  int64  `json:"opening_stock_milli"`
	ReorderLevelMilli  int64  `json:"reorder_level_milli"`
	OpeningCostPaise   int64  `json:"opening_cost_paise"`
	SellingPricePaise  int64  `json:"selling_price_paise"`
	OfferLabel         string `json:"offer_label,omitempty"`
	OfferDiscountBps   int64  `json:"offer_discount_bps,omitempty"`
	OfferDiscountPaise int64  `json:"offer_discount_paise,omitempty"`
	ImageURL           string `json:"image_url,omitempty"`
	TaxInclusive       bool   `json:"tax_inclusive"`
}

type CreateSupplierInput struct {
	Name      string `json:"name"`
	Phone     string `json:"phone"`
	GSTIN     string `json:"gstin,omitempty"`
	StateCode string `json:"state_code"`
}

type PurchaseLineInput struct {
	ItemID        string `json:"item_id"`
	QtyMilli      int64  `json:"qty_milli"`
	UnitCostPaise int64  `json:"unit_cost_paise"`
}

type RecordPurchaseInput struct {
	TxnID             string              `json:"txn_id,omitempty"`
	SupplierID        string              `json:"supplier_id"`
	SupplierInvoiceNo string              `json:"supplier_invoice_no"`
	BusinessDate      string              `json:"business_date"`
	BuyerStateCode    string              `json:"buyer_state_code"`
	PaymentMode       string              `json:"payment_mode"`
	Lines             []PurchaseLineInput `json:"lines"`
}

type ReserveLineInput struct {
	ItemID   string `json:"item_id"`
	QtyMilli int64  `json:"qty_milli"`
}

type ReserveStockInput struct {
	TxnID               string             `json:"txn_id"`
	NegativeStockPolicy string             `json:"negative_stock_policy"` // BLOCK | WARN | ALLOW_AND_FLAG_RECONCILIATION
	Lines               []ReserveLineInput `json:"lines"`
}

type AdjustStockInput struct {
	ItemID        string              `json:"item_id"`
	TxnID         string              `json:"txn_id,omitempty"`
	Type          domain.MovementType `json:"type"` // ADJUSTMENT_POS | ADJUSTMENT_NEG | DAMAGE
	QtyDeltaMilli int64               `json:"qty_delta_milli"`
	ReasonCode    string              `json:"reason_code"`
	AllowNegative bool                `json:"allow_negative"`
}

type ReturnRestoreLine struct {
	ItemID       string `json:"item_id"`
	QtyMilli     int64  `json:"qty_milli"`
	UnitWACPaise int64  `json:"unit_wac_paise"`
}

type TransferLineInput struct {
	ItemID   string `json:"item_id"`
	QtyMilli int64  `json:"qty_milli"`
}

type CreateTransferInput struct {
	TxnID        string              `json:"txn_id,omitempty"`
	FromBranchID string              `json:"from_branch_id,omitempty"`
	ToBranchID   string              `json:"to_branch_id"`
	Notes        string              `json:"notes,omitempty"`
	Lines        []TransferLineInput `json:"lines"`
}

type Service struct {
	repo     Repository
	seq      db.SequenceGenerator
	audit    audit.Publisher
	outbox   outbox.Store
	tx       db.TxRunner
	quota    QuotaChecker
	blindKey []byte
}

func NewService(repo Repository, seq db.SequenceGenerator, aud audit.Publisher, ob outbox.Store) *Service {
	return &Service{repo: repo, seq: seq, audit: aud, outbox: ob, tx: db.NoopTxRunner{}}
}

func (s *Service) WithTxRunner(tx db.TxRunner) *Service {
	if tx != nil {
		s.tx = tx
	}
	return s
}

func (s *Service) WithQuotaChecker(q QuotaChecker) *Service {
	s.quota = q
	return s
}

func (s *Service) WithBlindIndexKey(key []byte) *Service {
	s.blindKey = key
	return s
}

func (s *Service) txRunner() db.TxRunner {
	if s.tx == nil {
		return db.NoopTxRunner{}
	}
	return s.tx
}

func isSafeImageURL(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return true
	}
	if strings.HasPrefix(s, "/") {
		return !strings.HasPrefix(s, "//") && !strings.HasPrefix(s, `/\`)
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "data:image/png;base64,") ||
		strings.HasPrefix(lower, "data:image/jpeg;base64,") ||
		strings.HasPrefix(lower, "data:image/jpg;base64,") ||
		strings.HasPrefix(lower, "data:image/webp;base64,") ||
		strings.HasPrefix(lower, "data:image/gif;base64,") {
		return len(s) <= 2*1024*1024
	}
	u, err := url.Parse(s)
	if err != nil || strings.ToLower(u.Scheme) != "https" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "metadata.google.internal" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return false
		}
	}
	return true
}

func (s *Service) CreateItem(ctx context.Context, in CreateItemInput) (domain.Item, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Item{}, err
	}
	if strings.TrimSpace(in.SKU) == "" || strings.TrimSpace(in.Name) == "" {
		return domain.Item{}, errors.New("sku and name are required")
	}
	if in.SellingPricePaise < 0 || in.OpeningCostPaise < 0 || in.OpeningStockMilli < 0 || in.ReorderLevelMilli < 0 || in.OfferDiscountPaise < 0 || in.OfferDiscountBps < 0 || in.OfferDiscountBps > 10000 || in.GSTRateBps < 0 || in.CessBps < 0 {
		return domain.Item{}, errors.New("invalid negative or out-of-range item pricing/tax/stock value")
	}
	if !isSafeImageURL(in.ImageURL) {
		return domain.Item{}, errors.New("invalid or unsafe image_url")
	}
	if s.quota != nil {
		existing, _ := s.repo.ListItems(ctx, sc.TenantID, sc.BranchID)
		if err := s.quota.CheckQuota(ctx, sc.TenantID, "skus", len(existing)); err != nil {
			return domain.Item{}, err
		}
	}
	if in.TaxCategory == "" {
		in.TaxCategory = string(gst.CatTaxable)
	}
	if in.UOM == "" {
		in.UOM = "pcs"
	}
	branchID := sc.BranchID
	if branchID == "" {
		branchID = "default"
	}
	now := time.Now().UTC()
	item := domain.Item{
		ItemID:             ulid.New(),
		TenantID:           sc.TenantID,
		BranchID:           branchID,
		SKU:                in.SKU,
		Barcode:            in.Barcode,
		Name:               in.Name,
		Category:           in.Category,
		HSNCode:            in.HSNCode,
		TaxCategory:        in.TaxCategory,
		GSTRateBps:         in.GSTRateBps,
		CessBps:            in.CessBps,
		UOM:                in.UOM,
		CurrentStockMilli:  in.OpeningStockMilli,
		ReorderLevelMilli:  in.ReorderLevelMilli,
		WACCostPaise:       in.OpeningCostPaise,
		SellingPricePaise:  in.SellingPricePaise,
		OfferLabel:         strings.TrimSpace(in.OfferLabel),
		OfferDiscountBps:   in.OfferDiscountBps,
		OfferDiscountPaise: in.OfferDiscountPaise,
		ImageURL:           strings.TrimSpace(in.ImageURL),
		TaxInclusive:       in.TaxInclusive,
		Active:             true,
		SchemaVersion:      2,
		UpdatedAt:          now,
	}
	if err := s.repo.SaveItem(ctx, item); err != nil {
		return domain.Item{}, err
	}
	if in.OpeningStockMilli != 0 {
		_ = s.repo.AppendMovement(ctx, domain.StockMovement{
			MovementID:        ulid.New(),
			TenantID:          sc.TenantID,
			BranchID:          branchID,
			ItemID:            item.ItemID,
			TxnID:             ulid.New(),
			Type:              domain.MoveOpening,
			QtyDeltaMilli:     in.OpeningStockMilli,
			BalanceAfterMilli: item.CurrentStockMilli,
			UnitCostPaise:     item.WACCostPaise,
			ReasonCode:        "OPENING_STOCK",
			ActorID:           sc.ActorID,
			CreatedAt:         now,
		})
	}
	s.emitAudit(ctx, "ITEM_CREATED", "item", item.ItemID, item.ItemID, nil, item)
	return item, nil
}

func (s *Service) ListItems(ctx context.Context) ([]domain.Item, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListItems(ctx, sc.TenantID, sc.BranchID)
}

func (s *Service) ListItemsAllBranches(ctx context.Context) ([]domain.Item, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.ListItems(ctx, sc.TenantID, "")
	if err != nil {
		return nil, err
	}
	// Restrict items to actor's permitted branches unless wildcard "*" branch access is held.
	hasWildcardBranch := false
	for _, b := range sc.BranchIDs {
		if b == "*" {
			hasWildcardBranch = true
			break
		}
	}
	if len(sc.BranchIDs) > 0 && !hasWildcardBranch {
		filtered := make([]domain.Item, 0, len(items))
		for _, it := range items {
			if it.BranchID == "" || it.BranchID == "default" || sc.HasBranchAccess(it.BranchID) {
				filtered = append(filtered, it)
			}
		}
		return filtered, nil
	}
	return items, nil
}

func (s *Service) SearchItems(ctx context.Context, query, barcode string, allBranches ...bool) ([]domain.Item, error) {
	var (
		items []domain.Item
		err   error
	)
	if len(allBranches) > 0 && allBranches[0] {
		items, err = s.ListItemsAllBranches(ctx)
	} else {
		items, err = s.ListItems(ctx)
	}
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	bc := strings.TrimSpace(barcode)
	if q == "" && bc == "" {
		return items, nil
	}
	out := make([]domain.Item, 0, len(items))
	for _, it := range items {
		if bc != "" && it.Barcode == bc {
			out = append(out, it)
			continue
		}
		if q != "" && (strings.Contains(strings.ToLower(it.Name), q) || strings.Contains(strings.ToLower(it.SKU), q) || strings.Contains(strings.ToLower(it.Barcode), q)) {
			out = append(out, it)
		}
	}
	return out, nil
}

func ensureBranchMatch(sc tenant.SecurityContext, item domain.Item) error {
	if sc.BranchID != "" && sc.BranchID != "default" && item.BranchID != "" && item.BranchID != "default" && item.BranchID != sc.BranchID {
		return tenant.ErrCrossBranchAccess
	}
	return nil
}

func (s *Service) UpdateItem(ctx context.Context, itemID string, in UpdateItemInput) (domain.Item, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Item{}, err
	}
	it, err := s.repo.GetItem(ctx, sc.TenantID, itemID)
	if err != nil {
		return domain.Item{}, err
	}
	if err := ensureBranchMatch(sc, it); err != nil {
		return domain.Item{}, err
	}
	before := it
	if in.Name != nil {
		it.Name = strings.TrimSpace(*in.Name)
	}
	if in.Barcode != nil {
		it.Barcode = strings.TrimSpace(*in.Barcode)
	}
	if in.Category != nil {
		it.Category = strings.TrimSpace(*in.Category)
	}
	if in.UOM != nil && strings.TrimSpace(*in.UOM) != "" {
		it.UOM = strings.TrimSpace(*in.UOM)
	}
	if in.HSNCode != nil {
		it.HSNCode = strings.TrimSpace(*in.HSNCode)
	}
	if in.TaxCategory != nil && strings.TrimSpace(*in.TaxCategory) != "" {
		it.TaxCategory = strings.TrimSpace(*in.TaxCategory)
	}
	if in.GSTRateBps != nil {
		it.GSTRateBps = *in.GSTRateBps
	}
	if in.CessBps != nil {
		it.CessBps = *in.CessBps
	}
	if in.TaxInclusive != nil {
		it.TaxInclusive = *in.TaxInclusive
	}
	if in.WACCostPaise != nil {
		it.WACCostPaise = *in.WACCostPaise
	}
	if in.SellingPricePaise != nil {
		if *in.SellingPricePaise < 0 {
			return domain.Item{}, errors.New("selling_price_paise cannot be negative")
		}
		it.SellingPricePaise = *in.SellingPricePaise
	}
	if in.OfferLabel != nil {
		it.OfferLabel = strings.TrimSpace(*in.OfferLabel)
	}
	if in.OfferDiscountBps != nil {
		if *in.OfferDiscountBps < 0 || *in.OfferDiscountBps > 10000 {
			return domain.Item{}, errors.New("offer_discount_bps out of range")
		}
		it.OfferDiscountBps = *in.OfferDiscountBps
	}
	if in.OfferDiscountPaise != nil {
		if *in.OfferDiscountPaise < 0 {
			return domain.Item{}, errors.New("offer_discount_paise cannot be negative")
		}
		it.OfferDiscountPaise = *in.OfferDiscountPaise
	}
	if in.ImageURL != nil {
		if !isSafeImageURL(*in.ImageURL) {
			return domain.Item{}, errors.New("invalid or unsafe image_url")
		}
		it.ImageURL = strings.TrimSpace(*in.ImageURL)
	}
	if in.ReorderLevelMilli != nil {
		it.ReorderLevelMilli = *in.ReorderLevelMilli
	}
	if in.Active != nil {
		it.Active = *in.Active
	}
	it.UpdatedAt = time.Now().UTC()
	if err := s.repo.SaveItem(ctx, it); err != nil {
		return domain.Item{}, err
	}
	s.emitAudit(ctx, "ITEM_UPDATED", "item", it.ItemID, it.ItemID, before, it)
	return it, nil
}

func (s *Service) LowStockItems(ctx context.Context) ([]domain.Item, error) {
	items, err := s.ListItems(ctx)
	if err != nil {
		return nil, err
	}
	var low []domain.Item
	for _, it := range items {
		if it.Active && it.CurrentStockMilli <= it.ReorderLevelMilli {
			low = append(low, it)
		}
	}
	return low, nil
}

func (s *Service) CreateSupplier(ctx context.Context, in CreateSupplierInput) (domain.Supplier, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Supplier{}, err
	}
	sup := domain.Supplier{
		SupplierID: ulid.New(),
		TenantID:   sc.TenantID,
		BranchID:   sc.BranchID,
		Name:       in.Name,
		Phone:      in.Phone,
		GSTIN:      in.GSTIN,
		StateCode:  in.StateCode,
		Active:     true,
		CreatedAt:  time.Now().UTC(),
	}
	if len(s.blindKey) > 0 {
		sup.PhoneHash = auth.BlindIndexHMAC(s.blindKey, in.Phone)
	}
	if err := s.repo.SaveSupplier(ctx, sup); err != nil {
		return domain.Supplier{}, err
	}
	return sup, nil
}

func (s *Service) ListSuppliers(ctx context.Context) ([]domain.Supplier, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListSuppliers(ctx, sc.TenantID)
}

type SupplierPaymentInput struct {
	AmountPaise int64  `json:"amount_paise"`
	PaymentMode string `json:"payment_mode"` // CASH | BANK_UPI
	ReferenceNo string `json:"reference_no,omitempty"`
	Notes       string `json:"notes,omitempty"`
}

// RecordSupplierPayment settles part or all of a supplier's outstanding payable balance.
func (s *Service) RecordSupplierPayment(ctx context.Context, supplierID string, in SupplierPaymentInput) (domain.Supplier, domain.SupplierPayment, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Supplier{}, domain.SupplierPayment{}, err
	}
	if in.AmountPaise <= 0 {
		return domain.Supplier{}, domain.SupplierPayment{}, errors.New("payment amount must be positive")
	}
	mode := strings.ToUpper(strings.TrimSpace(in.PaymentMode))
	if mode == "" {
		mode = "BANK_UPI"
	}
	branchID := sc.BranchID
	if branchID == "" {
		branchID = "default"
	}
	var (
		beforeSup domain.Supplier
		afterSup  domain.Supplier
	)
	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		sup, err := s.repo.GetSupplier(txCtx, sc.TenantID, supplierID)
		if err != nil {
			return err
		}
		if in.AmountPaise > sup.PayableBalancePaise {
			return errors.New("payment exceeds outstanding payable balance")
		}
		beforeSup = sup
		sup.PayableBalancePaise -= in.AmountPaise
		if err := s.repo.SaveSupplier(txCtx, sup); err != nil {
			return err
		}
		afterSup = sup
		return nil
	}); err != nil {
		return domain.Supplier{}, domain.SupplierPayment{}, err
	}
	pay := domain.SupplierPayment{
		PaymentID:   ulid.New(),
		TenantID:    sc.TenantID,
		BranchID:    branchID,
		SupplierID:  afterSup.SupplierID,
		AmountPaise: in.AmountPaise,
		PaymentMode: mode,
		ReferenceNo: strings.TrimSpace(in.ReferenceNo),
		Notes:       strings.TrimSpace(in.Notes),
		ActorID:     sc.ActorID,
		CreatedAt:   time.Now().UTC(),
	}
	s.emitAudit(ctx, "SUPPLIER_PAYMENT_RECORDED", "supplier", afterSup.SupplierID, pay.PaymentID, beforeSup, map[string]any{
		"supplier": afterSup,
		"payment":  pay,
	})
	s.emitOutbox(ctx, "inventory.stock.moved", "SupplierPaymentRecorded", pay.PaymentID, pay.PaymentID, pay)
	return afterSup, pay, nil
}

func (s *Service) RecordPurchaseBill(ctx context.Context, in RecordPurchaseInput) (domain.PurchaseBill, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.PurchaseBill{}, err
	}
	sup, err := s.repo.GetSupplier(ctx, sc.TenantID, in.SupplierID)
	if err != nil {
		return domain.PurchaseBill{}, err
	}
	if in.TxnID == "" {
		in.TxnID = ulid.New()
	}
	if in.BusinessDate == "" {
		in.BusinessDate = time.Now().UTC().Format("2006-01-02")
	}
	docNo := in.TxnID
	if s.seq != nil {
		docNo, _ = s.seq.NextDocNumber(ctx, sc.TenantID, "PUR", db.FiscalYearIndia(time.Now().UTC()))
	}

	bill := domain.PurchaseBill{
		PurchaseID:        ulid.New(),
		TenantID:          sc.TenantID,
		BranchID:          sc.BranchID,
		TxnID:             in.TxnID,
		DocNumber:         docNo,
		SupplierID:        sup.SupplierID,
		SupplierInvoiceNo: in.SupplierInvoiceNo,
		BusinessDate:      in.BusinessDate,
		PaymentMode:       in.PaymentMode,
		ActorID:           sc.ActorID,
		CreatedAt:         time.Now().UTC(),
	}

	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		for _, lineIn := range in.Lines {
			item, err := s.repo.GetItem(txCtx, sc.TenantID, lineIn.ItemID)
			if err != nil {
				return err
			}
			if err := ensureBranchMatch(sc, item); err != nil {
				return err
			}
			taxRes, err := gst.CalculateLineWithRegime(gst.LineInput{
				ItemID:         item.ItemID,
				HSNCode:        item.HSNCode,
				TaxCategory:    gst.TaxCategory(item.TaxCategory),
				QtyMilli:       lineIn.QtyMilli,
				UnitPricePaise: lineIn.UnitCostPaise,
				GSTRateBps:     item.GSTRateBps,
				CessBps:        item.CessBps,
			}, sup.StateCode, in.BuyerStateCode, gst.RegimeRegular)
			if err != nil {
				return err
			}
			item.ApplyPurchaseIn(lineIn.QtyMilli, lineIn.UnitCostPaise)
			if err := s.repo.SaveItem(txCtx, item); err != nil {
				return err
			}
			if err := s.repo.AppendMovement(txCtx, domain.StockMovement{
				MovementID:        ulid.New(),
				TenantID:          sc.TenantID,
				BranchID:          sc.BranchID,
				ItemID:            item.ItemID,
				TxnID:             in.TxnID,
				Type:              domain.MovePurchaseIn,
				QtyDeltaMilli:     lineIn.QtyMilli,
				BalanceAfterMilli: item.CurrentStockMilli,
				UnitCostPaise:     lineIn.UnitCostPaise,
				ReasonCode:        "PURCHASE_BILL:" + docNo,
				ActorID:           sc.ActorID,
				CreatedAt:         bill.CreatedAt,
			}); err != nil {
				return err
			}
			bill.Lines = append(bill.Lines, domain.PurchaseLine{
				ItemID:         item.ItemID,
				QtyMilli:       lineIn.QtyMilli,
				UnitCostPaise:  lineIn.UnitCostPaise,
				TaxablePaise:   taxRes.TaxablePaise,
				CGSTPaise:      taxRes.CGSTPaise,
				SGSTPaise:      taxRes.SGSTPaise,
				IGSTPaise:      taxRes.IGSTPaise,
				CessPaise:      taxRes.CessPaise,
				LineTotalPaise: taxRes.LineTotalPaise,
			})
			bill.TaxableTotalPaise += taxRes.TaxablePaise
			bill.ITCTaxTotalPaise += taxRes.TotalTaxPaise + taxRes.CessPaise
			bill.GrandTotalPaise += taxRes.LineTotalPaise
		}

		if in.PaymentMode == "CREDIT_PAYABLE" {
			sup.PayableBalancePaise += bill.GrandTotalPaise
			if err := s.repo.SaveSupplier(txCtx, sup); err != nil {
				return err
			}
		}
		return s.repo.SavePurchaseBill(txCtx, bill)
	}); err != nil {
		return domain.PurchaseBill{}, err
	}
	s.emitAudit(ctx, "PURCHASE_RECORDED", "purchase_bill", bill.PurchaseID, bill.TxnID, nil, bill)
	s.emitOutbox(ctx, "inventory.stock.moved", "PurchaseRecorded", bill.PurchaseID, bill.TxnID, bill)
	return bill, nil
}

func (s *Service) AdjustStock(ctx context.Context, in AdjustStockInput) (domain.StockMovement, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.StockMovement{}, err
	}
	if in.TxnID == "" {
		in.TxnID = ulid.New()
	}
	var (
		beforeStock int64
		mov         domain.StockMovement
		targetID    string
	)
	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		item, err := s.repo.GetItem(txCtx, sc.TenantID, in.ItemID)
		if err != nil {
			return err
		}
		if err := ensureBranchMatch(sc, item); err != nil {
			return err
		}
		if in.QtyDeltaMilli < 0 && !in.AllowNegative && item.CurrentStockMilli+in.QtyDeltaMilli < 0 {
			return domain.ErrInsufficientStock
		}
		beforeStock = item.CurrentStockMilli
		targetID = item.ItemID
		item.CurrentStockMilli += in.QtyDeltaMilli
		item.UpdatedAt = time.Now().UTC()
		if err := s.repo.SaveItem(txCtx, item); err != nil {
			return err
		}
		mov = domain.StockMovement{
			MovementID:        ulid.New(),
			TenantID:          sc.TenantID,
			BranchID:          sc.BranchID,
			ItemID:            item.ItemID,
			TxnID:             in.TxnID,
			Type:              in.Type,
			QtyDeltaMilli:     in.QtyDeltaMilli,
			BalanceAfterMilli: item.CurrentStockMilli,
			UnitCostPaise:     item.WACCostPaise,
			ReasonCode:        in.ReasonCode,
			ActorID:           sc.ActorID,
			CreatedAt:         time.Now().UTC(),
		}
		return s.repo.AppendMovement(txCtx, mov)
	}); err != nil {
		return domain.StockMovement{}, err
	}
	s.emitAudit(ctx, "STOCK_ADJUSTED", "item", targetID, in.TxnID, beforeStock, mov.BalanceAfterMilli)
	return mov, nil
}

// ReserveStock executes Phase 1 of the Sale Saga idempotently by txn_id.
func (s *Service) ReserveStock(ctx context.Context, in ReserveStockInput) (domain.StockReservation, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.StockReservation{}, err
	}
	if existing, err := s.repo.GetReservationByTxn(ctx, sc.TenantID, in.TxnID); err == nil {
		if existing.Status == domain.ResReleased {
			return domain.StockReservation{}, ErrReservationReleased
		}
		return existing, nil
	}

	allowNegative := in.NegativeStockPolicy != "" && in.NegativeStockPolicy != "BLOCK"
	var res domain.StockReservation
	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		resLines := make([]domain.ReservationLine, 0, len(in.Lines))
		for _, l := range in.Lines {
			item, err := s.repo.GetItem(txCtx, sc.TenantID, l.ItemID)
			if err != nil {
				return err
			}
			wac, err := item.DeductForSale(l.QtyMilli, allowNegative)
			if err != nil {
				return err
			}
			if err := s.repo.SaveItem(txCtx, item); err != nil {
				return err
			}
			resLines = append(resLines, domain.ReservationLine{
				ItemID:       item.ItemID,
				SKU:          item.SKU,
				Name:         item.Name,
				HSNCode:      item.HSNCode,
				TaxCategory:  item.TaxCategory,
				GSTRateBps:   item.GSTRateBps,
				CessBps:      item.CessBps,
				TaxInclusive: item.TaxInclusive,
				QtyMilli:     l.QtyMilli,
				UnitWACPaise: wac,
			})
		}

		now := time.Now().UTC()
		res = domain.StockReservation{
			ReservationID: ulid.New(),
			TenantID:      sc.TenantID,
			BranchID:      sc.BranchID,
			TxnID:         in.TxnID,
			Lines:         resLines,
			Status:        domain.ResReserved,
			ExpiresAt:     now.Add(2 * time.Minute),
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		return s.repo.SaveReservation(txCtx, res)
	}); err != nil {
		return domain.StockReservation{}, err
	}
	return res, nil
}

// ConfirmReservation seals SALE_OUT stock movements idempotently on txn_id.
func (s *Service) ConfirmReservation(ctx context.Context, txnID string) (domain.StockReservation, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.StockReservation{}, err
	}
	var res domain.StockReservation
	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		var err error
		res, err = s.repo.GetReservationByTxn(txCtx, sc.TenantID, txnID)
		if err != nil {
			return err
		}
		if res.Status == domain.ResConfirmed {
			return nil
		}
		if res.Status == domain.ResReleased {
			return ErrReservationReleased
		}
		now := time.Now().UTC()
		for _, l := range res.Lines {
			item, err := s.repo.GetItem(txCtx, sc.TenantID, l.ItemID)
			if err != nil {
				return err
			}
			movBranchID := item.BranchID
			if movBranchID == "" {
				movBranchID = res.BranchID
			}
			if err := s.repo.AppendMovement(txCtx, domain.StockMovement{
				MovementID:        ulid.New(),
				TenantID:          sc.TenantID,
				BranchID:          movBranchID,
				ItemID:            l.ItemID,
				TxnID:             txnID,
				Type:              domain.MoveSaleOut,
				QtyDeltaMilli:     -l.QtyMilli,
				BalanceAfterMilli: item.CurrentStockMilli,
				UnitCostPaise:     l.UnitWACPaise,
				ReasonCode:        "SALE_CONFIRMED",
				ActorID:           sc.ActorID,
				CreatedAt:         now,
			}); err != nil {
				return err
			}
		}
		res.Status = domain.ResConfirmed
		res.UpdatedAt = now
		return s.repo.SaveReservation(txCtx, res)
	}); err != nil {
		return domain.StockReservation{}, err
	}
	s.emitOutbox(ctx, "inventory.stock.moved", "StockConfirmed", res.ReservationID, txnID, res)
	return res, nil
}

// ReleaseReservation executes compensating stock restoration idempotently on txn_id.
func (s *Service) ReleaseReservation(ctx context.Context, txnID string) (domain.StockReservation, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.StockReservation{}, err
	}
	var res domain.StockReservation
	if err := s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		var err error
		res, err = s.repo.GetReservationByTxn(txCtx, sc.TenantID, txnID)
		if err != nil {
			return err
		}
		if res.Status == domain.ResReleased {
			return nil
		}
		for _, l := range res.Lines {
			item, err := s.repo.GetItem(txCtx, sc.TenantID, l.ItemID)
			if err != nil {
				return err
			}
			item.CurrentStockMilli += l.QtyMilli
			item.UpdatedAt = time.Now().UTC()
			if err := s.repo.SaveItem(txCtx, item); err != nil {
				return err
			}
		}
		res.Status = domain.ResReleased
		res.UpdatedAt = time.Now().UTC()
		return s.repo.SaveReservation(txCtx, res)
	}); err != nil {
		return domain.StockReservation{}, err
	}
	return res, nil
}

// RestoreReturnStock restores returned goods at original invoice line WAC cost.
func (s *Service) RestoreReturnStock(ctx context.Context, txnID string, lines []ReturnRestoreLine) error {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		for _, l := range lines {
			item, err := s.repo.GetItem(txCtx, sc.TenantID, l.ItemID)
			if err != nil {
				return err
			}
			item.ApplyReturnIn(l.QtyMilli, l.UnitWACPaise)
			if err := s.repo.SaveItem(txCtx, item); err != nil {
				return err
			}
			if err := s.repo.AppendMovement(txCtx, domain.StockMovement{
				MovementID:        ulid.New(),
				TenantID:          sc.TenantID,
				BranchID:          sc.BranchID,
				ItemID:            item.ItemID,
				TxnID:             txnID,
				Type:              domain.MoveReturnIn,
				QtyDeltaMilli:     l.QtyMilli,
				BalanceAfterMilli: item.CurrentStockMilli,
				UnitCostPaise:     l.UnitWACPaise,
				ReasonCode:        "SALES_RETURN",
				ActorID:           sc.ActorID,
				CreatedAt:         now,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) ListMovements(ctx context.Context, itemID string) ([]domain.StockMovement, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListMovements(ctx, sc.TenantID, sc.BranchID, itemID)
}

func (s *Service) ListPurchaseBills(ctx context.Context, businessDate string) ([]domain.PurchaseBill, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListPurchaseBills(ctx, sc.TenantID, sc.BranchID, businessDate)
}

func (s *Service) ListPurchaseBillsAllBranches(ctx context.Context, businessDate string) ([]domain.PurchaseBill, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	if len(sc.BranchIDs) > 0 {
		allowedAll := false
		for _, b := range sc.BranchIDs {
			if b == "*" {
				allowedAll = true
				break
			}
		}
		if !allowedAll {
			return nil, tenant.ErrCrossBranchAccess
		}
	}
	return s.repo.ListPurchaseBills(ctx, sc.TenantID, "", businessDate)
}

// ReleaseExpiredReservations releases timed-out stock reservations whose Saga never completed.
func (s *Service) ReleaseExpiredReservations(ctx context.Context) (int, error) {
	expired, err := s.repo.ListExpiredReservations(ctx, time.Now().UTC())
	if err != nil {
		return 0, err
	}
	released := 0
	for _, res := range expired {
		tCtx := tenant.WithContext(ctx, tenant.SecurityContext{
			TenantID: res.TenantID,
			BranchID: res.BranchID,
			ActorID:  "reservation-sweeper",
		})
		if _, err := s.ReleaseReservation(tCtx, res.TxnID); err == nil {
			released++
		}
	}
	return released, nil
}

func (s *Service) CreateStockTransfer(ctx context.Context, in CreateTransferInput) (domain.StockTransfer, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.StockTransfer{}, err
	}
	fromBranch := strings.TrimSpace(in.FromBranchID)
	if fromBranch == "" {
		fromBranch = sc.BranchID
	}
	if fromBranch == "" {
		fromBranch = "default"
	}
	toBranch := strings.TrimSpace(in.ToBranchID)
	if toBranch == "" {
		return domain.StockTransfer{}, errors.New("to_branch_id is required")
	}
	if fromBranch == toBranch {
		return domain.StockTransfer{}, errors.New("destination branch must differ from source branch")
	}
	if !sc.HasBranchAccess(fromBranch) {
		return domain.StockTransfer{}, tenant.ErrCrossBranchAccess
	}
	if len(in.Lines) == 0 {
		return domain.StockTransfer{}, errors.New("at least one transfer item line is required")
	}

	txnID := strings.TrimSpace(in.TxnID)
	if txnID == "" {
		txnID = ulid.New()
	}
	docNo := "TRF-" + txnID[len(txnID)-6:]
	now := time.Now().UTC()
	if s.seq != nil {
		if gen, sErr := s.seq.NextDocNumber(ctx, sc.TenantID, "TRF", db.FiscalYearIndia(now)); sErr == nil && gen != "" {
			docNo = gen
		}
	}

	mergedQty := make(map[string]int64, len(in.Lines))
	order := make([]string, 0, len(in.Lines))
	for _, ln := range in.Lines {
		id := strings.TrimSpace(ln.ItemID)
		if id == "" || ln.QtyMilli <= 0 {
			return domain.StockTransfer{}, domain.ErrNegativeQuantity
		}
		if _, seen := mergedQty[id]; !seen {
			order = append(order, id)
		}
		mergedQty[id] += ln.QtyMilli
	}

	var (
		lines      []domain.StockTransferLine
		totalQty   int64
		totalValue int64
	)

	err = s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		lines = make([]domain.StockTransferLine, 0, len(order))
		totalQty = 0
		totalValue = 0
		for _, itemID := range order {
			qtyMilli := mergedQty[itemID]
			it, gErr := s.repo.GetItem(txCtx, sc.TenantID, itemID)
			if gErr != nil {
				return gErr
			}
			itBranch := it.BranchID
			if itBranch == "" {
				itBranch = "default"
			}
			if itBranch != fromBranch {
				return tenant.ErrCrossBranchAccess
			}
			unitWAC, dErr := it.DeductForSale(qtyMilli, false)
			if dErr != nil {
				return dErr
			}
			if sErr := s.repo.SaveItem(txCtx, it); sErr != nil {
				return sErr
			}
			mov := domain.StockMovement{
				MovementID:        ulid.New(),
				TenantID:          sc.TenantID,
				BranchID:          fromBranch,
				ItemID:            it.ItemID,
				TxnID:             txnID,
				Type:              domain.MoveTransferOut,
				QtyDeltaMilli:     -qtyMilli,
				BalanceAfterMilli: it.CurrentStockMilli,
				UnitCostPaise:     unitWAC,
				ReasonCode:        "TRANSFER_TO:" + toBranch,
				ActorID:           sc.ActorID,
				CreatedAt:         now,
			}
			if aErr := s.repo.AppendMovement(txCtx, mov); aErr != nil {
				return aErr
			}
			val := (qtyMilli * unitWAC) / 1000
			lines = append(lines, domain.StockTransferLine{
				SourceItemID: it.ItemID,
				SKU:          it.SKU,
				Name:         it.Name,
				UOM:          it.UOM,
				QtyMilli:     qtyMilli,
				UnitWACPaise: unitWAC,
				ValuePaise:   val,
			})
			totalQty += qtyMilli
			totalValue += val
		}
		return nil
	})
	if err != nil {
		return domain.StockTransfer{}, err
	}

	tr := domain.StockTransfer{
		TransferID:      ulid.New(),
		TenantID:        sc.TenantID,
		DocNumber:       docNo,
		TxnID:           txnID,
		FromBranchID:    fromBranch,
		ToBranchID:      toBranch,
		Status:          domain.TransferInTransit,
		Lines:           lines,
		TotalQtyMilli:   totalQty,
		TotalValuePaise: totalValue,
		Notes:           strings.TrimSpace(in.Notes),
		CreatedBy:       sc.ActorID,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := s.repo.SaveTransfer(ctx, tr); err != nil {
		return domain.StockTransfer{}, err
	}
	s.emitAudit(ctx, "STOCK_TRANSFER_DISPATCHED", "stock_transfer", tr.TransferID, tr.TxnID, nil, tr)
	s.emitOutbox(ctx, "inventory.stock.moved", "StockTransferDispatched", tr.TransferID, tr.TxnID, tr)
	return tr, nil
}

func (s *Service) ReceiveStockTransfer(ctx context.Context, transferID string) (domain.StockTransfer, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.StockTransfer{}, err
	}
	var before, after domain.StockTransfer
	err = s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		tr, gErr := s.repo.GetTransfer(txCtx, sc.TenantID, strings.TrimSpace(transferID))
		if gErr != nil {
			return gErr
		}
		if !sc.HasBranchAccess(tr.ToBranchID) {
			return tenant.ErrCrossBranchAccess
		}
		if tr.Status != domain.TransferInTransit {
			return ErrTransferFinalized
		}
		before = tr

		destItems, lErr := s.repo.ListItems(txCtx, sc.TenantID, tr.ToBranchID)
		if lErr != nil {
			return lErr
		}
		bySKU := make(map[string]domain.Item, len(destItems))
		for _, di := range destItems {
			bySKU[strings.ToUpper(strings.TrimSpace(di.SKU))] = di
		}
		now := time.Now().UTC()
		for i, ln := range tr.Lines {
			skuKey := strings.ToUpper(strings.TrimSpace(ln.SKU))
			destItem, exists := bySKU[skuKey]
			if !exists {
				srcItem, sErr := s.repo.GetItem(txCtx, sc.TenantID, ln.SourceItemID)
				if sErr != nil {
					return sErr
				}
				destItem = domain.Item{
					ItemID:             ulid.New(),
					TenantID:           sc.TenantID,
					BranchID:           tr.ToBranchID,
					SKU:                srcItem.SKU,
					Barcode:            srcItem.Barcode,
					Name:               srcItem.Name,
					Category:           srcItem.Category,
					HSNCode:            srcItem.HSNCode,
					TaxCategory:        srcItem.TaxCategory,
					GSTRateBps:         srcItem.GSTRateBps,
					CessBps:            srcItem.CessBps,
					UOM:                srcItem.UOM,
					CurrentStockMilli:  0,
					ReorderLevelMilli:  srcItem.ReorderLevelMilli,
					WACCostPaise:       ln.UnitWACPaise,
					SellingPricePaise:  srcItem.SellingPricePaise,
					OfferLabel:         srcItem.OfferLabel,
					OfferDiscountBps:   srcItem.OfferDiscountBps,
					OfferDiscountPaise: srcItem.OfferDiscountPaise,
					ImageURL:           srcItem.ImageURL,
					TaxInclusive:       srcItem.TaxInclusive,
					Active:             true,
					SchemaVersion:      2,
					UpdatedAt:          now,
				}
			}
			destItem.ApplyPurchaseIn(ln.QtyMilli, ln.UnitWACPaise)
			if saveErr := s.repo.SaveItem(txCtx, destItem); saveErr != nil {
				return saveErr
			}
			bySKU[skuKey] = destItem
			tr.Lines[i].DestItemID = destItem.ItemID

			mov := domain.StockMovement{
				MovementID:        ulid.New(),
				TenantID:          sc.TenantID,
				BranchID:          tr.ToBranchID,
				ItemID:            destItem.ItemID,
				TxnID:             tr.TxnID,
				Type:              domain.MoveTransferIn,
				QtyDeltaMilli:     ln.QtyMilli,
				BalanceAfterMilli: destItem.CurrentStockMilli,
				UnitCostPaise:     ln.UnitWACPaise,
				ReasonCode:        "TRANSFER_FROM:" + tr.FromBranchID,
				ActorID:           sc.ActorID,
				CreatedAt:         now,
			}
			if aErr := s.repo.AppendMovement(txCtx, mov); aErr != nil {
				return aErr
			}
		}
		tr.Status = domain.TransferReceived
		tr.ReceivedBy = sc.ActorID
		tr.ReceivedAt = &now
		tr.UpdatedAt = now
		if saveErr := s.repo.SaveTransfer(txCtx, tr); saveErr != nil {
			return saveErr
		}
		after = tr
		return nil
	})
	if err != nil {
		return domain.StockTransfer{}, err
	}
	s.emitAudit(ctx, "STOCK_TRANSFER_RECEIVED", "stock_transfer", after.TransferID, after.TxnID, before, after)
	s.emitOutbox(ctx, "inventory.stock.moved", "StockTransferReceived", after.TransferID, after.TxnID, after)
	return after, nil
}

func (s *Service) CancelStockTransfer(ctx context.Context, transferID, reason string) (domain.StockTransfer, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.StockTransfer{}, err
	}
	var before, after domain.StockTransfer
	err = s.txRunner().WithTransaction(ctx, func(txCtx context.Context) error {
		tr, gErr := s.repo.GetTransfer(txCtx, sc.TenantID, strings.TrimSpace(transferID))
		if gErr != nil {
			return gErr
		}
		if !sc.HasBranchAccess(tr.FromBranchID) && !sc.HasBranchAccess(tr.ToBranchID) {
			return tenant.ErrCrossBranchAccess
		}
		if tr.Status != domain.TransferInTransit {
			return ErrTransferFinalized
		}
		before = tr
		now := time.Now().UTC()
		for _, ln := range tr.Lines {
			srcItem, sErr := s.repo.GetItem(txCtx, sc.TenantID, ln.SourceItemID)
			if sErr != nil {
				return sErr
			}
			srcItem.ApplyReturnIn(ln.QtyMilli, ln.UnitWACPaise)
			if saveErr := s.repo.SaveItem(txCtx, srcItem); saveErr != nil {
				return saveErr
			}
			mov := domain.StockMovement{
				MovementID:        ulid.New(),
				TenantID:          sc.TenantID,
				BranchID:          tr.FromBranchID,
				ItemID:            srcItem.ItemID,
				TxnID:             tr.TxnID,
				Type:              domain.MoveTransferIn,
				QtyDeltaMilli:     ln.QtyMilli,
				BalanceAfterMilli: srcItem.CurrentStockMilli,
				UnitCostPaise:     ln.UnitWACPaise,
				ReasonCode:        "TRANSFER_CANCELLED:" + tr.DocNumber,
				ActorID:           sc.ActorID,
				CreatedAt:         now,
			}
			if aErr := s.repo.AppendMovement(txCtx, mov); aErr != nil {
				return aErr
			}
		}
		tr.Status = domain.TransferCancelled
		tr.CancelledBy = sc.ActorID
		tr.CancelledAt = &now
		tr.UpdatedAt = now
		if cleanReason := strings.TrimSpace(reason); cleanReason != "" {
			if tr.Notes != "" {
				tr.Notes = tr.Notes + " | Cancelled: " + cleanReason
			} else {
				tr.Notes = "Cancelled: " + cleanReason
			}
		}
		if saveErr := s.repo.SaveTransfer(txCtx, tr); saveErr != nil {
			return saveErr
		}
		after = tr
		return nil
	})
	if err != nil {
		return domain.StockTransfer{}, err
	}
	s.emitAudit(ctx, "STOCK_TRANSFER_CANCELLED", "stock_transfer", after.TransferID, after.TxnID, before, after)
	s.emitOutbox(ctx, "inventory.stock.moved", "StockTransferCancelled", after.TransferID, after.TxnID, after)
	return after, nil
}

func (s *Service) ListStockTransfers(ctx context.Context, status string, allBranches bool) ([]domain.StockTransfer, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	var cleanStatus string
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "":
		cleanStatus = ""
	case string(domain.TransferInTransit):
		cleanStatus = string(domain.TransferInTransit)
	case string(domain.TransferReceived):
		cleanStatus = string(domain.TransferReceived)
	case string(domain.TransferCancelled):
		cleanStatus = string(domain.TransferCancelled)
	default:
		return nil, errors.New("invalid transfer status")
	}
	branchFilter := sc.BranchID
	if allBranches {
		hasWildcard := false
		for _, b := range sc.BranchIDs {
			if b == "*" {
				hasWildcard = true
				break
			}
		}
		if len(sc.BranchIDs) > 0 && !hasWildcard {
			return nil, tenant.ErrCrossBranchAccess
		}
		branchFilter = ""
	}
	return s.repo.ListTransfers(ctx, sc.TenantID, branchFilter, cleanStatus)
}

func (s *Service) emitAudit(ctx context.Context, action, entityType, entityID, txnID string, before, after any) {
	if s.audit == nil {
		return
	}
	if evt, err := audit.BuildEvent(ctx, action, entityType, entityID, txnID, before, after); err == nil {
		_ = s.audit.Publish(ctx, evt)
	}
}

func (s *Service) emitOutbox(ctx context.Context, topic, eventType, aggID, txnID string, payload any) {
	if s.outbox == nil {
		return
	}
	if evt, err := outbox.NewEvent(ctx, topic, eventType, aggID, txnID, payload); err == nil {
		_ = s.outbox.Append(ctx, evt)
	}
}
