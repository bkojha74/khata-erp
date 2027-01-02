package memory

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/khata-erp/backend/services/iam-service/internal/application"
	"github.com/khata-erp/backend/services/iam-service/internal/domain"
)

type Repo struct {
	mu          sync.RWMutex
	users       map[string]domain.User
	byEmail     map[string]string
	byPhone     map[string]string
	memberships map[string][]domain.TenantMembership
	roles       map[string]map[string]domain.Role
	refresh     map[string]domain.RefreshTokenRecord
	consents    map[string]domain.SupportConsent
}

func NewRepo() *Repo {
	return &Repo{
		users:       make(map[string]domain.User),
		byEmail:     make(map[string]string),
		byPhone:     make(map[string]string),
		memberships: make(map[string][]domain.TenantMembership),
		roles:       make(map[string]map[string]domain.Role),
		refresh:     make(map[string]domain.RefreshTokenRecord),
		consents:    make(map[string]domain.SupportConsent),
	}
}

func (r *Repo) CreateUser(_ context.Context, u domain.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if u.Email != "" {
		if _, ok := r.byEmail[u.Email]; ok {
			return errors.New("duplicate email")
		}
		r.byEmail[u.Email] = u.UserID
	}
	if u.Phone != "" {
		if _, ok := r.byPhone[u.Phone]; ok {
			return errors.New("duplicate phone")
		}
		r.byPhone[u.Phone] = u.UserID
	}
	r.users[u.UserID] = u
	return nil
}

func (r *Repo) GetUserByIdentifier(_ context.Context, id string) (domain.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if uid, ok := r.byEmail[strings.ToLower(id)]; ok {
		return r.users[uid], nil
	}
	if uid, ok := r.byPhone[id]; ok {
		return r.users[uid], nil
	}
	return domain.User{}, application.ErrUserNotFound
}

func (r *Repo) GetUserByID(_ context.Context, userID string) (domain.User, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	u, ok := r.users[userID]
	if !ok {
		return domain.User{}, application.ErrUserNotFound
	}
	return u, nil
}

func (r *Repo) UpdateUser(_ context.Context, u domain.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[u.UserID] = u
	return nil
}

func (r *Repo) UpsertMembership(_ context.Context, m domain.TenantMembership) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.memberships[m.UserID]
	for i := range list {
		if list[i].TenantID == m.TenantID {
			list[i] = m
			r.memberships[m.UserID] = list
			return nil
		}
	}
	r.memberships[m.UserID] = append(list, m)
	return nil
}

func (r *Repo) ListMembershipsByUser(_ context.Context, userID string) ([]domain.TenantMembership, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	src := r.memberships[userID]
	out := make([]domain.TenantMembership, len(src))
	copy(out, src)
	return out, nil
}

func (r *Repo) ListMembershipsByTenant(_ context.Context, tenantID string) ([]domain.TenantMembership, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []domain.TenantMembership
	for _, list := range r.memberships {
		for _, m := range list {
			if m.TenantID == tenantID {
				out = append(out, m)
			}
		}
	}
	return out, nil
}

func (r *Repo) SaveRole(_ context.Context, role domain.Role) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.roles[role.TenantID] == nil {
		r.roles[role.TenantID] = make(map[string]domain.Role)
	}
	r.roles[role.TenantID][role.RoleID] = role
	return nil
}

func (r *Repo) GetRole(_ context.Context, tenantID, roleID string) (domain.Role, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	role, ok := r.roles[tenantID][roleID]
	if !ok {
		return domain.Role{}, application.ErrRoleNotFound
	}
	return role, nil
}

func (r *Repo) ListRolesByTenant(_ context.Context, tenantID string) ([]domain.Role, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m := r.roles[tenantID]
	out := make([]domain.Role, 0, len(m))
	for _, role := range m {
		out = append(out, role)
	}
	return out, nil
}

func (r *Repo) SaveRefreshToken(_ context.Context, rec domain.RefreshTokenRecord) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refresh[rec.TokenHash] = rec
	return nil
}

func (r *Repo) GetRefreshTokenByHash(_ context.Context, hash string) (domain.RefreshTokenRecord, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rec, ok := r.refresh[hash]
	if !ok {
		return domain.RefreshTokenRecord{}, application.ErrRefreshTokenInvalid
	}
	return rec, nil
}

func (r *Repo) MarkRefreshUsed(_ context.Context, tokenID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	for k, rec := range r.refresh {
		if rec.TokenID == tokenID {
			if rec.RevokedAt != nil {
				return application.ErrRefreshTokenInvalid
			}
			rec.RevokedAt = &now
			r.refresh[k] = rec
			return nil
		}
	}
	return application.ErrRefreshTokenInvalid
}

func (r *Repo) RevokeRefreshFamily(_ context.Context, familyID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	for k, rec := range r.refresh {
		if rec.FamilyID == familyID {
			rec.RevokedAt = &now
			r.refresh[k] = rec
		}
	}
	return nil
}

func (r *Repo) SaveSupportConsent(_ context.Context, c domain.SupportConsent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.consents[c.ConsentID] = c
	return nil
}

func (r *Repo) GetSupportConsent(_ context.Context, consentID string) (domain.SupportConsent, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.consents[consentID]
	if !ok {
		return domain.SupportConsent{}, application.ErrSupportConsentInvalid
	}
	return c, nil
}
