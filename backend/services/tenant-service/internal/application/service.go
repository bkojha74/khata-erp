package application

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/tenant-service/internal/domain"
)

var (
	ErrOnlySoftwareManager = errors.New("only software manager can onboard or manage tenant lifecycle")
	ErrTenantNotFound      = errors.New("tenant not found")
	ErrInvalidStatus       = errors.New("invalid tenant status transition")
	ErrQuotaExceeded       = errors.New("tenant subscription quota exceeded")
	slugRe                 = regexp.MustCompile(`[^a-z0-9]+`)
)

type Repository interface {
	Create(ctx context.Context, t domain.Tenant) error
	GetByID(ctx context.Context, tenantID string) (domain.Tenant, error)
	GetByCodeOrDomain(ctx context.Context, code, domainHost string) (domain.Tenant, error)
	ListAll(ctx context.Context) ([]domain.Tenant, error)
	Update(ctx context.Context, t domain.Tenant) error
	CreateBranch(ctx context.Context, b domain.Branch) error
	ListBranches(ctx context.Context, tenantID string) ([]domain.Branch, error)
}

type MemoryRepo struct {
	mu       sync.RWMutex
	byID     map[string]domain.Tenant
	byCode   map[string]string
	byDomain map[string]string
	branches map[string][]domain.Branch
}

func NewMemoryRepo() *MemoryRepo {
	return &MemoryRepo{
		byID:     make(map[string]domain.Tenant),
		byCode:   make(map[string]string),
		byDomain: make(map[string]string),
		branches: make(map[string][]domain.Branch),
	}
}

func (r *MemoryRepo) Create(_ context.Context, t domain.Tenant) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byCode[t.TenantCode]; exists {
		return fmt.Errorf("duplicate tenant_code: %s", t.TenantCode)
	}
	if t.CustomDomain != "" {
		if _, exists := r.byDomain[strings.ToLower(t.CustomDomain)]; exists {
			return fmt.Errorf("duplicate custom_domain: %s", t.CustomDomain)
		}
		r.byDomain[strings.ToLower(t.CustomDomain)] = t.TenantID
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

func (r *MemoryRepo) GetByCodeOrDomain(_ context.Context, code, domainHost string) (domain.Tenant, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if code != "" {
		if id, ok := r.byCode[strings.ToLower(strings.TrimSpace(code))]; ok {
			return r.byID[id], nil
		}
	}
	if domainHost != "" {
		if id, ok := r.byDomain[strings.ToLower(strings.TrimSpace(domainHost))]; ok {
			return r.byID[id], nil
		}
	}
	return domain.Tenant{}, ErrTenantNotFound
}

func (r *MemoryRepo) ListAll(_ context.Context) ([]domain.Tenant, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.Tenant, 0, len(r.byID))
	for _, t := range r.byID {
		out = append(out, t)
	}
	return out, nil
}

func (r *MemoryRepo) Update(_ context.Context, t domain.Tenant) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byID[t.TenantID]; !ok {
		return ErrTenantNotFound
	}
	r.byID[t.TenantID] = t
	if t.CustomDomain != "" {
		r.byDomain[strings.ToLower(t.CustomDomain)] = t.TenantID
	}
	return nil
}

func (r *MemoryRepo) CreateBranch(_ context.Context, b domain.Branch) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.branches[b.TenantID] = append(r.branches[b.TenantID], b)
	return nil
}

func (r *MemoryRepo) ListBranches(_ context.Context, tenantID string) ([]domain.Branch, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	src := r.branches[tenantID]
	out := make([]domain.Branch, len(src))
	copy(out, src)
	return out, nil
}

type OnboardInput struct {
	PlatformRole string `json:"platform_role,omitempty"`
	CompanyName  string `json:"company_name"`
	CustomDomain string `json:"custom_domain,omitempty"`
	StateCode    string `json:"state_code"`
	GSTIN        string `json:"gstin,omitempty"`
	GSTRegime    string `json:"gst_regime,omitempty"`
	PlanTier     string `json:"plan_tier,omitempty"`
}

