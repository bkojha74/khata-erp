package memory

import (
	"context"
	"sync"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/services/audit-service/internal/application"
)

type Repo struct {
	mu       sync.RWMutex
	byTenant map[string][]audit.Event
}

func NewRepo() *Repo {
	return &Repo{byTenant: make(map[string][]audit.Event)}
}

func (r *Repo) Append(_ context.Context, evt audit.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byTenant[evt.TenantID] = append(r.byTenant[evt.TenantID], evt)
	return nil
}

func (r *Repo) LastHash(_ context.Context, tenantID string) (string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	list := r.byTenant[tenantID]
	if len(list) == 0 {
		return "", nil
	}
	return list[len(list)-1].IntegrityHash, nil
}

func (r *Repo) Query(_ context.Context, filter application.AuditFilter) ([]audit.Event, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	src := r.byTenant[filter.TenantID]
	var out []audit.Event
	for _, e := range src {
		if filter.EntityType != "" && e.EntityType != filter.EntityType {
			continue
		}
		if filter.TxnID != "" && e.TxnID != filter.TxnID {
			continue
		}
		out = append(out, e)
		if filter.Limit > 0 && len(out) >= filter.Limit {
			break
		}
	}
	return out, nil
}
