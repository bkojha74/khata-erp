package application_test

import (
	"context"
	"errors"
	"testing"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/services/iam-service/internal/adapters/memory"
	"github.com/khata-erp/backend/services/iam-service/internal/application"
)

func TestIAM_MultiWorkspaceLoginRefreshAndRevocation(t *testing.T) {
	ctx := context.Background()
	rev := auth.NewMemoryRevocationChecker()
	tm := auth.NewTokenManager([]byte("test-secret-key"))
	svc := application.NewService(memory.NewRepo(), auth.NewPBKDF2Hasher(10000), tm, rev, audit.NewMemoryPublisher())

	u, err := svc.RegisterUser(ctx, application.RegisterUserInput{
		Email:    "owner@sharma.in",
		Phone:    "9876543210",
		Password: "StrongPassword#1",
	})
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}

	_, _ = svc.AddMembership(ctx, application.AddMemberInput{
		TenantID:    "ten_A",
		TenantCode:  "sharma-traders-aaa111",
		CompanyName: "Sharma Traders",
		UserID:      u.UserID,
		RoleName:    "TENANT_ADMIN",
	})
	_, _ = svc.AddMembership(ctx, application.AddMemberInput{
		TenantID:    "ten_B",
		TenantCode:  "sharma-traders-bbb222",
		CompanyName: "Sharma Traders",
		UserID:      u.UserID,
		RoleName:    "ACCOUNTANT",
	})

	// Multi-workspace login without tenant_code must ask to pick
	res1, err := svc.Login(ctx, application.LoginInput{
		Identifier: "owner@sharma.in",
		Password:   "StrongPassword#1",
		DeviceID:   "dev_1",
	})
	if err != nil || !res1.NeedsWorkspacePick || len(res1.Workspaces) != 2 {
		t.Fatalf("expected workspace selection prompt for 2 tenants, got %+v err=%v", res1, err)
	}

	// Select second Sharma Traders explicitly
	res2, err := svc.Login(ctx, application.LoginInput{
		Identifier: "9876543210",
		Password:   "StrongPassword#1",
		TenantCode: "sharma-traders-bbb222",
		DeviceID:   "dev_1",
	})
	if err != nil || res2.AccessToken == "" || res2.RefreshToken == "" {
		t.Fatalf("login failed: %+v err=%v", res2, err)
	}

	// Rotate refresh token, then replay old token -> family revocation!
	res3, err := svc.Refresh(ctx, res2.RefreshToken, "dev_1")
	if err != nil || res3.RefreshToken == res2.RefreshToken {
		t.Fatalf("refresh rotation failed: %v", err)
	}
	if _, err := svc.Refresh(ctx, res2.RefreshToken, "dev_1"); !errors.Is(err, application.ErrRefreshTokenInvalid) {
		t.Fatalf("expected reused refresh token to fail, got %v", err)
	}

	// Immediate session revocation
	_ = svc.RevokeUserSessions(ctx, u.UserID)
	claims, _ := tm.Verify(res3.AccessToken)
	revoked, _ := rev.IsRevoked(ctx, claims.TenantID, claims.Subject, claims.TokenVersion)
	if !revoked {
		t.Fatalf("expected immediate revocation to mark token_version %d revoked", claims.TokenVersion)
	}
}
