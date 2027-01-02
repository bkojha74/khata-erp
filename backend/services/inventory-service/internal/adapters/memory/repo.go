package memory

import (
	"context"
	"sync"
	"time"

	"github.com/khata-erp/backend/services/inventory-service/internal/application"
	"github.com/khata-erp/backend/services/inventory-service/internal/domain"
)

type Repo struct {
	mu           sync.RWMutex
	items        map[string]map[string]domain.Item
	movements    map[string][]domain.StockMovement
	reservations map[string]map[string]domain.StockReservation
	suppliers    map[string]map[string]domain.Supplier
	bills        map[string][]domain.PurchaseBill
	transfers    map[string]map[string]domain.StockTransfer
}

func NewRepo() *Repo {
	return &Repo{
		items:        make(map[string]map[string]domain.Item),
		movements:    make(map[string][]domain.StockMovement),
		reservations: make(map[string]map[string]domain.StockReservation),
		suppliers:    make(map[string]map[string]domain.Supplier),
		bills:        make(map[string][]domain.PurchaseBill),
		transfers:    make(map[string]map[string]domain.StockTransfer),
	}
}

func (r *Repo) SaveItem(_ context.Context, item domain.Item) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.items[item.TenantID] == nil {
		r.items[item.TenantID] = make(map[string]domain.Item)
	}
	r.items[item.TenantID][item.ItemID] = item
	return nil
}

func (r *Repo) GetItem(_ context.Context, tenantID, itemID string) (domain.Item, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	it, ok := r.items[tenantID][itemID]
	if !ok {
		return domain.Item{}, application.ErrItemNotFound
	}
	return it, nil
}

func (r *Repo) ListItems(_ context.Context, tenantID, branchID string) ([]domain.Item, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m := r.items[tenantID]
	out := make([]domain.Item, 0, len(m))
	for _, it := range m {
		if branchID != "" && branchID != "default" && it.BranchID != branchID {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

func (r *Repo) AppendMovement(_ context.Context, mov domain.StockMovement) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.movements[mov.TenantID] = append(r.movements[mov.TenantID], mov)
	return nil
}

func (r *Repo) ListMovements(_ context.Context, tenantID, branchID, itemID string) ([]domain.StockMovement, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.StockMovement
	for _, m := range r.movements[tenantID] {
		if branchID != "" && branchID != "default" && m.BranchID != branchID {
			continue
		}
		if itemID == "" || m.ItemID == itemID {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *Repo) SaveReservation(_ context.Context, res domain.StockReservation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reservations[res.TenantID] == nil {
		r.reservations[res.TenantID] = make(map[string]domain.StockReservation)
	}
	r.reservations[res.TenantID][res.TxnID] = res
	return nil
}

func (r *Repo) GetReservationByTxn(_ context.Context, tenantID, txnID string) (domain.StockReservation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	res, ok := r.reservations[tenantID][txnID]
	if !ok {
		return domain.StockReservation{}, application.ErrReservationNotFound
	}
	return res, nil
}

func (r *Repo) SaveSupplier(_ context.Context, s domain.Supplier) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.suppliers[s.TenantID] == nil {
		r.suppliers[s.TenantID] = make(map[string]domain.Supplier)
	}
	r.suppliers[s.TenantID][s.SupplierID] = s
	return nil
}

func (r *Repo) GetSupplier(_ context.Context, tenantID, supplierID string) (domain.Supplier, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.suppliers[tenantID][supplierID]
	if !ok {
		return domain.Supplier{}, application.ErrSupplierNotFound
	}
	return s, nil
}

func (r *Repo) ListSuppliers(_ context.Context, tenantID string) ([]domain.Supplier, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m := r.suppliers[tenantID]
	out := make([]domain.Supplier, 0, len(m))
	for _, s := range m {
		out = append(out, s)
	}
	return out, nil
}

func (r *Repo) SavePurchaseBill(_ context.Context, bill domain.PurchaseBill) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bills[bill.TenantID] = append(r.bills[bill.TenantID], bill)
	return nil
}

func (r *Repo) ListPurchaseBills(_ context.Context, tenantID, branchID, businessDate string) ([]domain.PurchaseBill, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.PurchaseBill
	for _, b := range r.bills[tenantID] {
		if branchID != "" && branchID != "default" && b.BranchID != branchID {
			continue
		}
		if businessDate == "" || b.BusinessDate == businessDate {
			out = append(out, b)
		}
	}
	return out, nil
}

func (r *Repo) ListExpiredReservations(_ context.Context, before time.Time) ([]domain.StockReservation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.StockReservation
	for _, byTxn := range r.reservations {
		for _, res := range byTxn {
			if res.Status == domain.ResReserved && res.ExpiresAt.Before(before) {
				out = append(out, res)
			}
		}
	}
	return out, nil
}

func (r *Repo) SaveTransfer(_ context.Context, tr domain.StockTransfer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.transfers[tr.TenantID] == nil {
		r.transfers[tr.TenantID] = make(map[string]domain.StockTransfer)
	}
	r.transfers[tr.TenantID][tr.TransferID] = tr
	return nil
}

func (r *Repo) GetTransfer(_ context.Context, tenantID, transferID string) (domain.StockTransfer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	tr, ok := r.transfers[tenantID][transferID]
	if !ok {
		return domain.StockTransfer{}, application.ErrTransferNotFound
	}
	return tr, nil
}

func (r *Repo) ListTransfers(_ context.Context, tenantID, branchID, status string) ([]domain.StockTransfer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m := r.transfers[tenantID]
	out := make([]domain.StockTransfer, 0, len(m))
	for _, tr := range m {
		if branchID != "" && branchID != "default" && tr.FromBranchID != branchID && tr.ToBranchID != branchID {
			continue
		}
		if status != "" && string(tr.Status) != status {
			continue
		}
		out = append(out, tr)
	}
	return out, nil
}
