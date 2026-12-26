package application

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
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
	ErrOnlySoftwareManager    = errors.New("only software manager can onboard or manage tenant lifecycle")
	ErrTenantNotFound         = errors.New("tenant not found")
	ErrBranchNotFound         = errors.New("branch not found")
	ErrPlatformConfigNotFound = errors.New("platform config not found")
	ErrInvalidStatus          = errors.New("invalid tenant status transition")
	ErrQuotaExceeded          = errors.New("tenant subscription quota exceeded")
	slugRe                    = regexp.MustCompile(`[^a-z0-9]+`)
)

type PlatformConfigRepository interface {
	GetPlatformConfig(ctx context.Context) (domain.PlatformConfig, error)
	SavePlatformConfig(ctx context.Context, cfg domain.PlatformConfig) error
}

type BranchUpdaterRepository interface {
	GetBranch(ctx context.Context, tenantID, branchID string) (domain.Branch, error)
	UpdateBranch(ctx context.Context, b domain.Branch) error
}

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
	mu             sync.RWMutex
	byID           map[string]domain.Tenant
	byCode         map[string]string
	byDomain       map[string]string
	branches       map[string][]domain.Branch
	platformConfig *domain.PlatformConfig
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

func (r *MemoryRepo) GetBranch(_ context.Context, tenantID, branchID string) (domain.Branch, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, b := range r.branches[tenantID] {
		if b.BranchID == branchID {
			return b, nil
		}
	}
	return domain.Branch{}, ErrBranchNotFound
}

func (r *MemoryRepo) UpdateBranch(_ context.Context, b domain.Branch) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.branches[b.TenantID]
	for i := range list {
		if list[i].BranchID == b.BranchID {
			list[i] = b
			r.branches[b.TenantID] = list
			return nil
		}
	}
	return ErrBranchNotFound
}

func (r *MemoryRepo) GetPlatformConfig(_ context.Context) (domain.PlatformConfig, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.platformConfig == nil {
		return domain.PlatformConfig{}, ErrPlatformConfigNotFound
	}
	return *r.platformConfig, nil
}

func (r *MemoryRepo) SavePlatformConfig(_ context.Context, cfg domain.PlatformConfig) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	copyCfg := cfg
	r.platformConfig = &copyCfg
	return nil
}

