package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/cache"
	"github.com/khata-erp/backend/pkg/outbox"
	"github.com/khata-erp/backend/pkg/tenant"
	"github.com/khata-erp/backend/pkg/ulid"
	"github.com/khata-erp/backend/services/iam-service/internal/domain"
)

var (
	ErrInvalidCredentials       = errors.New("invalid email/phone or password")
	ErrUserNotFound             = errors.New("user not found")
	ErrMembershipNotFound       = errors.New("user does not belong to requested tenant workspace")
	ErrRoleNotFound             = errors.New("role not found")
	ErrRefreshTokenInvalid      = errors.New("refresh token invalid, expired, or reused")
	ErrSupportConsentInvalid    = errors.New("valid tenant support consent is required")
	ErrWorkspaceSelectionNeeded = errors.New("multiple workspaces match; select a tenant_code")
	ErrNoWorkspaceAssigned      = errors.New("account registered, but not yet assigned to any workspace; ask a Tenant Admin to add your email in Company & Users or use Onboard Business")
	ErrMembershipPending        = errors.New("your account is pending approval by your Workspace Admin")
	ErrMembershipSuspended      = errors.New("your workspace access is suspended; contact your Workspace Admin")
	ErrMFARequired              = errors.New("valid MFA TOTP code required")
	ErrMFAEnrollmentRequired    = errors.New("MFA enrollment required for admin/platform account")
	ErrTenantAdminRestricted    = errors.New("only the application owner can create or manage TENANT_ADMIN accounts")
	ErrAccountLocked            = errors.New("too many failed authentication attempts; try again later")
)

type Repository interface {
	CreateUser(ctx context.Context, u domain.User) error
	GetUserByIdentifier(ctx context.Context, emailOrPhone string) (domain.User, error)
	GetUserByID(ctx context.Context, userID string) (domain.User, error)
	UpdateUser(ctx context.Context, u domain.User) error

	UpsertMembership(ctx context.Context, m domain.TenantMembership) error
	ListMembershipsByUser(ctx context.Context, userID string) ([]domain.TenantMembership, error)
	ListMembershipsByTenant(ctx context.Context, tenantID string) ([]domain.TenantMembership, error)

	SaveRole(ctx context.Context, r domain.Role) error
	GetRole(ctx context.Context, tenantID, roleID string) (domain.Role, error)
	ListRolesByTenant(ctx context.Context, tenantID string) ([]domain.Role, error)

	SaveRefreshToken(ctx context.Context, rec domain.RefreshTokenRecord) error
	GetRefreshTokenByHash(ctx context.Context, hash string) (domain.RefreshTokenRecord, error)
	RevokeRefreshFamily(ctx context.Context, familyID string) error
	MarkRefreshUsed(ctx context.Context, tokenID string) error

	SaveSupportConsent(ctx context.Context, c domain.SupportConsent) error
	GetSupportConsent(ctx context.Context, consentID string) (domain.SupportConsent, error)
}

