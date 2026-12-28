package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/khata-erp/backend/services/sales-service/internal/application"
	"github.com/khata-erp/backend/services/sales-service/internal/domain"
)

type Repo struct {
	mu        sync.RWMutex
	invoices  map[string]map[string]domain.Invoice
	byTxn     map[string]map[string]string
	sagas     map[string]map[string]domain.SaleSaga
	returns   map[string][]domain.SalesReturn
	shifts    map[string]map[string]domain.CashShift
	conflicts map[string]map[string]domain.OfflineConflict
	orders    map[string]map[string]domain.CustomerOrder
}

func NewRepo() *Repo {
	return &Repo{
		invoices:  make(map[string]map[string]domain.Invoice),
		byTxn:     make(map[string]map[string]string),
		sagas:     make(map[string]map[string]domain.SaleSaga),
		returns:   make(map[string][]domain.SalesReturn),
		shifts:    make(map[string]map[string]domain.CashShift),
		conflicts: make(map[string]map[string]domain.OfflineConflict),
		orders:    make(map[string]map[string]domain.CustomerOrder),
	}
}

func (r *Repo) SaveInvoice(_ context.Context, inv domain.Invoice) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.invoices[inv.TenantID] == nil {
		r.invoices[inv.TenantID] = make(map[string]domain.Invoice)
		r.byTxn[inv.TenantID] = make(map[string]string)
	}
	r.invoices[inv.TenantID][inv.InvoiceID] = inv
	r.byTxn[inv.TenantID][inv.TxnID] = inv.InvoiceID
	return nil
}

func (r *Repo) GetInvoice(_ context.Context, tenantID, invoiceID string) (domain.Invoice, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inv, ok := r.invoices[tenantID][invoiceID]
	if !ok {
		return domain.Invoice{}, application.ErrInvoiceNotFound
	}
	return inv, nil
}

func (r *Repo) GetInvoiceByTxn(_ context.Context, tenantID, txnID string) (domain.Invoice, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id, ok := r.byTxn[tenantID][txnID]
	if !ok {
		return domain.Invoice{}, application.ErrInvoiceNotFound
	}
	return r.invoices[tenantID][id], nil
}

func (r *Repo) ListInvoices(_ context.Context, tenantID, businessDate string) ([]domain.Invoice, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.Invoice
	for _, inv := range r.invoices[tenantID] {
		if businessDate == "" || inv.BusinessDate == businessDate {
			out = append(out, inv)
		}
	}
	return out, nil
}

func (r *Repo) SaveSaga(_ context.Context, saga domain.SaleSaga) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sagas[saga.TenantID] == nil {
		r.sagas[saga.TenantID] = make(map[string]domain.SaleSaga)
	}
	r.sagas[saga.TenantID][saga.TxnID] = saga
	return nil
}

func (r *Repo) ListStuckSagas(_ context.Context, olderThan time.Time) ([]domain.SaleSaga, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.SaleSaga
	for _, byTenant := range r.sagas {
		for _, sg := range byTenant {
			if (sg.State == domain.SagaStockReserved || sg.State == domain.SagaKhataPosted || sg.State == domain.SagaCompensating) && sg.UpdatedAt.Before(olderThan) {
				out = append(out, sg)
			}
		}
	}
	return out, nil
}

func (r *Repo) SaveReturn(_ context.Context, ret domain.SalesReturn) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.returns[ret.TenantID] = append(r.returns[ret.TenantID], ret)
	return nil
}

func (r *Repo) SaveShift(_ context.Context, shift domain.CashShift) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.shifts[shift.TenantID] == nil {
		r.shifts[shift.TenantID] = make(map[string]domain.CashShift)
	}
	r.shifts[shift.TenantID][shift.ShiftID] = shift
	return nil
}

func (r *Repo) GetShift(_ context.Context, tenantID, shiftID string) (domain.CashShift, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	sh, ok := r.shifts[tenantID][shiftID]
	if !ok {
		return domain.CashShift{}, application.ErrShiftNotFound
	}
	return sh, nil
}

func (r *Repo) GetOpenShift(_ context.Context, tenantID, branchID, cashierID string) (domain.CashShift, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, sh := range r.shifts[tenantID] {
		if sh.Status == "OPEN" && sh.BranchID == branchID && sh.CashierID == cashierID {
			return sh, nil
		}
	}
	return domain.CashShift{}, application.ErrShiftNotFound
}

func (r *Repo) ListShifts(_ context.Context, tenantID, branchID, cashierID, status string) ([]domain.CashShift, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.CashShift, 0)
	for _, sh := range r.shifts[tenantID] {
		if branchID != "" && sh.BranchID != branchID {
			continue
		}
		if cashierID != "" && sh.CashierID != cashierID {
			continue
		}
		if status != "" && sh.Status != status {
			continue
		}
		out = append(out, sh)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].OpenedAt.After(out[j].OpenedAt)
	})
	return out, nil
}

func (r *Repo) SaveConflict(_ context.Context, c domain.OfflineConflict) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.conflicts[c.TenantID] == nil {
		r.conflicts[c.TenantID] = make(map[string]domain.OfflineConflict)
	}
	r.conflicts[c.TenantID][c.ConflictID] = c
	return nil
}

func (r *Repo) GetConflict(_ context.Context, tenantID, conflictID string) (domain.OfflineConflict, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.conflicts[tenantID][conflictID]
	if !ok {
		return domain.OfflineConflict{}, application.ErrConflictNotFound
	}
	return c, nil
}

func (r *Repo) ListConflicts(_ context.Context, tenantID string) ([]domain.OfflineConflict, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m := r.conflicts[tenantID]
	out := make([]domain.OfflineConflict, 0, len(m))
	for _, c := range m {
		out = append(out, c)
	}
	return out, nil
}

func (r *Repo) SaveOrder(_ context.Context, order domain.CustomerOrder) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.orders[order.TenantID] == nil {
		r.orders[order.TenantID] = make(map[string]domain.CustomerOrder)
	}
	r.orders[order.TenantID][order.OrderID] = order
	return nil
}

func (r *Repo) GetOrder(_ context.Context, tenantID, orderID string) (domain.CustomerOrder, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ord, ok := r.orders[tenantID][orderID]
	if !ok {
		return domain.CustomerOrder{}, application.ErrOrderNotFound
	}
	return ord, nil
}

func (r *Repo) GetOrderByID(_ context.Context, orderID string) (domain.CustomerOrder, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, byOrd := range r.orders {
		if ord, ok := byOrd[orderID]; ok {
			return ord, nil
		}
	}
	return domain.CustomerOrder{}, application.ErrOrderNotFound
}

func (r *Repo) ListOrdersByTenant(_ context.Context, tenantID string) ([]domain.CustomerOrder, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m := r.orders[tenantID]
	out := make([]domain.CustomerOrder, 0, len(m))
	for _, o := range m {
		out = append(out, o)
	}
	return out, nil
}

func (r *Repo) ListOrdersByCustomer(_ context.Context, customerUserID string) ([]domain.CustomerOrder, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.CustomerOrder
	for _, byOrd := range r.orders {
		for _, o := range byOrd {
			if o.CustomerUserID == customerUserID {
				out = append(out, o)
			}
		}
	}
	return out, nil
}
