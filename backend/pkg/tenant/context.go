package tenant

import (
	"context"
	"errors"
)

var (
	ErrMissingTenantContext = errors.New("tenant context is required for this operation")
	ErrCrossTenantAccess    = errors.New("cross-tenant resource access denied")
	ErrCrossBranchAccess    = errors.New("cross-branch resource access denied")
)

// SecurityContext carries verified tenant, branch, actor, and trace metadata
// across every microservice boundary.
type SecurityContext struct {
	TenantID       string
	TenantCode     string
	BranchID       string
	BranchIDs      []string // ["*"] for all branches, or explicit allowed branch IDs
	ActorID        string
	ImpersonatorID string // Non-empty only during audited Software Manager support sessions
	PlatformRole   string // NONE | SOFTWARE_MANAGER | PLATFORM_AUDITOR
	RoleName       string
	TokenVersion   int64
	Permissions    map[string]struct{}
	TraceID        string
}

type ctxKey struct{}

// WithContext returns a child context carrying the verified SecurityContext.
func WithContext(ctx context.Context, sc SecurityContext) context.Context {
	return context.WithValue(ctx, ctxKey{}, sc)
}

// FromContext extracts the SecurityContext or returns ErrMissingTenantContext.
func FromContext(ctx context.Context) (SecurityContext, error) {
	sc, ok := ctx.Value(ctxKey{}).(SecurityContext)
	if !ok || sc.TenantID == "" {
		return SecurityContext{}, ErrMissingTenantContext
	}
	return sc, nil
}

// MustTenantID extracts tenant_id or returns an error when missing.
func MustTenantID(ctx context.Context) (string, error) {
	sc, err := FromContext(ctx)
	if err != nil {
		return "", err
	}
	return sc.TenantID, nil
}

// MustBranchID extracts active branch_id or returns an error if missing or unauthorized.
func MustBranchID(ctx context.Context) (string, error) {
	sc, err := FromContext(ctx)
	if err != nil {
		return "", err
	}
	if sc.BranchID == "" {
		return "", ErrCrossBranchAccess
	}
	if !sc.HasBranchAccess(sc.BranchID) {
		return "", ErrCrossBranchAccess
	}
	return sc.BranchID, nil
}

// HasPermission checks whether the verified actor holds the specified permission
// in format "module:resource:action" or wildcard "*".
func (sc SecurityContext) HasPermission(perm string) bool {
	if sc.Permissions == nil {
		return false
	}
	if _, ok := sc.Permissions["*"]; ok {
		return true
	}
	_, ok := sc.Permissions[perm]
	return ok
}

// HasBranchAccess verifies whether the actor is permitted to operate on branchID.
func (sc SecurityContext) HasBranchAccess(branchID string) bool {
	if branchID == "" {
		return false
	}
	if len(sc.BranchIDs) == 0 {
		return sc.BranchID == branchID
	}
	for _, b := range sc.BranchIDs {
		if b == "*" || b == branchID {
			return true
		}
	}
	return false
}