type RegisterUserInput struct {
	Name         string `json:"name,omitempty"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Password     string `json:"password"`
	PostalCode   string `json:"postal_code,omitempty"`
	City         string `json:"city,omitempty"`
	Address      string `json:"address,omitempty"`
	AccountType  string `json:"account_type,omitempty"`
	PlatformRole string `json:"platform_role,omitempty"`
}

type AddMemberInput struct {
	TenantID    string   `json:"tenant_id"`
	TenantCode  string   `json:"tenant_code"`
	CompanyName string   `json:"company_name"`
	UserID      string   `json:"user_id"`
	Email       string   `json:"email,omitempty"`
	Phone       string   `json:"phone,omitempty"`
	Password    string   `json:"password,omitempty"`
	BranchIDs   []string `json:"branch_ids"`
	RoleName    string   `json:"role_name"`
	Status      string   `json:"status,omitempty"`
}

type LoginInput struct {
	Identifier string `json:"identifier"` // email or phone
	Password   string `json:"password"`
	TenantCode string `json:"tenant_code,omitempty"`
	TenantID   string `json:"tenant_id,omitempty"`
	DeviceID   string `json:"device_id"`
	MFACode    string `json:"mfa_code,omitempty"`
}

type LoginResult struct {
	AccessToken         string                    `json:"access_token,omitempty"`
	RefreshToken        string                    `json:"refresh_token,omitempty"`
	ExpiresInSeconds    int64                     `json:"expires_in_seconds,omitempty"`
	NeedsWorkspacePick  bool                      `json:"needs_workspace_selection,omitempty"`
	NeedsWorkspaceSetup bool                      `json:"needs_workspace_setup,omitempty"`
	SetupReason         string                    `json:"setup_reason,omitempty"`
	SetupToken          string                    `json:"setup_token,omitempty"`
	UserID              string                    `json:"user_id,omitempty"`
	TenantID            string                    `json:"tenant_id,omitempty"`
	TenantCode          string                    `json:"tenant_code,omitempty"`
	RoleName            string                    `json:"role_name,omitempty"`
	Permissions         []string                  `json:"permissions,omitempty"`
	UserName            string                    `json:"user_name,omitempty"`
	UserEmail           string                    `json:"user_email,omitempty"`
	UserPhone           string                    `json:"user_phone,omitempty"`
	UserVerifiedPhones  []string                  `json:"user_verified_phones,omitempty"`
	UserPostalCode      string                    `json:"user_postal_code,omitempty"`
	UserCity            string                    `json:"user_city,omitempty"`
	UserAddress         string                    `json:"user_address,omitempty"`
	Workspaces          []domain.TenantMembership `json:"workspaces,omitempty"`
	ActiveWorkspace     *domain.TenantMembership  `json:"active_workspace,omitempty"`
}

type SessionRevoker interface {
	RevokeUserTokens(userID string, minVersion int64)
}

type QuotaChecker interface {
	CheckQuota(ctx context.Context, tenantID, resource string, currentCount int) error
}

type authAttemptState struct {
	failures    int
	lockedUntil time.Time
}

type Service struct {
	repo            Repository
	hasher          auth.PasswordHasher
	tokens          *auth.TokenManager
	revoker         SessionRevoker
	audit           audit.Publisher
	outbox          outbox.Store
	quota           QuotaChecker
	attemptCache    cache.Store
	blindKey        []byte
	dataCipher      *auth.DataCipher
	requireAdminMFA bool
	attemptMu       sync.Mutex
	attempts        map[string]authAttemptState
}

func NewService(repo Repository, hasher auth.PasswordHasher, tokens *auth.TokenManager, revoker SessionRevoker, aud audit.Publisher) *Service {
	return &Service{
		repo:     repo,
		hasher:   hasher,
		tokens:   tokens,
		revoker:  revoker,
		audit:    aud,
		attempts: make(map[string]authAttemptState),
	}
}

func (s *Service) WithAttemptCache(store cache.Store) *Service {
	s.attemptCache = store
	return s
}

func (s *Service) isLocked(key string) bool {
	if s.attemptCache != nil {
		if raw, err := s.attemptCache.Get(context.Background(), "lock:"+key); err == nil && len(raw) > 0 {
			return true
		}
	}
	s.attemptMu.Lock()
	defer s.attemptMu.Unlock()
	if s.attempts == nil {
		return false
	}
	st, ok := s.attempts[key]
	if !ok {
		return false
	}
	if !st.lockedUntil.IsZero() && time.Now().UTC().Before(st.lockedUntil) {
		return true
	}
	if !st.lockedUntil.IsZero() {
		delete(s.attempts, key)
	}
	return false
}

func (s *Service) recordAuthFailure(key string) {
	if s.attemptCache != nil {
		if cnt, _, err := s.attemptCache.IncrWithTTL(context.Background(), "fail:"+key, 15*time.Minute); err == nil && cnt >= 5 {
			_ = s.attemptCache.Set(context.Background(), "lock:"+key, []byte("1"), 15*time.Minute)
		}
		return
	}
	s.attemptMu.Lock()
	defer s.attemptMu.Unlock()
	if s.attempts == nil {
		s.attempts = make(map[string]authAttemptState)
	}
	if len(s.attempts) > 10000 {
		now := time.Now().UTC()
		for k, v := range s.attempts {
			if !v.lockedUntil.IsZero() && now.After(v.lockedUntil) {
				delete(s.attempts, k)
			}
		}
		if len(s.attempts) > 10000 {
			s.attempts = make(map[string]authAttemptState)
		}
	}
	st := s.attempts[key]
	st.failures++
	if st.failures >= 5 {
		st.lockedUntil = time.Now().UTC().Add(15 * time.Minute)
	}
	s.attempts[key] = st
}

func (s *Service) clearAuthFailure(key string) {
	if s.attemptCache != nil {
		_ = s.attemptCache.Delete(context.Background(), "fail:"+key)
		_ = s.attemptCache.Delete(context.Background(), "lock:"+key)
		return
	}
	s.attemptMu.Lock()
	defer s.attemptMu.Unlock()
	if s.attempts != nil {
		delete(s.attempts, key)
	}
}

func (s *Service) WithBlindIndexKey(key []byte) *Service {
	s.blindKey = key
	return s
}

func (s *Service) WithDataCipher(c *auth.DataCipher) *Service {
	s.dataCipher = c
	return s
}

func (s *Service) WithRequireAdminMFA(required bool) *Service {
	s.requireAdminMFA = required
	return s
}

func (s *Service) WithQuotaChecker(q QuotaChecker) *Service {
	s.quota = q
	return s
}

func (s *Service) WithOutbox(ob outbox.Store) *Service {
	s.outbox = ob
	return s
}

func (s *Service) RegisterUser(ctx context.Context, in RegisterUserInput) (domain.User, error) {
	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return domain.User{}, err
	}
	prole := in.PlatformRole
	if prole == "" {
		prole = "NONE"
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))
	phone := strings.TrimSpace(in.Phone)
	acctType := strings.ToUpper(strings.TrimSpace(in.AccountType))
	if acctType != "CUSTOMER" {
		acctType = ""
	}
	u := domain.User{
		UserID:       ulid.New(),
		Name:         strings.TrimSpace(in.Name),
		Email:        email,
		Phone:        phone,
		PostalCode:   strings.TrimSpace(in.PostalCode),
		City:         strings.TrimSpace(in.City),
		Address:      strings.TrimSpace(in.Address),
		AccountType:  acctType,
		PasswordHash: hash,
		PlatformRole: prole,
		TokenVersion: 1,
		Active:       true,
		CreatedAt:    time.Now().UTC(),
	}
	if len(s.blindKey) > 0 {
		u.EmailHash = auth.BlindIndexHMAC(s.blindKey, email)
		u.PhoneHash = auth.BlindIndexHMAC(s.blindKey, phone)
		u.PhoneSearchTokens = auth.PhoneSearchTokens(s.blindKey, phone)
	}
	if err := s.repo.CreateUser(ctx, u); err != nil {
		return domain.User{}, err
	}
	s.emitAudit(ctx, "platform", u.UserID, "USER_REGISTERED", "user", u.UserID, u.UserID, nil, map[string]any{
		"user_id": u.UserID, "email": u.Email, "account_type": u.AccountType,
	})
	return u, nil
}

// SeedTenantBuiltInRoles provisions system roles for a newly onboarded tenant.
func (s *Service) SeedTenantBuiltInRoles(ctx context.Context, tenantID string) error {
	for name, perms := range domain.BuiltInRoles {
		r := domain.Role{
			RoleID:      ulid.New(),
			TenantID:    tenantID,
			Name:        name,
			IsSystem:    true,
			Permissions: perms,
		}
		if err := s.repo.SaveRole(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) resolveOrCreateMemberUser(ctx context.Context, in AddMemberInput) (domain.User, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	phone := strings.TrimSpace(in.Phone)
	if uid := strings.TrimSpace(in.UserID); uid != "" {
		u, err := s.repo.GetUserByID(ctx, uid)
		if err == nil {
			return u, nil
		}
		if errors.Is(err, ErrUserNotFound) {
			// Preserve synthetic user_id support in isolated callers/tests.
			return domain.User{UserID: uid, Email: email, Phone: phone}, nil
		}
		return domain.User{}, err
	}
	if email == "" && phone == "" {
		return domain.User{}, errors.New("user_id, email, or phone is required")
	}

	if email != "" {
		if u, err := s.repo.GetUserByIdentifier(ctx, email); err == nil {
			return u, nil
		} else if !errors.Is(err, ErrUserNotFound) {
			return domain.User{}, err
		}
	}
	if phone != "" {
		if u, err := s.repo.GetUserByIdentifier(ctx, phone); err == nil {
			return u, nil
		} else if !errors.Is(err, ErrUserNotFound) {
			return domain.User{}, err
		}
	}

	if strings.TrimSpace(in.Password) == "" {
		return domain.User{}, errors.New("user not found; enter a password (8+ chars) to create this staff user")
	}
	return s.RegisterUser(ctx, RegisterUserInput{
		Email:        email,
		Phone:        phone,
		Password:     in.Password,
		PlatformRole: "NONE",
	})
}

func (s *Service) AddMembership(ctx context.Context, in AddMemberInput) (domain.TenantMembership, error) {
	in.RoleName = strings.TrimSpace(in.RoleName)
	sc, ctxErr := tenant.FromContext(ctx)
	isPlatformOwner := ctxErr == nil && sc.PlatformRole == "SOFTWARE_MANAGER"
	if ctxErr == nil && strings.EqualFold(in.RoleName, "TENANT_ADMIN") && !isPlatformOwner {
		return domain.TenantMembership{}, ErrTenantAdminRestricted
	}

	roles, err := s.repo.ListRolesByTenant(ctx, in.TenantID)
	if err != nil {
		return domain.TenantMembership{}, err
	}
	var matchedRole *domain.Role
	for i := range roles {
		if roles[i].Name == in.RoleName {
			matchedRole = &roles[i]
			break
		}
	}
	if matchedRole == nil {
		if err := s.SeedTenantBuiltInRoles(ctx, in.TenantID); err != nil {
			return domain.TenantMembership{}, err
		}
		roles, _ = s.repo.ListRolesByTenant(ctx, in.TenantID)
		for i := range roles {
			if roles[i].Name == in.RoleName {
				matchedRole = &roles[i]
				break
			}
		}
	}
	if matchedRole == nil {
		return domain.TenantMembership{}, ErrRoleNotFound
	}

	user, err := s.resolveOrCreateMemberUser(ctx, in)
	if err != nil {
		return domain.TenantMembership{}, err
	}
	if ctxErr == nil && !isPlatformOwner && strings.TrimSpace(in.UserID) != "" {
		userMemberships, _ := s.repo.ListMembershipsByUser(ctx, user.UserID)
		for _, um := range userMemberships {
			if um.TenantID != in.TenantID {
				return domain.TenantMembership{}, ErrTenantAdminRestricted
			}
		}
	}

	existing, _ := s.repo.ListMembershipsByTenant(ctx, in.TenantID)
	isExisting := false
	for _, em := range existing {
		if em.UserID == user.UserID {
			isExisting = true
			if ctxErr == nil && !isPlatformOwner && strings.EqualFold(em.RoleName, "TENANT_ADMIN") && !strings.EqualFold(in.RoleName, "TENANT_ADMIN") {
				return domain.TenantMembership{}, ErrTenantAdminRestricted
			}
		}
		if in.CompanyName == "" && em.CompanyName != "" {
			in.CompanyName = em.CompanyName
		}
		if in.TenantCode == "" && em.TenantCode != "" {
			in.TenantCode = em.TenantCode
		}
	}
	if s.quota != nil && !isExisting {
		if err := s.quota.CheckQuota(ctx, in.TenantID, "users", len(existing)); err != nil {
			return domain.TenantMembership{}, err
		}
	}
	if len(in.BranchIDs) == 0 {
		in.BranchIDs = []string{"*"}
	}
	memStatus := strings.ToUpper(strings.TrimSpace(in.Status))
	if memStatus != "PENDING" {
		memStatus = "ACTIVE"
	}
	m := domain.TenantMembership{
		TenantID:    in.TenantID,
		TenantCode:  in.TenantCode,
		CompanyName: in.CompanyName,
		UserID:      user.UserID,
		Email:       user.Email,
		Phone:       user.Phone,
		BranchIDs:   in.BranchIDs,
		RoleID:      matchedRole.RoleID,
		RoleName:    matchedRole.Name,
		Status:      memStatus,
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.repo.UpsertMembership(ctx, m); err != nil {
		return domain.TenantMembership{}, err
	}
	s.emitAudit(ctx, m.TenantID, m.UserID, "MEMBER_UPSERTED", "membership", m.UserID, m.UserID, nil, m)
	return m, nil
}

func (s *Service) ListMembers(ctx context.Context) ([]domain.TenantMembership, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.repo.ListMembershipsByTenant(ctx, tid)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Email == "" && list[i].UserID != "" {
			if u, uErr := s.repo.GetUserByID(ctx, list[i].UserID); uErr == nil {
				list[i].Email = u.Email
				list[i].Phone = u.Phone
			}
		}
	}
	return list, nil
}

func (s *Service) SetMemberStatus(ctx context.Context, userID, status string) (domain.TenantMembership, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return domain.TenantMembership{}, err
	}
	if status != "ACTIVE" && status != "SUSPENDED" {
		return domain.TenantMembership{}, errors.New("status must be ACTIVE or SUSPENDED")
	}
	list, err := s.repo.ListMembershipsByTenant(ctx, tid)
	if err != nil {
		return domain.TenantMembership{}, err
	}
	sc, ctxErr := tenant.FromContext(ctx)
	isPlatformOwner := ctxErr == nil && sc.PlatformRole == "SOFTWARE_MANAGER"
	for _, m := range list {
		if m.UserID == userID {
			if ctxErr == nil && !isPlatformOwner && strings.EqualFold(m.RoleName, "TENANT_ADMIN") {
				return domain.TenantMembership{}, ErrTenantAdminRestricted
			}
			before := m
			m.Status = status
			if err := s.repo.UpsertMembership(ctx, m); err != nil {
				return domain.TenantMembership{}, err
			}
			s.emitAudit(ctx, tid, userID, "MEMBER_STATUS_UPDATED", "membership", userID, userID, before, m)
			if status == "SUSPENDED" {
				_ = s.RevokeUserSessions(ctx, userID)
			}
			return m, nil
		}
	}
	return domain.TenantMembership{}, ErrMembershipNotFound
}

func (s *Service) Login(ctx context.Context, in LoginInput) (LoginResult, error) {
	identKey := "ident:" + strings.ToLower(strings.TrimSpace(in.Identifier))
	if s.isLocked(identKey) {
		return LoginResult{}, ErrAccountLocked
	}
	u, err := s.repo.GetUserByIdentifier(ctx, strings.TrimSpace(in.Identifier))
	if err != nil || !u.Active {
		s.recordAuthFailure(identKey)
		return LoginResult{}, ErrInvalidCredentials
	}
	userKey := "user:" + u.UserID
	if s.isLocked(userKey) {
		return LoginResult{}, ErrAccountLocked
	}
	ok, err := s.hasher.Verify(in.Password, u.PasswordHash)
	if err != nil || !ok {
		s.recordAuthFailure(identKey)
		s.recordAuthFailure(userKey)
		return LoginResult{}, ErrInvalidCredentials
	}
	if u.MFAEnabled {
		mfaKey := "mfa:" + u.UserID
		if s.isLocked(mfaKey) {
			return LoginResult{}, ErrAccountLocked
		}
		var rawSecret string
		var decErr error
		if s.dataCipher != nil && s.dataCipher.Enabled() {
			rawSecret, decErr = s.dataCipher.DecryptString(u.MFASecretEnc)
		} else {
			rawSecret, decErr = auth.DecryptSecret(s.blindKey, u.MFASecretEnc)
		}
		okTOTP, step := auth.VerifyTOTPWithStep(rawSecret, in.MFACode, time.Now().UTC())
		if decErr != nil || !okTOTP || (u.LastTOTPStep > 0 && step <= u.LastTOTPStep) {
			s.recordAuthFailure(mfaKey)
			return LoginResult{}, ErrMFARequired
		}
		u.LastTOTPStep = step
		_ = s.repo.UpdateUser(ctx, u)
		s.clearAuthFailure(mfaKey)
	}
	s.clearAuthFailure(identKey)
	s.clearAuthFailure(userKey)
	memberships, err := s.repo.ListMembershipsByUser(ctx, u.UserID)
	if err != nil {
		return LoginResult{}, err
	}

	var active []domain.TenantMembership
	for _, m := range memberships {
		if m.Status == "ACTIVE" {
			active = append(active, m)
		}
	}

	// Platform Software Manager without tenant workspace
	if len(active) == 0 && u.PlatformRole == "SOFTWARE_MANAGER" {
		if s.requireAdminMFA && !u.MFAEnabled {
			return LoginResult{}, ErrMFAEnrollmentRequired
		}
		tok, err := s.tokens.Sign(auth.Claims{
			Subject:      u.UserID,
			TenantID:     "platform",
			PlatformRole: u.PlatformRole,
			RoleName:     "SOFTWARE_MANAGER",
			TokenVersion: u.TokenVersion,
			Permissions:  []string{"*"},
			IssuedAt:     time.Now().Unix(),
			ExpiresAt:    time.Now().Add(15 * time.Minute).Unix(),
		})
		if err != nil {
			return LoginResult{}, err
		}
		return LoginResult{AccessToken: tok, ExpiresInSeconds: 900}, nil
	}

	if len(active) == 0 {
		if u.AccountType == "CUSTOMER" && strings.TrimSpace(in.TenantCode) == "" {
			return s.issueCustomerSession(u)
		}
		setupReason := "NO_WORKSPACE"
		for _, m := range memberships {
			if m.Status == "PENDING" {
				setupReason = "PENDING_APPROVAL"
				break
			}
		}
		if setupReason == "NO_WORKSPACE" && len(memberships) > 0 {
			setupReason = "SUSPENDED"
		}
		setupTok, tokErr := s.tokens.Sign(auth.Claims{
			Subject:      u.UserID,
			TenantID:     "setup",
			RoleName:     "PENDING_SETUP",
			TokenVersion: u.TokenVersion,
			IssuedAt:     time.Now().Unix(),
			ExpiresAt:    time.Now().Add(10 * time.Minute).Unix(),
		})
		if tokErr != nil {
			return LoginResult{}, tokErr
		}
		return LoginResult{
			NeedsWorkspaceSetup: true,
			SetupReason:         setupReason,
			SetupToken:          setupTok,
			UserID:              u.UserID,
			UserName:            u.Name,
			UserEmail:           u.Email,
			UserPhone:           u.Phone,
			UserPostalCode:      u.PostalCode,
			UserCity:            u.City,
			UserAddress:         u.Address,
			Workspaces:          memberships,
		}, nil
	}

	var chosen *domain.TenantMembership
	if in.TenantID != "" || in.TenantCode != "" {
		for i := range active {
			if (in.TenantID != "" && active[i].TenantID == in.TenantID) ||
				(in.TenantCode != "" && strings.EqualFold(active[i].TenantCode, in.TenantCode)) {
				chosen = &active[i]
				break
			}
		}
		if chosen == nil {
			return LoginResult{}, ErrMembershipNotFound
		}
	} else if len(active) == 1 {
		chosen = &active[0]
	} else {
		return LoginResult{
			NeedsWorkspacePick: true,
			Workspaces:         active,
		}, nil
	}

	if s.requireAdminMFA && chosen.RoleName == "TENANT_ADMIN" && !u.MFAEnabled {
		return LoginResult{}, ErrMFAEnrollmentRequired
	}
	return s.issueSession(ctx, u, *chosen, in.DeviceID, "")
}

func (s *Service) issueCustomerSession(u domain.User) (LoginResult, error) {
	tok, err := s.tokens.Sign(auth.Claims{
		Subject:      u.UserID,
		TenantID:     "marketplace",
		TenantCode:   "marketplace",
		RoleName:     "CUSTOMER",
		TokenVersion: u.TokenVersion,
		Permissions:  []string{"customer:shop"},
		IssuedAt:     time.Now().Unix(),
		ExpiresAt:    time.Now().Add(24 * time.Hour).Unix(),
	})
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{
		AccessToken:        tok,
		ExpiresInSeconds:   86400,
		UserID:             u.UserID,
		TenantID:           "marketplace",
		TenantCode:         "marketplace",
		RoleName:           "CUSTOMER",
		Permissions:        []string{"customer:shop"},
		UserName:           u.Name,
		UserEmail:          u.Email,
		UserPhone:          u.Phone,
		UserVerifiedPhones: u.VerifiedPhones,
		UserPostalCode:     u.PostalCode,
		UserCity:           u.City,
		UserAddress:        u.Address,
	}, nil
}

func (s *Service) EnableCustomerSession(ctx context.Context, userID, name, postalCode, city, address string) (LoginResult, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || !u.Active {
		return LoginResult{}, ErrUserNotFound
	}
	u.AccountType = "CUSTOMER"
	if n := strings.TrimSpace(name); n != "" {
		u.Name = n
	}
	if p := strings.TrimSpace(postalCode); p != "" {
		u.PostalCode = p
	}
	if c := strings.TrimSpace(city); c != "" {
		u.City = c
	}
	if a := strings.TrimSpace(address); a != "" {
		u.Address = a
	}
	if err := s.repo.UpdateUser(ctx, u); err != nil {
		return LoginResult{}, err
	}
	return s.issueCustomerSession(u)
}

func (s *Service) SwitchWorkspace(ctx context.Context, userID, targetTenantID, deviceID string) (LoginResult, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || !u.Active {
		return LoginResult{}, ErrUserNotFound
	}
	memberships, err := s.repo.ListMembershipsByUser(ctx, userID)
	if err != nil {
		return LoginResult{}, err
	}
	for _, m := range memberships {
		if m.TenantID == targetTenantID && m.Status == "ACTIVE" {
			if s.requireAdminMFA && m.RoleName == "TENANT_ADMIN" && !u.MFAEnabled {
				return LoginResult{}, ErrMFAEnrollmentRequired
			}
			return s.issueSession(ctx, u, m, deviceID, "")
		}
	}
	return LoginResult{}, ErrMembershipNotFound
}

func (s *Service) Refresh(ctx context.Context, rawRefresh, deviceID string) (LoginResult, error) {
	digest := auth.HashOpaqueToken(rawRefresh)
	rec, err := s.repo.GetRefreshTokenByHash(ctx, digest)
	if err != nil || time.Now().UTC().After(rec.ExpiresAt) || rec.DeviceID != deviceID {
		return LoginResult{}, ErrRefreshTokenInvalid
	}
	if rec.RevokedAt != nil {
		// Reuse of rotated token detected: revoke entire family immediately
		_ = s.repo.RevokeRefreshFamily(ctx, rec.FamilyID)
		return LoginResult{}, ErrRefreshTokenInvalid
	}
	if err := s.repo.MarkRefreshUsed(ctx, rec.TokenID); err != nil {
		_ = s.repo.RevokeRefreshFamily(ctx, rec.FamilyID)
		return LoginResult{}, ErrRefreshTokenInvalid
	}

	u, err := s.repo.GetUserByID(ctx, rec.UserID)
	if err != nil || !u.Active {
		return LoginResult{}, ErrUserNotFound
	}
	if rec.TokenVersion < u.TokenVersion {
		_ = s.repo.RevokeRefreshFamily(ctx, rec.FamilyID)
		return LoginResult{}, ErrRefreshTokenInvalid
	}
	memberships, _ := s.repo.ListMembershipsByUser(ctx, u.UserID)
	for _, m := range memberships {
		if m.TenantID == rec.TenantID && m.Status == "ACTIVE" {
			return s.issueSessionWithFamily(ctx, u, m, deviceID, rec.FamilyID, "")
		}
	}
	return LoginResult{}, ErrMembershipNotFound
}

func (s *Service) Logout(ctx context.Context, userID, rawRefresh string) error {
	if strings.TrimSpace(rawRefresh) != "" {
		digest := auth.HashOpaqueToken(rawRefresh)
		if rec, err := s.repo.GetRefreshTokenByHash(ctx, digest); err == nil && rec.UserID == userID {
			_ = s.repo.RevokeRefreshFamily(ctx, rec.FamilyID)
		}
	}
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	u.TokenVersion++
	if err := s.repo.UpdateUser(ctx, u); err != nil {
		return err
	}
	if s.revoker != nil {
		s.revoker.RevokeUserTokens(userID, u.TokenVersion)
	}
	if s.outbox != nil {
		evtCtx := ctx
		if _, err := tenant.FromContext(evtCtx); err != nil {
			evtCtx = tenant.WithContext(ctx, tenant.SecurityContext{TenantID: "platform", ActorID: userID})
		}
		if evt, err := outbox.NewEvent(evtCtx, "iam.session.revoked", "UserSessionsRevoked", userID, ulid.New(), map[string]any{
			"user_id":       userID,
			"token_version": u.TokenVersion,
		}); err == nil {
			_ = s.outbox.Append(evtCtx, evt)
		}
	}
	s.emitAudit(ctx, "", userID, "USER_LOGOUT", "user", userID, userID, nil, map[string]any{"user_id": userID, "token_version": u.TokenVersion})
	return nil
}

func (s *Service) EnrollMFA(ctx context.Context, userID string) (secret string, otpAuthURI string, err error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return "", "", err
	}
	sec, err := auth.GenerateTOTPSecret()
	if err != nil {
		return "", "", err
	}
	var encSec string
	if s.dataCipher != nil && s.dataCipher.Enabled() {
		encSec, err = s.dataCipher.EncryptString(sec)
	} else {
		encSec, err = auth.EncryptSecret(s.blindKey, sec)
	}
	if err != nil {
		return "", "", err
	}
	// Stage secret without overwriting active MFASecretEnc until verified.
	u.MFAPendingSecretEnc = encSec
	if err := s.repo.UpdateUser(ctx, u); err != nil {
		return "", "", err
	}
	acct := u.Email
	if acct == "" {
		acct = u.Phone
	}
	return sec, auth.BuildOTPAuthURI("Khata-ERP", acct, sec), nil
}

func (s *Service) VerifyAndEnableMFA(ctx context.Context, userID, code string) error {
	mfaKey := "mfa:" + userID
	if s.isLocked(mfaKey) {
		return ErrAccountLocked
	}
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	encToVerify := u.MFAPendingSecretEnc
	if encToVerify == "" {
		encToVerify = u.MFASecretEnc
	}
	var rawSecret string
	if s.dataCipher != nil && s.dataCipher.Enabled() {
		rawSecret, err = s.dataCipher.DecryptString(encToVerify)
	} else {
		rawSecret, err = auth.DecryptSecret(s.blindKey, encToVerify)
	}
	if err != nil {
		return ErrMFARequired
	}
	okTOTP, step := auth.VerifyTOTPWithStep(rawSecret, code, time.Now().UTC())
	if !okTOTP || (u.LastTOTPStep > 0 && step <= u.LastTOTPStep) {
		s.recordAuthFailure(mfaKey)
		return ErrMFARequired
	}
	s.clearAuthFailure(mfaKey)
	if u.MFAPendingSecretEnc != "" {
		u.MFASecretEnc = u.MFAPendingSecretEnc
		u.MFAPendingSecretEnc = ""
	}
	u.LastTOTPStep = 0
	u.MFAEnabled = true
	if err := s.repo.UpdateUser(ctx, u); err != nil {
		return err
	}
	s.emitAudit(ctx, "platform", u.UserID, "MFA_ENABLED", "user", u.UserID, u.UserID, nil, map[string]any{"user_id": u.UserID, "mfa_enabled": true})
	return nil
}

func (s *Service) RevokeUserSessions(ctx context.Context, userID string) error {
	if sc, err := tenant.FromContext(ctx); err == nil && sc.PlatformRole != "SOFTWARE_MANAGER" {
		memberships, mErr := s.repo.ListMembershipsByUser(ctx, userID)
		if mErr != nil {
			return mErr
		}
		belongs := false
		for _, m := range memberships {
			if m.TenantID == sc.TenantID {
				belongs = true
				break
			}
		}
		if !belongs {
			return ErrMembershipNotFound
		}
	}
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	u.TokenVersion++
	if err := s.repo.UpdateUser(ctx, u); err != nil {
		return err
	}
	if s.revoker != nil {
		s.revoker.RevokeUserTokens(userID, u.TokenVersion)
	}
	if s.outbox != nil {
		evtCtx := ctx
		if _, err := tenant.FromContext(evtCtx); err != nil {
			evtCtx = tenant.WithContext(ctx, tenant.SecurityContext{TenantID: "platform", ActorID: userID})
		}
		if evt, err := outbox.NewEvent(evtCtx, "iam.session.revoked", "UserSessionsRevoked", userID, ulid.New(), map[string]any{
			"user_id":       userID,
			"token_version": u.TokenVersion,
		}); err == nil {
			_ = s.outbox.Append(evtCtx, evt)
		}
	}
	s.emitAudit(ctx, "", userID, "USER_SESSIONS_REVOKED", "user", userID, userID, nil, map[string]any{"user_id": userID, "token_version": u.TokenVersion})
	return nil
}

func (s *Service) CreateCustomRole(ctx context.Context, name string, perms []string) (domain.Role, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.Role{}, err
	}
	name = strings.TrimSpace(name)
	upperName := strings.ToUpper(name)
	if upperName == "" {
		return domain.Role{}, errors.New("role name is required")
	}
	if _, builtIn := domain.BuiltInRoles[upperName]; builtIn || upperName == "CUSTOMER" || upperName == "SOFTWARE_MANAGER" || upperName == "SUPPORT_IMPERSONATOR" {
		return domain.Role{}, ErrTenantAdminRestricted
	}
	if sc.PlatformRole != "SOFTWARE_MANAGER" {
		for _, p := range perms {
			tp := strings.TrimSpace(p)
			if tp == "*" || tp == "tenant:admin:manage" {
				return domain.Role{}, ErrTenantAdminRestricted
			}
		}
	}
	r := domain.Role{
		RoleID:      ulid.New(),
		TenantID:    sc.TenantID,
		Name:        name,
		IsSystem:    false,
		Permissions: perms,
	}
	if err := s.repo.SaveRole(ctx, r); err != nil {
		return domain.Role{}, err
	}
	s.emitAudit(ctx, sc.TenantID, sc.ActorID, "CUSTOM_ROLE_CREATED", "role", r.RoleID, r.RoleID, nil, r)
	return r, nil
}

func (s *Service) ListRoles(ctx context.Context) ([]domain.Role, error) {
	tid, err := tenant.MustTenantID(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListRolesByTenant(ctx, tid)
}

func (s *Service) GrantSupportConsent(ctx context.Context, reason string, ttlMinutes int) (domain.SupportConsent, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil {
		return domain.SupportConsent{}, err
	}
	if ttlMinutes <= 0 {
		ttlMinutes = 30
	} else if ttlMinutes > 60 {
		ttlMinutes = 60
	}
	c := domain.SupportConsent{
		ConsentID:       ulid.New(),
		TenantID:        sc.TenantID,
		GrantedByUserID: sc.ActorID,
		Reason:          reason,
		ExpiresAt:       time.Now().UTC().Add(time.Duration(ttlMinutes) * time.Minute),
	}
	if err := s.repo.SaveSupportConsent(ctx, c); err != nil {
		return domain.SupportConsent{}, err
	}
	s.emitAudit(ctx, sc.TenantID, sc.ActorID, "SUPPORT_CONSENT_GRANTED", "support_consent", c.ConsentID, c.ConsentID, nil, c)
	return c, nil
}

func (s *Service) emitAudit(ctx context.Context, fallbackTenantID, fallbackActorID, action, entityType, entityID, txnID string, before, after any) {
	if s.audit == nil {
		return
	}
	audCtx := ctx
	if sc, err := tenant.FromContext(ctx); err != nil || sc.TenantID == "" {
		tid := fallbackTenantID
		if tid == "" {
			tid = "platform"
		}
		audCtx = tenant.WithContext(ctx, tenant.SecurityContext{
			TenantID: tid,
			ActorID:  fallbackActorID,
		})
	}
	if evt, err := audit.BuildEvent(audCtx, action, entityType, entityID, txnID, before, after); err == nil {
		_ = s.audit.Publish(audCtx, evt)
	}
}

func (s *Service) AssumeSupportSession(ctx context.Context, consentID string) (string, error) {
	sc, err := tenant.FromContext(ctx)
	if err != nil || sc.PlatformRole != "SOFTWARE_MANAGER" {
		return "", auth.ErrPermissionDenied
	}
	c, err := s.repo.GetSupportConsent(ctx, consentID)
	if err != nil || c.UsedAt != nil || c.RevokedAt != nil || time.Now().UTC().After(c.ExpiresAt) {
		return "", ErrSupportConsentInvalid
	}
	now := time.Now().UTC()
	exp := c.ExpiresAt
	if maxExp := now.Add(60 * time.Minute); exp.After(maxExp) {
		exp = maxExp
	}
	// Never grant platform-level SOFTWARE_MANAGER privileges inside a tenant support impersonation token.
	tok, err := s.tokens.Sign(auth.Claims{
		Subject:        c.GrantedByUserID,
		TenantID:       c.TenantID,
		BranchID:       "default",
		BranchIDs:      []string{"*"},
		PlatformRole:   "NONE",
		RoleName:       "SUPPORT_IMPERSONATOR",
		Permissions:    []string{"*"},
		ImpersonatorID: sc.ActorID,
		IssuedAt:       now.Unix(),
		ExpiresAt:      exp.Unix(),
	})
	if err != nil {
		return "", err
	}
	if s.audit != nil {
		audCtx := tenant.WithContext(ctx, tenant.SecurityContext{
			TenantID:       c.TenantID,
			ActorID:        c.GrantedByUserID,
			ImpersonatorID: sc.ActorID,
			RoleName:       "SUPPORT_IMPERSONATOR",
			TraceID:        sc.TraceID,
		})
		evt, evtErr := audit.BuildEvent(audCtx, "SUPPORT_SESSION_ASSUMED", "support_consent", consentID, consentID, nil, map[string]any{
			"consent_id": consentID,
			"tenant_id":  c.TenantID,
			"expires_at": exp,
		})
		if evtErr != nil {
			return "", evtErr
		}
		if pubErr := s.audit.Publish(audCtx, evt); pubErr != nil {
			return "", fmt.Errorf("audit log required for support impersonation: %w", pubErr)
		}
	}
	usedAt := now
	c.UsedAt = &usedAt
	if saveErr := s.repo.SaveSupportConsent(ctx, c); saveErr != nil {
		return "", saveErr
	}
	return tok, nil
}

func (s *Service) issueSession(ctx context.Context, u domain.User, m domain.TenantMembership, deviceID, impersonatorID string) (LoginResult, error) {
	return s.issueSessionWithFamily(ctx, u, m, deviceID, ulid.New(), impersonatorID)
}

func (s *Service) issueSessionWithFamily(ctx context.Context, u domain.User, m domain.TenantMembership, deviceID, familyID, impersonatorID string) (LoginResult, error) {
	role, err := s.repo.GetRole(ctx, m.TenantID, m.RoleID)
	if err != nil {
		return LoginResult{}, err
	}
	defaultBranch := "default"
	if len(m.BranchIDs) > 0 && m.BranchIDs[0] != "*" {
		defaultBranch = m.BranchIDs[0]
	}
	now := time.Now().UTC()
	accessTok, err := s.tokens.Sign(auth.Claims{
		Subject:        u.UserID,
		TenantID:       m.TenantID,
		TenantCode:     m.TenantCode,
		BranchID:       defaultBranch,
		BranchIDs:      m.BranchIDs,
		PlatformRole:   u.PlatformRole,
		RoleName:       role.Name,
		TokenVersion:   u.TokenVersion,
		Permissions:    role.Permissions,
		ImpersonatorID: impersonatorID,
		IssuedAt:       now.Unix(),
		ExpiresAt:      now.Add(15 * time.Minute).Unix(),
	})
	if err != nil {
		return LoginResult{}, err
	}
	rawRef, hashRef, err := auth.GenerateOpaqueToken()
	if err != nil {
		return LoginResult{}, err
	}
	if err := s.repo.SaveRefreshToken(ctx, domain.RefreshTokenRecord{
		TokenID:      ulid.New(),
		UserID:       u.UserID,
		TenantID:     m.TenantID,
		TokenHash:    hashRef,
		DeviceID:     deviceID,
		FamilyID:     familyID,
		TokenVersion: u.TokenVersion,
		ExpiresAt:    now.Add(30 * 24 * time.Hour),
	}); err != nil {
		return LoginResult{}, err
	}

	return LoginResult{
		AccessToken:        accessTok,
		RefreshToken:       rawRef,
		ExpiresInSeconds:   900,
		UserVerifiedPhones: u.VerifiedPhones,
		ActiveWorkspace:    &m,
	}, nil
}

// IsUserPhoneVerified reports whether phone is already verified on the user's account.
func (s *Service) IsUserPhoneVerified(ctx context.Context, userID, phone string) (bool, []string, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return false, nil, err
	}
	for _, vp := range u.VerifiedPhones {
		if auth.PhonesMatch(vp, phone) {
			return true, u.VerifiedPhones, nil
		}
	}
	return false, u.VerifiedPhones, nil
}

// MarkUserPhoneVerified persists phone as OTP-verified on the user account.
func (s *Service) MarkUserPhoneVerified(ctx context.Context, userID, phone string) (domain.User, error) {
	normPhone, err := auth.ValidatePhone(phone)
	if err != nil {
		return domain.User{}, err
	}
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil || !u.Active {
		return domain.User{}, ErrUserNotFound
	}
	already := false
	for _, vp := range u.VerifiedPhones {
		if auth.PhonesMatch(vp, normPhone) {
			already = true
			break
		}
	}
	if !already {
		u.VerifiedPhones = append(u.VerifiedPhones, normPhone)
	}
	if strings.TrimSpace(u.Phone) == "" {
		u.Phone = normPhone
		if len(s.blindKey) > 0 {
			u.PhoneHash = auth.BlindIndexHMAC(s.blindKey, normPhone)
			u.PhoneSearchTokens = auth.PhoneSearchTokens(s.blindKey, normPhone)
		}
	}
	if err := s.repo.UpdateUser(ctx, u); err != nil {
		return domain.User{}, err
	}
	s.emitAudit(ctx, "platform", u.UserID, "PHONE_VERIFIED", "user", u.UserID, u.UserID, nil, map[string]any{
		"user_id": u.UserID, "verified": true,
	})
	return u, nil
}