type OnboardInput struct {
	PlatformRole string `json:"platform_role,omitempty"`
	CompanyName  string `json:"company_name"`
	CustomDomain string `json:"custom_domain,omitempty"`
	StateCode    string `json:"state_code"`
	PostalCode   string `json:"postal_code,omitempty"`
	ZipCode      string `json:"zip_code,omitempty"`
	City         string `json:"city,omitempty"`
	GSTIN        string `json:"gstin,omitempty"`
	GSTRegime    string `json:"gst_regime,omitempty"`
	PlanTier     string `json:"plan_tier,omitempty"`
	ShopImageURL string `json:"shop_image_url,omitempty"`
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

func DefaultPlatformConfig() domain.PlatformConfig {
	return domain.PlatformConfig{
		ConfigID:                 "global",
		DefaultMaxBranches:       5,
		EnforceGlobalBranchLimit: true,
		Slabs: []domain.PricingSlab{
			{
				Tier:                 "STARTER",
				Label:                "Starter Retail",
				MonthlyRatePaise:     49900,
				AnnualRatePaise:      499900,
				ExtraBranchRatePaise: 19900,
				MaxBranches:          5,
				MaxUsers:             5,
				MaxSKUs:              500,
				StorageMB:            1024,
				Features:             []string{"pos", "khatabook", "inventory"},
			},
			{
				Tier:                 "STANDARD",
				Label:                "Standard Growth",
				MonthlyRatePaise:     99900,
				AnnualRatePaise:      999900,
				ExtraBranchRatePaise: 24900,
				MaxBranches:          5,
				MaxUsers:             25,
				MaxSKUs:              5000,
				StorageMB:            5120,
				Features:             []string{"pos", "khatabook", "inventory", "eod_reports", "offline_mobile"},
			},
			{
				Tier:                 "PRO",
				Label:                "Pro Multi-Outlet",
				MonthlyRatePaise:     249900,
				AnnualRatePaise:      2499900,
				ExtraBranchRatePaise: 39900,
				MaxBranches:          15,
				MaxUsers:             75,
				MaxSKUs:              25000,
				StorageMB:            20480,
				Features:             []string{"pos", "khatabook", "inventory", "eod_reports", "offline_mobile", "multi_branch", "worm_audit"},
			},
			{
				Tier:                 "ENTERPRISE",
				Label:                "Enterprise Chain",
				MonthlyRatePaise:     499900,
				AnnualRatePaise:      4999900,
				ExtraBranchRatePaise: 49900,
				MaxBranches:          50,
				MaxUsers:             250,
				MaxSKUs:              100000,
				StorageMB:            102400,
				Features:             []string{"pos", "khatabook", "inventory", "eod_reports", "offline_mobile", "multi_branch", "worm_audit", "dedicated_support"},
			},
		},
	}
}

func (s *Service) loadEffectivePlatformConfig(ctx context.Context) domain.PlatformConfig {
	def := DefaultPlatformConfig()
	if pr, ok := s.repo.(PlatformConfigRepository); ok {
		if stored, err := pr.GetPlatformConfig(ctx); err == nil {
			if stored.DefaultMaxBranches <= 0 {
				stored.DefaultMaxBranches = def.DefaultMaxBranches
			}
			if len(stored.Slabs) == 0 {
				stored.Slabs = def.Slabs
			}
			return stored
		}
	}
	return def
}

func effectiveBranchLimit(cfg domain.PlatformConfig, t domain.Tenant) int {
	if cfg.EnforceGlobalBranchLimit && cfg.DefaultMaxBranches > 0 {
		return cfg.DefaultMaxBranches
	}
	if t.Plan.MaxBranches > 0 {
		return t.Plan.MaxBranches
	}
	return cfg.DefaultMaxBranches
}

func findSlab(cfg domain.PlatformConfig, tier string) (domain.PricingSlab, bool) {
	want := strings.ToUpper(strings.TrimSpace(tier))
	for _, sl := range cfg.Slabs {
		if strings.ToUpper(sl.Tier) == want {
			return sl, true
		}
	}
	return domain.PricingSlab{}, false
}

func (s *Service) applyPlatformView(ctx context.Context, t domain.Tenant) domain.Tenant {
	cfg := s.loadEffectivePlatformConfig(ctx)
	t.Plan.MaxBranches = effectiveBranchLimit(cfg, t)
	if t.Plan.MonthlyRatePaise == 0 {
		if sl, ok := findSlab(cfg, t.Plan.Tier); ok {
			t.Plan.MonthlyRatePaise = sl.MonthlyRatePaise
			if t.Plan.ExtraBranchRatePaise == 0 {
				t.Plan.ExtraBranchRatePaise = sl.ExtraBranchRatePaise
			}
			if t.Plan.SlabLabel == "" {
				t.Plan.SlabLabel = sl.Label
			}
		}
	}
	return t
}

type UpdatePlatformConfigInput struct {
	DefaultMaxBranches       int                  `json:"default_max_branches"`
	EnforceGlobalBranchLimit *bool                `json:"enforce_global_branch_limit,omitempty"`
	Slabs                    []domain.PricingSlab `json:"slabs,omitempty"`
}

type UpdatePlanInput struct {
	Tier                 string   `json:"tier"`
	SlabLabel            string   `json:"slab_label,omitempty"`
	MonthlyRatePaise     int64    `json:"monthly_rate_paise"`
	AnnualRatePaise      int64    `json:"annual_rate_paise,omitempty"`
	ExtraBranchRatePaise int64    `json:"extra_branch_rate_paise,omitempty"`
	MaxUsers             int      `json:"max_users"`
	MaxSKUs              int      `json:"max_skus"`
	MaxBranches          int      `json:"max_branches"`
	StorageMB            int      `json:"storage_mb,omitempty"`
	Features             []string `json:"features,omitempty"`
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
	tier := strings.ToUpper(strings.TrimSpace(in.PlanTier))
	if tier == "" {
		tier = "STANDARD"
	}
	cfg := s.loadEffectivePlatformConfig(ctx)
	planQuota := domain.PlanQuota{
		Tier:                 tier,
		SlabLabel:            "Standard Growth",
		MonthlyRatePaise:     99900,
		AnnualRatePaise:      999900,
		ExtraBranchRatePaise: 24900,
		MaxUsers:             25,
		MaxSKUs:              5000,
		MaxBranches:          cfg.DefaultMaxBranches,
		StorageMB:            5120,
		Features:             []string{"pos", "khatabook", "inventory", "eod_reports", "offline_mobile"},
	}
	if sl, ok := findSlab(cfg, tier); ok {
		planQuota.SlabLabel = sl.Label
		planQuota.MonthlyRatePaise = sl.MonthlyRatePaise
		planQuota.AnnualRatePaise = sl.AnnualRatePaise
		planQuota.ExtraBranchRatePaise = sl.ExtraBranchRatePaise
		planQuota.MaxUsers = sl.MaxUsers
		planQuota.MaxSKUs = sl.MaxSKUs
		if sl.StorageMB > 0 {
			planQuota.StorageMB = sl.StorageMB
		}
		if len(sl.Features) > 0 {
			planQuota.Features = sl.Features
		}
		if !cfg.EnforceGlobalBranchLimit && sl.MaxBranches > 0 {
			planQuota.MaxBranches = sl.MaxBranches
		}
	}

	postalCode := strings.TrimSpace(in.PostalCode)
	if postalCode == "" {
		postalCode = strings.TrimSpace(in.ZipCode)
	}
	branchAddress := strings.TrimSpace(strings.TrimSpace(in.City) + " " + postalCode)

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
			PostalCode:         postalCode,
			GSTEnabled:         regime == "REGULAR",
			TaxInclusiveRetail: true,
			EnableRoundOff:     true,
		},
		Branding: domain.Branding{
			ShopImageURL: strings.TrimSpace(in.ShopImageURL),
			PrimaryHex:   "#0F766E",
			SecondaryHex: "#1E293B",
			AccentHex:    "#F59E0B",
		},
		Settings: domain.Settings{
			NegativeStockPolicy:   "WARN",
			SplitRefundPrecedence: "KHATA_FIRST",
			EODCutoffHour:         23,
		},
		Plan:          planQuota,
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
		Address:   branchAddress,
		IsDefault: true,
		CreatedAt: now,
	})
	s.emitAuditAndOutbox(ctx, t.TenantID, "TENANT_ONBOARDED", t.TenantID, nil, t)
	return t, nil
}

