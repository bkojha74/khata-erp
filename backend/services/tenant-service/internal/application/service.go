package application

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/tenant-service/internal/domain"
)

var (
	ErrOnlySoftwareManager = errors.New("only software manager can onboard tenants")
	ErrTenantNotFound      = errors.New("tenant not found")
	slugRe                 = regexp.MustCompile(`[^a-z0-9]+`)
)

type Repository interface {
	Create(ctx context.Context, t domain.Tenant) error
	GetByID(ctx context.Context, tenantID string) (domain.Tenant, error)
	UpdateBranding(ctx context.Context, tenantID string, b domain.Branding) (domain.Tenant, error)
}

type MemoryRepo struct {
	mu      sync.RWMutex
	byID    map[string]domain.Tenant
	byCode  map[string]string
}

func NewMemoryRepo() *MemoryRepo {
	return &MemoryRepo{
		byID:   make(map[string]domain.Tenant),
		byCode: make(map[string]string),
	}
}

func (r *MemoryRepo) Create(_ context.Context, t domain.Tenant) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byCode[t.TenantCode]; exists {
		return fmt.Errorf("duplicate tenant_code: %s", t.TenantCode)
	}
	r.byID[t.TenantID] = t
	r.byCode[t.TenantCode] = t.TenantID
	return nil
}

func (r *MemoryRepo) GetByID(_ context.Context, tenantID string) (domain.Tenant, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.byID[tenantID]
	if !ok {
		return domain.Tenant{}, ErrTenantNotFound
	}
	return t, nil
}

func (r *MemoryRepo) UpdateBranding(_ context.Context, tenantID string, b domain.Branding) (domain.Tenant, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.byID[tenantID]
	if !ok {
		return domain.Tenant{}, ErrTenantNotFound
	}
	t.Branding = b
	t.UpdatedAt = time.Now().UTC()
	r.byID[tenantID] = t
	return t, nil
}

type OnboardInput struct {
	PlatformRole string
	CompanyName  string
	StateCode    string
	GSTIN        string
}

type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// OnboardClient provisions a new tenant workspace. Multiple clients can share
// the exact same CompanyName because each gets a unique ULID TenantID & TenantCode.
func (s *Service) OnboardClient(ctx context.Context, in OnboardInput) (domain.Tenant, error) {
	if in.PlatformRole != "SOFTWARE_MANAGER" {
		return domain.Tenant{}, ErrOnlySoftwareManager
	}
	id := ulid.New()
	slug := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(in.CompanyName), "-"), "-")
	if slug == "" {
		slug = "client"
	}
	code := fmt.Sprintf("%s-%s", slug, strings.ToLower(id[len(id)-6:]))
	now := time.Now().UTC()

	t := domain.Tenant{
		TenantID:    id,
		TenantCode:  code,
		CompanyName: in.CompanyName,
		Status:      domain.StatusActive,
		TaxProfile: domain.TaxProfile{
			GSTIN:      in.GSTIN,
			LegalName:  in.CompanyName,
			StateCode:  in.StateCode,
			GSTEnabled: true,
		},
		Branding: domain.Branding{
			PrimaryHex:   "#0F766E",
			SecondaryHex: "#1E293B",
			AccentHex:    "#F59E0B",
		},
		CurrencyCode:  "INR",
		Timezone:      "Asia/Kolkata",
		CostingMethod: "WAC",
		SchemaVersion: 1,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.repo.Create(ctx, t); err != nil {
		return domain.Tenant{}, err
	}
	return t, nil
}

func (s *Service) Rebrand(ctx context.Context, tenantID string, b domain.Branding) (domain.Tenant, error) {
	return s.repo.UpdateBranding(ctx, tenantID, b)
}
