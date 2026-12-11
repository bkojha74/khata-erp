package memory

import (
	"context"
	"sync"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/services/audit-service/internal/application"
)

type Repo struct {
	mu            sync.RWMutex
	byTenant      map[string][]audit.Event
	notifications map[string][]application.NotificationReceipt
}

func NewRepo() *Repo {
	return &Repo{
		byTenant:      make(map[string][]audit.Event),
		notifications: make(map[string][]application.NotificationReceipt),
	}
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

func (r *Repo) DistinctTenants(_ context.Context) ([]string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.byTenant))
	for tid := range r.byTenant {
		out = append(out, tid)
	}
	return out, nil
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

func (r *Repo) SaveNotification(_ context.Context, rec application.NotificationReceipt) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notifications[rec.TenantID] = append(r.notifications[rec.TenantID], rec)
	return nil
}

func (r *Repo) ListNotifications(_ context.Context, tenantID, channel string, limit int) ([]application.NotificationReceipt, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	src := r.notifications[tenantID]
	var out []application.NotificationReceipt
	for _, rec := range src {
		if channel != "" && string(rec.Channel) != channel {
			continue
		}
		out = append(out, rec)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}