func (s *Service) GetByID(ctx context.Context, tenantID string) (domain.Tenant, error) {
	t, err := s.repo.GetByID(ctx, tenantID)
	if err != nil {
		return domain.Tenant{}, err
	}
	return s.applyPlatformView(ctx, t), nil
}

func (s *Service) Resolve(ctx context.Context, code, domainHost string) (domain.Tenant, error) {
	t, err := s.repo.GetByCodeOrDomain(ctx, code, domainHost)
	if err != nil {
		return domain.Tenant{}, err
	}
	return s.applyPlatformView(ctx, t), nil
}

func (s *Service) ListAll(ctx context.Context) ([]domain.Tenant, error) {
	if err := requireSoftwareManager(ctx, ""); err != nil {
		return nil, err
	}
	list, err := s.repo.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Tenant, len(list))
	for i, t := range list {
		out[i] = s.applyPlatformView(ctx, t)
	}
	return out, nil
}

func (s *Service) GetPlatformConfig(ctx context.Context) (domain.PlatformConfig, error) {
	if err := requireSoftwareManager(ctx, ""); err != nil {
		return domain.PlatformConfig{}, err
	}
	return s.loadEffectivePlatformConfig(ctx), nil
}

func (s *Service) UpdatePlatformConfig(ctx context.Context, in UpdatePlatformConfigInput) (domain.PlatformConfig, error) {
	if err := requireSoftwareManager(ctx, ""); err != nil {
		return domain.PlatformConfig{}, err
	}
	if in.DefaultMaxBranches < 1 {
		return domain.PlatformConfig{}, errors.New("default_max_branches must be at least 1")
	}
	cur := s.loadEffectivePlatformConfig(ctx)
	enforce := cur.EnforceGlobalBranchLimit
	if in.EnforceGlobalBranchLimit != nil {
		enforce = *in.EnforceGlobalBranchLimit
	}
	slabs := cur.Slabs
	if len(in.Slabs) > 0 {
		slabs = in.Slabs
	}
	actorID := "platform"
	if sc, err := tenant.FromContext(ctx); err == nil && sc.ActorID != "" {
		actorID = sc.ActorID
	}
	next := domain.PlatformConfig{
		ConfigID:                 "global",
		DefaultMaxBranches:       in.DefaultMaxBranches,
		EnforceGlobalBranchLimit: enforce,
		Slabs:                    slabs,
		UpdatedAt:                time.Now().UTC(),
		UpdatedBy:                actorID,
	}
	if pr, ok := s.repo.(PlatformConfigRepository); ok {
		if err := pr.SavePlatformConfig(ctx, next); err != nil {
			return domain.PlatformConfig{}, err
		}
	}
	if enforce {
		allTenants, err := s.repo.ListAll(ctx)
		if err == nil {
			for _, t := range allTenants {
				if t.Plan.MaxBranches != next.DefaultMaxBranches {
					t.Plan.MaxBranches = next.DefaultMaxBranches
					t.UpdatedAt = next.UpdatedAt
					_ = s.repo.Update(ctx, t)
				}
			}
		}
	}
	return next, nil
}