type Service struct {
	repo   Repository
	audit  audit.Publisher
	outbox outbox.Store
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func NewServiceWithEvents(repo Repository, aud audit.Publisher, ob outbox.Store) *Service {
	return &Service{repo: repo, audit: aud, outbox: ob}
}

func requireSoftwareManager(ctx context.Context, fallbackRole string) error {
	if sc, err := tenant.FromContext(ctx); err == nil {
		if sc.PlatformRole != "SOFTWARE_MANAGER" {
			return ErrOnlySoftwareManager
		}
		return nil
	}
	if fallbackRole != "SOFTWARE_MANAGER" {
		return ErrOnlySoftwareManager
	}
	return nil
}

// OnboardClient provisions a new tenant workspace. Multiple clients can share
// the exact same CompanyName because each gets a unique ULID TenantID & TenantCode.
func (s *Service) OnboardClient(ctx context.Context, in OnboardInput) (domain.Tenant, error) {
	if err := requireSoftwareManager(ctx, in.PlatformRole); err != nil {
		return domain.Tenant{}, err
	}
	id := ulid.New()
	branchID := ulid.New()
	slug := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(in.CompanyName), "-"), "-")
	if slug == "" {
		slug = "client"
	}
	code := fmt.Sprintf("%s-%s", slug, strings.ToLower(id[len(id)-6:]))
	now := time.Now().UTC()

	regime := in.GSTRegime
	if regime == "" {
		regime = "REGULAR"
	}
	tier := in.PlanTier
	if tier == "" {
		tier = "STANDARD"
	}

	t := domain.Tenant{
		TenantID:        id,
		TenantCode:      code,
		CustomDomain:    in.CustomDomain,
		CompanyName:     in.CompanyName,
		DefaultBranchID: branchID,
		Status:          domain.StatusActive,
		TaxProfile: domain.TaxProfile{
			GSTRegime:          regime,
			GSTIN:              in.GSTIN,
			LegalName:          in.CompanyName,
			StateCode:          in.StateCode,
			GSTEnabled:         regime == "REGULAR",
			TaxInclusiveRetail: true,
			EnableRoundOff:     true,
		},
		Branding: domain.Branding{
			PrimaryHex:   "#0F766E",
			SecondaryHex: "#1E293B",
			AccentHex:    "#F59E0B",
		},
		Settings: domain.Settings{
			NegativeStockPolicy:   "WARN",
			SplitRefundPrecedence: "KHATA_FIRST",
			EODCutoffHour:         23,
		},
		Plan: domain.PlanQuota{
			Tier:        tier,
			MaxUsers:    25,
			MaxSKUs:     5000,
			MaxBranches: 1,
			StorageMB:   5120,
			Features:    []string{"pos", "khatabook", "inventory", "eod_reports", "offline_mobile"},
		},
		CurrencyCode:  "INR",
		Timezone:      "Asia/Kolkata",
		CostingMethod: "WAC",
		SchemaVersion: 2,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.repo.Create(ctx, t); err != nil {
		return domain.Tenant{}, err
	}
	_ = s.repo.CreateBranch(ctx, domain.Branch{
		BranchID:  branchID,
		TenantID:  t.TenantID,
		Name:      "Main Branch",
		Code:      "MAIN",
		StateCode: in.StateCode,
		IsDefault: true,
		CreatedAt: now,
	})
	s.emitAuditAndOutbox(ctx, t.TenantID, "TENANT_ONBOARDED", t.TenantID, nil, t)
	return t, nil
}

func (s *Service) GetByID(ctx context.Context, tenantID string) (domain.Tenant, error) {
	return s.repo.GetByID(ctx, tenantID)
}

func (s *Service) Resolve(ctx context.Context, code, domainHost string) (domain.Tenant, error) {
	return s.repo.GetByCodeOrDomain(ctx, code, domainHost)
}

func (s *Service) ListAll(ctx context.Context) ([]domain.Tenant, error) {
	if err := requireSoftwareManager(ctx, ""); err != nil {
		return nil, err
	}
	return s.repo.ListAll(ctx)
}

func (s *Service) Rebrand(ctx context.Context, tenantID string, b domain.Branding) (domain.Tenant, error) {
	t, err := s.repo.GetByID(ctx, tenantID)
	if err != nil {
		return domain.Tenant{}, err
	}
	before := t.Branding
	t.Branding = b
	t.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, t); err != nil {
		return domain.Tenant{}, err
	}
	s.emitAuditAndOutbox(ctx, tenantID, "TENANT_REBRANDED", tenantID, before, b)
	return t, nil
}

