package auth

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/khata-erp/backend/pkg/telemetry"
	"github.com/khata-erp/backend/pkg/tenant"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// InjectSignedGRPCMetadata attaches verified SecurityContext headers + HMAC-SHA256 signature to outgoing gRPC metadata.
func InjectSignedGRPCMetadata(ctx context.Context, sc tenant.SecurityContext, internalSecret []byte) context.Context {
	h := http.Header{}
	InjectSignedSecurityHeaders(h, sc, internalSecret)

	pairs := make([]string, 0, 24)
	for k, vals := range h {
		if len(vals) > 0 && vals[0] != "" {
			pairs = append(pairs, strings.ToLower(k), vals[0])
		}
	}
	if tc, ok := telemetry.TraceFromContext(ctx); ok && tc.TraceID != "" {
		pairs = append(pairs, telemetry.TraceparentHeader, "00-"+tc.TraceID+"-"+tc.SpanID+"-01")
	}
	return metadata.AppendToOutgoingContext(ctx, pairs...)
}

// UnaryServerAuthInterceptor verifies signed x-khata-* gRPC metadata and populates tenant.SecurityContext.
func UnaryServerAuthInterceptor(internalSecret []byte) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "missing grpc metadata")
		}
		h := http.Header{}
		for k, vals := range md {
			if len(vals) > 0 {
				h.Set(k, vals[0])
			}
		}
		tid := h.Get(HeaderTenantID)
		if tid == "" {
			return nil, status.Error(codes.Unauthenticated, "missing tenant_id metadata")
		}
		if len(internalSecret) > 0 && !VerifySignedSecurityHeaders(h, internalSecret, time.Now().UTC()) {
			return nil, status.Error(codes.Unauthenticated, "invalid or expired internal signature")
		}

		perms := make(map[string]struct{})
		for _, p := range strings.Split(h.Get(HeaderPermissions), ",") {
			if p = strings.TrimSpace(p); p != "" {
				perms[p] = struct{}{}
			}
		}
		var branchIDs []string
		for _, b := range strings.Split(h.Get(HeaderBranchIDs), ",") {
			if b = strings.TrimSpace(b); b != "" {
				branchIDs = append(branchIDs, b)
			}
		}
		tver, _ := strconv.ParseInt(h.Get(HeaderTokenVersion), 10, 64)
		sc := tenant.SecurityContext{
			TenantID:       tid,
			TenantCode:     h.Get(HeaderTenantCode),
			BranchID:       h.Get(HeaderBranchID),
			BranchIDs:      branchIDs,
			ActorID:        h.Get(HeaderActorID),
			ImpersonatorID: h.Get(HeaderImpersonatorID),
			PlatformRole:   h.Get(HeaderPlatformRole),
			RoleName:       h.Get(HeaderRoleName),
			TokenVersion:   tver,
			Permissions:    perms,
		}
		return handler(tenant.WithContext(ctx, sc), req)
	}
}