func (s *Service) UpdateTenantPlan(ctx context.Context, tenantID string, in UpdatePlanInput) (domain.Tenant, error) {
	if err := requireSoftwareManager(ctx, ""); err != nil {
		return domain.Tenant{}, err
	}
	t, err := s.repo.GetByID(ctx, tenantID)
	if err != nil {
		return domain.Tenant{}, err
	}
	before := t.Plan
	cfg := s.loadEffectivePlatformConfig(ctx)
	tier := strings.ToUpper(strings.TrimSpace(in.Tier))
	if tier != "" {
		t.Plan.Tier = tier
	}
	if strings.TrimSpace(in.SlabLabel) != "" {
		t.Plan.SlabLabel = strings.TrimSpace(in.SlabLabel)
	} else if sl, ok := findSlab(cfg, t.Plan.Tier); ok && t.Plan.SlabLabel == "" {
		t.Plan.SlabLabel = sl.Label
	}
	if in.MonthlyRatePaise >= 0 {
		t.Plan.MonthlyRatePaise = in.MonthlyRatePaise
	}
	if in.AnnualRatePaise >= 0 {
		t.Plan.AnnualRatePaise = in.AnnualRatePaise
	}
	if in.ExtraBranchRatePaise >= 0 {
		t.Plan.ExtraBranchRatePaise = in.ExtraBranchRatePaise
	}
	if in.MaxUsers > 0 {
		t.Plan.MaxUsers = in.MaxUsers
	}
	if in.MaxSKUs > 0 {
		t.Plan.MaxSKUs = in.MaxSKUs
	}
	if in.MaxBranches > 0 {
		t.Plan.MaxBranches = in.MaxBranches
	}
	if in.StorageMB > 0 {
		t.Plan.StorageMB = in.StorageMB
	}
	if len(in.Features) > 0 {
		t.Plan.Features = in.Features
	}
	t.UpdatedAt = time.Now().UTC()
	if err := s.repo.Update(ctx, t); err != nil {
		return domain.Tenant{}, err
	}
	s.emitAuditAndOutbox(ctx, tenantID, "TENANT_PLAN_UPDATED", tenantID, before, t.Plan)
	return s.applyPlatformView(ctx, t), nil
}

