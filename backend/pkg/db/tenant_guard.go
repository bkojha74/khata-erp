package db

import (
	"context"
	"errors"

	"github.com/khata-erp/backend/pkg/tenant"
)

var ErrUnscopedQuery = errors.New("database query refused: missing tenant_id scope")

// AtlasPSCConfig defines the MongoDB Atlas connection over GCP Private Service Connect.
type AtlasPSCConfig struct {
	URI             string
	DatabaseName    string
	MaxPoolSize     uint64
	ConnectTimeoutS int
	UseCMEK         bool
}

// ScopedFilter wraps a query map and guarantees tenant_id is always present,
// preventing accidental cross-tenant reads or mutations across shared collections.
type ScopedFilter struct {
	TenantID string
	Criteria map[string]any
}

// NewScopedFilter extracts tenant_id from verified SecurityContext and merges criteria.
func NewScopedFilter(ctx context.Context, criteria map[string]any) (ScopedFilter, error) {
	tenantID, err := tenant.MustTenantID(ctx)
	if err != nil {
		return ScopedFilter{}, ErrUnscopedQuery
	}
	merged := make(map[string]any, len(criteria)+1)
	for k, v := range criteria {
		merged[k] = v
	}
	merged["tenant_id"] = tenantID
	return ScopedFilter{TenantID: tenantID, Criteria: merged}, nil
}
