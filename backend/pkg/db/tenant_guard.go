package db

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/tenant"
)

var (
	ErrUnscopedQuery     = errors.New("database query refused: missing tenant_id scope")
	ErrCrossBranchAccess = errors.New("database query refused: unauthorized branch_id scope")
)

// AtlasPSCConfig defines the MongoDB Atlas connection over GCP Private Service Connect
// and optional MongoDB CSFLE (Client-Side Field Level Encryption) configuration.
type AtlasPSCConfig struct {
	URI                     string
	DatabaseName            string
	MaxPoolSize             uint64
	ConnectTimeoutS         int
	UseCMEK                 bool
	CSFLEEnabled            bool
	CSFLEKeyVaultNamespace  string
	CSFLEKMSProvider        string // gcp | local
	CSFLEMasterKeyB64       string
	CSFLECryptSharedLibPath string
}

// ScopedFilter wraps a query map and guarantees tenant_id (and optional branch_id) is always present,
// preventing accidental cross-tenant or cross-branch reads or mutations across shared collections.
type ScopedFilter struct {
	TenantID string
	BranchID string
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

// NewBranchScopedFilter enforces both tenant_id and authorized branch_id isolation.
func NewBranchScopedFilter(ctx context.Context, branchID string, criteria map[string]any) (ScopedFilter, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return ScopedFilter{}, ErrUnscopedQuery
	}
	targetBranch := branchID
	if targetBranch == "" {
		targetBranch = sc.BranchID
	}
	if !sc.HasBranchAccess(targetBranch) {
		return ScopedFilter{}, ErrCrossBranchAccess
	}
	merged := make(map[string]any, len(criteria)+2)
	for k, v := range criteria {
		merged[k] = v
	}
	merged["tenant_id"] = sc.TenantID
	merged["branch_id"] = targetBranch
	return ScopedFilter{
		TenantID: sc.TenantID,
		BranchID: targetBranch,
		Criteria: merged,
	}, nil
}

// SequenceGenerator issues tenant-scoped monotonic document numbers (INV/26-27/000001).
type SequenceGenerator interface {
	NextDocNumber(ctx context.Context, tenantID, docType, fiscalYear string) (string, error)
}

// MemorySequenceGenerator provides concurrency-safe monotonic sequence numbers for local dev & tests.
type MemorySequenceGenerator struct {
	mu       sync.Mutex
	counters map[string]int64
}

func NewMemorySequenceGenerator() *MemorySequenceGenerator {
	return &MemorySequenceGenerator{counters: make(map[string]int64)}
}

func (g *MemorySequenceGenerator) NextDocNumber(_ context.Context, tenantID, docType, fiscalYear string) (string, error) {
	if tenantID == "" || docType == "" {
		return "", ErrUnscopedQuery
	}
	if fiscalYear == "" {
		fiscalYear = FiscalYearIndia(time.Now().UTC())
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	key := tenantID + ":" + docType + ":" + fiscalYear
	g.counters[key]++
	return fmt.Sprintf("%s/%s/%06d", docType, fiscalYear, g.counters[key]), nil
}

// FiscalYearIndia returns the Indian financial year suffix (April 1 - March 31), e.g. "26-27".
func FiscalYearIndia(t time.Time) string {
	loc := time.FixedZone("IST", 5*3600+30*60)
	ist := t.In(loc)
	year := ist.Year()
	if ist.Month() < time.April {
		year--
	}
	return fmt.Sprintf("%02d-%02d", year%100, (year+1)%100)
}

// TxRunner abstracts MongoDB ACID transactions for Hexagonal application services.
type TxRunner interface {
	WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// NoopTxRunner executes the callback directly for in-memory repositories.
type NoopTxRunner struct{}

func (NoopTxRunner) WithTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}