func (s *Service) Rebrand(ctx context.Context, tenantID string, b domain.Branding, companyName ...string) (domain.Tenant, error) {
	t, err := s.repo.GetByID(ctx, tenantID)
	if err != nil {
		return domain.Tenant{}, err
	}
	before := t.Branding
	t.Branding = b
	if len(companyName) > 0 && strings.TrimSpace(companyName[0]) != "" {
		t.CompanyName = strings.TrimSpace(companyName[0])
	}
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
	s.emitAuditAndOutbox(ctx, tenantID, "TENANT_STATUS_CHANGED", tenantID, prev, map[string]any{
		"tenant_id": tenantID,
		"status":    status,
	})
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
		cfg := s.loadEffectivePlatformConfig(ctx)
		maxBr := effectiveBranchLimit(cfg, t)
		if maxBr > 0 && currentCount >= maxBr {
			return fmt.Errorf("%w: max_branches=%d", ErrQuotaExceeded, maxBr)
		}
	}
	return nil
}

type CreateBranchInput struct {
	Name          string `json:"name"`
	Code          string `json:"code"`
	StateCode     string `json:"state_code"`
	Address       string `json:"address,omitempty"`
	ManagerUserID string `json:"manager_user_id,omitempty"`
	ManagerName   string `json:"manager_name,omitempty"`
	ManagerEmail  string `json:"manager_email,omitempty"`
}

type UpdateBranchManagerInput struct {
	ManagerUserID string `json:"manager_user_id"`
	ManagerName   string `json:"manager_name,omitempty"`
	ManagerEmail  string `json:"manager_email,omitempty"`
}

