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
}

func NewRepo() *Repo {
	return &Repo{
		expenses:  make(map[string][]domain.Expense),
		snapshots: make(map[string]domain.DailyEODSnapshot),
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