func (s *Service) UpdateSettings(ctx context.Context, tenantID string, tp domain.TaxProfile, st domain.Settings) (domain.Tenant, error) {
	t, err := s.repo.GetByID(ctx, tenantID)
	if err != nil {
		return domain.Tenant{}, err
	}
	before := map[string]any{"tax_profile": t.TaxProfile, "settings": t.Settings}
	t.TaxProfile = tp
	t.Settings = st
	t.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, t); err != nil {
		return domain.Tenant{}, err
	}
	s.emitAuditAndOutbox(ctx, tenantID, "TENANT_SETTINGS_UPDATED", tenantID, before, map[string]any{"tax_profile": tp, "settings": st})
	return t, nil
}

func (s *Service) UpdateStatus(ctx context.Context, tenantID string, status domain.TenantStatus) (domain.Tenant, error) {
	if err := requireSoftwareManager(ctx, ""); err != nil {
		return domain.Tenant{}, err
	}
	switch status {
	case domain.StatusActive, domain.StatusSuspended, domain.StatusArchived:
	default:
		return domain.Tenant{}, ErrInvalidStatus
	}
	t, err := s.repo.GetByID(ctx, tenantID)
	if err != nil {
		return domain.Tenant{}, err
	}
	prev := t.Status
	t.Status = status
	t.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, t); err != nil {
		return domain.Tenant{}, err
	}
	s.emitAuditAndOutbox(ctx, tenantID, "TENANT_STATUS_CHANGED", tenantID, prev, status)
	return t, nil
}

func (s *Service) CheckQuota(ctx context.Context, tenantID, resource string, currentCount int) error {
	t, err := s.repo.GetByID(ctx, tenantID)
	if err != nil {
		return err
	}
	switch resource {
	case "users":
		if t.Plan.MaxUsers > 0 && currentCount >= t.Plan.MaxUsers {
			return fmt.Errorf("%w: max_users=%d", ErrQuotaExceeded, t.Plan.MaxUsers)
		}
	case "skus":
		if t.Plan.MaxSKUs > 0 && currentCount >= t.Plan.MaxSKUs {
			return fmt.Errorf("%w: max_skus=%d", ErrQuotaExceeded, t.Plan.MaxSKUs)
		}
	case "branches":
		if t.Plan.MaxBranches > 0 && currentCount >= t.Plan.MaxBranches {
			return fmt.Errorf("%w: max_branches=%d", ErrQuotaExceeded, t.Plan.MaxBranches)
		}
	}
	return nil
}

type CreateBranchInput struct {
	Name      string `json:"name"`
	Code      string `json:"code"`
	StateCode string `json:"state_code"`
	Address   string `json:"address,omitempty"`
}

func (s *Service) CreateBranch(ctx context.Context, tenantID string, in CreateBranchInput) (domain.Branch, error) {
	existing, err := s.repo.ListBranches(ctx, tenantID)
	if err != nil {
		return domain.Branch{}, err
	}
	if err := s.CheckQuota(ctx, tenantID, "branches", len(existing)); err != nil {
		return domain.Branch{}, err
	}
	b := domain.Branch{
		BranchID:  ulid.New(),
		TenantID:  tenantID,
		Name:      in.Name,
		Code:      strings.ToUpper(strings.TrimSpace(in.Code)),
		StateCode: in.StateCode,
		IsDefault: len(existing) == 0,
		Address:   in.Address,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.repo.CreateBranch(ctx, b); err != nil {
		return domain.Branch{}, err
	}
	s.emitAuditAndOutbox(ctx, tenantID, "BRANCH_CREATED", b.BranchID, nil, b)
	return b, nil
}

func (s *Service) ListBranches(ctx context.Context, tenantID string) ([]domain.Branch, error) {
	return s.repo.ListBranches(ctx, tenantID)
}

func (s *Service) emitAuditAndOutbox(ctx context.Context, tenantID, action, entityID string, before, after any) {
	if s.audit != nil {
		if _, err := tenant.FromContext(ctx); err != nil {
			ctx = tenant.WithContext(ctx, tenant.SecurityContext{TenantID: tenantID, ActorID: "system", RoleName: "SYSTEM"})
		}
		if evt, err := audit.BuildEvent(ctx, action, "tenant", entityID, entityID, before, after); err == nil {
			_ = s.audit.Publish(ctx, evt)
		}
	}
	if s.outbox != nil {
		if _, err := tenant.FromContext(ctx); err != nil {
			ctx = tenant.WithContext(ctx, tenant.SecurityContext{TenantID: tenantID, ActorID: "system"})
		}
		if obEvt, err := outbox.NewEvent(ctx, "tenant.lifecycle", action, entityID, entityID, after); err == nil {
			_ = s.outbox.Append(ctx, obEvt)
		}
	}
}