func (s *Service) CreateBranch(ctx context.Context, tenantID string, in CreateBranchInput) (domain.Branch, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.StateCode = strings.TrimSpace(in.StateCode)
	if in.Name == "" {
		return domain.Branch{}, errors.New("branch name is required")
	}
	if in.StateCode == "" {
		in.StateCode = "27"
	}
	existing, err := s.repo.ListBranches(ctx, tenantID)
	if err != nil {
		return domain.Branch{}, err
	}
	if err := s.CheckQuota(ctx, tenantID, "branches", len(existing)); err != nil {
		return domain.Branch{}, err
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	if code == "" {
		slug := strings.ToUpper(strings.Trim(slugRe.ReplaceAllString(strings.ToLower(in.Name), "-"), "-"))
		if slug == "" {
			slug = fmt.Sprintf("BR-%d", len(existing)+1)
		}
		code = slug
	}
	b := domain.Branch{
		BranchID:      ulid.New(),
		TenantID:      tenantID,
		Name:          in.Name,
		Code:          code,
		StateCode:     in.StateCode,
		IsDefault:     len(existing) == 0,
		Address:       strings.TrimSpace(in.Address),
		ManagerUserID: strings.TrimSpace(in.ManagerUserID),
		ManagerName:   strings.TrimSpace(in.ManagerName),
		ManagerEmail:  strings.TrimSpace(in.ManagerEmail),
		CreatedAt:     time.Now().UTC(),
	}
	if err := s.repo.CreateBranch(ctx, b); err != nil {
		return domain.Branch{}, err
	}
	s.emitAuditAndOutbox(ctx, tenantID, "BRANCH_CREATED", b.BranchID, nil, b)
	return b, nil
}

func (s *Service) UpdateBranchManager(ctx context.Context, tenantID, branchID string, in UpdateBranchManagerInput) (domain.Branch, error) {
	bu, ok := s.repo.(BranchUpdaterRepository)
	if !ok {
		return domain.Branch{}, errors.New("branch updates not supported")
	}
	b, err := bu.GetBranch(ctx, tenantID, branchID)
	if err != nil {
		return domain.Branch{}, err
	}
	before := b
	b.ManagerUserID = strings.TrimSpace(in.ManagerUserID)
	b.ManagerName = strings.TrimSpace(in.ManagerName)
	b.ManagerEmail = strings.TrimSpace(in.ManagerEmail)
	if err := bu.UpdateBranch(ctx, b); err != nil {
		return domain.Branch{}, err
	}
	s.emitAuditAndOutbox(ctx, tenantID, "BRANCH_MANAGER_UPDATED", b.BranchID, before, b)
	return b, nil
}

func (s *Service) ListBranches(ctx context.Context, tenantID string) ([]domain.Branch, error) {
	return s.repo.ListBranches(ctx, tenantID)
}

type PublicBranchSummary struct {
	BranchID  string `json:"branch_id"`
	Name      string `json:"name"`
	StateCode string `json:"state_code"`
	Address   string `json:"address,omitempty"`
}

type PublicShopSummary struct {
	TenantID      string                `json:"tenant_id"`
	TenantCode    string                `json:"tenant_code"`
	CompanyName   string                `json:"company_name"`
	PostalCode    string                `json:"postal_code,omitempty"`
	StateCode     string                `json:"state_code"`
	Address       string                `json:"address,omitempty"`
	PrimaryHex    string                `json:"primary_hex,omitempty"`
	LogoLightUrl  string                `json:"logo_light_url,omitempty"`
	ShopImageURL  string                `json:"shop_image_url,omitempty"`
	LocalityMatch string                `json:"locality_match"` // EXACT_PIN | SAME_PIN_PREFIX | ALL
	Branches      []PublicBranchSummary `json:"branches"`
}

func (s *Service) ListMarketplaceShops(ctx context.Context, postalCode, query string) ([]PublicShopSummary, error) {
	all, err := s.repo.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	pin := strings.TrimSpace(postalCode)
	pinPrefix := ""
	if len(pin) >= 3 {
		pinPrefix = pin[:3]
	}
	q := strings.ToLower(strings.TrimSpace(query))

	type scoredShop struct {
		score int
		shop  PublicShopSummary
	}
	var results []scoredShop

	for _, t := range all {
		if t.Status != domain.StatusActive {
			continue
		}
		branches, _ := s.repo.ListBranches(ctx, t.TenantID)
		pubBranches := make([]PublicBranchSummary, 0, len(branches))
		defAddress := ""
		for _, b := range branches {
			pubBranches = append(pubBranches, PublicBranchSummary{
				BranchID:  b.BranchID,
				Name:      b.Name,
				StateCode: b.StateCode,
				Address:   b.Address,
			})
			if b.IsDefault && b.Address != "" {
				defAddress = b.Address
			} else if defAddress == "" && b.Address != "" {
				defAddress = b.Address
			}
		}
		if q != "" {
			haystack := strings.ToLower(t.CompanyName + " " + t.TenantCode + " " + t.TaxProfile.PostalCode + " " + defAddress)
			if !strings.Contains(haystack, q) {
				continue
			}
		}
		shopPin := strings.TrimSpace(t.TaxProfile.PostalCode)
		match := "ALL"
		score := 0
		if pin != "" && shopPin != "" {
			if strings.EqualFold(shopPin, pin) {
				match = "EXACT_PIN"
				score = 2
			} else if pinPrefix != "" && len(shopPin) >= 3 && strings.EqualFold(shopPin[:3], pinPrefix) {
				match = "SAME_PIN_PREFIX"
				score = 1
			}
		}
		results = append(results, scoredShop{
			score: score,
			shop: PublicShopSummary{
				TenantID:      t.TenantID,
				TenantCode:    t.TenantCode,
				CompanyName:   t.CompanyName,
				PostalCode:    shopPin,
				StateCode:     t.TaxProfile.StateCode,
				Address:       defAddress,
				PrimaryHex:    t.Branding.PrimaryHex,
				LogoLightUrl:  t.Branding.LogoLightURL,
				ShopImageURL:  t.Branding.ShopImageURL,
				LocalityMatch: match,
				Branches:      pubBranches,
			},
		})
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].score != results[j].score {
			return results[i].score > results[j].score
		}
		return strings.ToLower(results[i].shop.CompanyName) < strings.ToLower(results[j].shop.CompanyName)
	})

	out := make([]PublicShopSummary, len(results))
	for i, r := range results {
		out[i] = r.shop
	}
	return out, nil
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
