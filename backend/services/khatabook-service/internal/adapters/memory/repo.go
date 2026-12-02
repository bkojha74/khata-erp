package memory

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/khata-erp/backend/services/khatabook-service/internal/application"
	"github.com/khata-erp/backend/services/khatabook-service/internal/domain"
)

type Repo struct {
	mu        sync.RWMutex
	customers map[string]map[string]domain.Customer
	byPhone   map[string]map[string]string
	entries   map[string][]domain.KhataEntry
}

func NewRepo() *Repo {
	return &Repo{
		customers: make(map[string]map[string]domain.Customer),
		byPhone:   make(map[string]map[string]string),
		entries:   make(map[string][]domain.KhataEntry),
	}
}

func (r *Repo) SaveCustomer(_ context.Context, c domain.Customer) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.customers[c.TenantID] == nil {
		r.customers[c.TenantID] = make(map[string]domain.Customer)
		r.byPhone[c.TenantID] = make(map[string]string)
	}
	if c.Phone != "" {
		if existingID, ok := r.byPhone[c.TenantID][c.Phone]; ok && existingID != c.CustomerID {
			return errors.New("duplicate customer phone within tenant")
		}
		r.byPhone[c.TenantID][c.Phone] = c.CustomerID
	}
	r.customers[c.TenantID][c.CustomerID] = c
	return nil
}

func (r *Repo) GetCustomer(_ context.Context, tenantID, customerID string) (domain.Customer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.customers[tenantID][customerID]
	if !ok {
		return domain.Customer{}, application.ErrCustomerNotFound
	}
	return c, nil
}

func (r *Repo) ListCustomers(_ context.Context, tenantID, query string) ([]domain.Customer, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	q := strings.ToLower(strings.TrimSpace(query))
	var out []domain.Customer
	for _, c := range r.customers[tenantID] {
		if q == "" || strings.Contains(strings.ToLower(c.Name), q) || strings.Contains(c.Phone, q) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r *Repo) AppendEntry(_ context.Context, e domain.KhataEntry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries[e.TenantID] = append(r.entries[e.TenantID], e)
	return nil
}

func (r *Repo) GetEntry(_ context.Context, tenantID, entryID string) (domain.KhataEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, e := range r.entries[tenantID] {
		if e.EntryID == entryID {
			return e, nil
		}
	}
	return domain.KhataEntry{}, application.ErrEntryNotFound
}

func (r *Repo) FindEntryByTxn(_ context.Context, tenantID, txnID string, src domain.SourceType) (domain.KhataEntry, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, e := range r.entries[tenantID] {
		if e.TxnID == txnID && (src == "" || e.SourceType == src) {
			return e, true, nil
		}
	}
	return domain.KhataEntry{}, false, nil
}

func (r *Repo) ListEntriesByCustomer(_ context.Context, tenantID, customerID string) ([]domain.KhataEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.KhataEntry
	for _, e := range r.entries[tenantID] {
		if e.CustomerID == customerID {
			out = append(out, e)
		}
	}
	return out, nil
}
