package memory

import (
	"context"
	"sync"

	"github.com/khata-erp/backend/services/reporting-service/internal/application"
	"github.com/khata-erp/backend/services/reporting-service/internal/domain"
)

type Repo struct {
	mu        sync.RWMutex
	expenses  map[string][]domain.Expense
	snapshots map[string]domain.DailyEODSnapshot
	sales     map[string]map[string]domain.ProjectedSale
}

func NewRepo() *Repo {
	return &Repo{
		expenses:  make(map[string][]domain.Expense),
		snapshots: make(map[string]domain.DailyEODSnapshot),
		sales:     make(map[string]map[string]domain.ProjectedSale),
	}
}

func (r *Repo) SaveExpense(_ context.Context, exp domain.Expense) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expenses[exp.TenantID] = append(r.expenses[exp.TenantID], exp)
	return nil
}

func (r *Repo) ListExpenses(_ context.Context, tenantID, businessDate string) ([]domain.Expense, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.Expense
	for _, e := range r.expenses[tenantID] {
		if businessDate == "" || e.BusinessDate == businessDate {
			out = append(out, e)
		}
	}
	return out, nil
}

func (r *Repo) SaveEODSnapshot(_ context.Context, snap domain.DailyEODSnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := snap.TenantID + ":" + snap.BranchID + ":" + snap.BusinessDate
	if _, exists := r.snapshots[key]; exists {
		return application.ErrDayAlreadyClosed
	}
	r.snapshots[key] = snap
	return nil
}

func (r *Repo) GetEODSnapshot(_ context.Context, tenantID, branchID, businessDate string) (domain.DailyEODSnapshot, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	snap, ok := r.snapshots[tenantID+":"+branchID+":"+businessDate]
	if !ok {
		return domain.DailyEODSnapshot{}, application.ErrSnapshotNotFound
	}
	return snap, nil
}

func (r *Repo) SaveProjectedSale(_ context.Context, sale domain.ProjectedSale) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.sales[sale.TenantID]; !ok {
		r.sales[sale.TenantID] = make(map[string]domain.ProjectedSale)
	}
	r.sales[sale.TenantID][sale.InvoiceID] = sale
	return nil
}

func (r *Repo) ListProjectedSales(_ context.Context, tenantID, businessDate string) ([]domain.ProjectedSale, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.ProjectedSale
	for _, sale := range r.sales[tenantID] {
		if businessDate == "" || sale.BusinessDate == businessDate {
			out = append(out, sale)
		}
	}
	return out, nil
}
