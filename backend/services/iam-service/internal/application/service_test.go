package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/khata-erp/backend/pkg/audit"
	"github.com/khata-erp/backend/pkg/auth"
	"github.com/khata-erp/backend/pkg/tenant"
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

func TestIAM_TOTPMFA(t *testing.T) {
	ctx := context.Background()
	rev := auth.NewMemoryRevocationChecker()
	tm := auth.NewTokenManager([]byte("test-secret-key"))
	svc := application.NewService(memory.NewRepo(), auth.NewPBKDF2Hasher(10000), tm, rev, audit.NewMemoryPublisher())

	u, err := svc.RegisterUser(ctx, application.RegisterUserInput{
		Email:    "mfa@sharma.in",
		Phone:    "9876543211",
		Password: "StrongPassword#1",
	})
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if _, err := svc.AddMembership(ctx, application.AddMemberInput{
		TenantID:    "ten_mfa",
		TenantCode:  "mfa-traders-111",
		CompanyName: "MFA Traders",
		UserID:      u.UserID,
		RoleName:    "TENANT_ADMIN",
	}); err != nil {
		t.Fatalf("membership: %v", err)
	}

	secret, uri, err := svc.EnrollMFA(ctx, u.UserID)
	if err != nil || secret == "" || uri == "" {
		t.Fatalf("enroll mfa failed: secret=%q uri=%q err=%v", secret, uri, err)
	}
	code, err := auth.TOTPCode(secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("totp code: %v", err)
	}
	if err := svc.VerifyAndEnableMFA(ctx, u.UserID, code); err != nil {
		t.Fatalf("verify and enable mfa: %v", err)
	}

	// Login without MFA code must be rejected with ErrMFARequired
	_, err = svc.Login(ctx, application.LoginInput{
		Identifier: "mfa@sharma.in",
		Password:   "StrongPassword#1",
		TenantCode: "mfa-traders-111",
		DeviceID:   "dev_mfa",
	})
	if !errors.Is(err, application.ErrMFARequired) {
		t.Fatalf("expected ErrMFARequired, got %v", err)
	}

	// Login with valid TOTP code succeeds
	res, err := svc.Login(ctx, application.LoginInput{
		Identifier: "mfa@sharma.in",
		Password:   "StrongPassword#1",
		TenantCode: "mfa-traders-111",
		DeviceID:   "dev_mfa",
		MFACode:    code,
	})
	if err != nil || res.AccessToken == "" {
		t.Fatalf("expected MFA login to succeed, got err=%v", err)
	}

	// Strict admin MFA enforcement rejects admin login when MFA is disabled
	strictSvc := application.NewService(memory.NewRepo(), auth.NewArgon2idHasher(), tm, rev, audit.NewMemoryPublisher()).WithRequireAdminMFA(true)
	adminUser, _ := strictSvc.RegisterUser(ctx, application.RegisterUserInput{
		Email: "strict@sharma.in", Phone: "9876543299", Password: "StrongPassword#1",
	})
	_, _ = strictSvc.AddMembership(ctx, application.AddMemberInput{
		TenantID: "ten_strict", TenantCode: "strict-1", CompanyName: "Strict Co", UserID: adminUser.UserID, RoleName: "TENANT_ADMIN",
	})
	if _, err := strictSvc.Login(ctx, application.LoginInput{
		Identifier: "strict@sharma.in", Password: "StrongPassword#1", TenantCode: "strict-1", DeviceID: "d1",
	}); !errors.Is(err, application.ErrMFAEnrollmentRequired) {
		t.Fatalf("expected ErrMFAEnrollmentRequired when REQUIRE_ADMIN_MFA is true, got %v", err)
	}
}

func TestAddMembershipCreatesStaffUserAndReassignsRoleByEmail(t *testing.T) {
	rev := auth.NewMemoryRevocationChecker()
	tm := auth.NewTokenManager([]byte("test-secret-key"))
	svc := application.NewService(memory.NewRepo(), auth.NewArgon2idHasher(), tm, rev, audit.NewMemoryPublisher())
	ctx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID:   "ten_staff",
		TenantCode: "anu-clothing",
		ActorID:    "admin_1",
		RoleName:   "TENANT_ADMIN",
	})

	// Missing password for unregistered staff user should error clearly
	if _, err := svc.AddMembership(ctx, application.AddMemberInput{
		TenantID: "ten_staff",
		Email:    "cashier@anu.in",
		RoleName: "CASHIER",
	}); err == nil {
		t.Fatalf("expected error when inviting unregistered user without password")
	}

	// Create new staff user inline and assign CASHIER
	mem, err := svc.AddMembership(ctx, application.AddMemberInput{
		TenantID:    "ten_staff",
		TenantCode:  "anu-clothing",
		CompanyName: "Anu Clothing",
		Email:       "cashier@anu.in",
		Phone:       "9998887776",
		Password:    "CashierPass#1",
		RoleName:    "CASHIER",
	})
	if err != nil {
		t.Fatalf("create staff member failed: %v", err)
	}
	if mem.UserID == "" || mem.Email != "cashier@anu.in" || mem.RoleName != "CASHIER" {
		t.Fatalf("unexpected membership: %+v", mem)
	}

	// Staff member can log in immediately
	loginRes, err := svc.Login(context.Background(), application.LoginInput{
		Identifier: "cashier@anu.in",
		Password:   "CashierPass#1",
		TenantCode: "anu-clothing",
		DeviceID:   "pos-1",
	})
	if err != nil {
		t.Fatalf("staff login failed: %v", err)
	}
	if loginRes.AccessToken == "" || loginRes.ActiveWorkspace == nil || loginRes.ActiveWorkspace.RoleName != "CASHIER" {
		t.Fatalf("unexpected login result: %+v", loginRes)
	}

	// Reassign role by email without password
	updated, err := svc.AddMembership(ctx, application.AddMemberInput{
		TenantID: "ten_staff",
		Email:    "cashier@anu.in",
		RoleName: "INVENTORY_MANAGER",
	})
	if err != nil {
		t.Fatalf("role reassignment failed: %v", err)
	}
	if updated.UserID != mem.UserID || updated.RoleName != "INVENTORY_MANAGER" {
		t.Fatalf("expected same user with INVENTORY_MANAGER role, got %+v", updated)
	}

	list, err := svc.ListMembers(ctx)
	if err != nil || len(list) != 1 || list[0].Email != "cashier@anu.in" {
		t.Fatalf("unexpected members list: %+v, err=%v", list, err)
	}

	// Tenant Admin cannot create another TENANT_ADMIN or promote an existing user to TENANT_ADMIN
	if _, err := svc.AddMembership(ctx, application.AddMemberInput{
		TenantID: "ten_staff",
		Email:    "second-admin@anu.in",
		Password: "AdminPass#2",
		RoleName: "TENANT_ADMIN",
	}); !errors.Is(err, application.ErrTenantAdminRestricted) {
		t.Fatalf("expected ErrTenantAdminRestricted when TENANT_ADMIN creates another TENANT_ADMIN, got %v", err)
	}
	if _, err := svc.AddMembership(ctx, application.AddMemberInput{
		TenantID: "ten_staff",
		Email:    "cashier@anu.in",
		RoleName: "TENANT_ADMIN",
	}); !errors.Is(err, application.ErrTenantAdminRestricted) {
		t.Fatalf("expected ErrTenantAdminRestricted when TENANT_ADMIN promotes staff to TENANT_ADMIN, got %v", err)
	}
	if _, err := svc.CreateCustomRole(ctx, "SUPER_ADMIN", []string{"*"}); !errors.Is(err, application.ErrTenantAdminRestricted) {
		t.Fatalf("expected ErrTenantAdminRestricted for wildcard custom role by tenant admin, got %v", err)
	}

	// Application owner (SOFTWARE_MANAGER) CAN create/assign a TENANT_ADMIN
	ownerCtx := tenant.WithContext(context.Background(), tenant.SecurityContext{
		TenantID:     "ten_staff",
		TenantCode:   "anu-clothing",
		ActorID:      "platform_owner_1",
		PlatformRole: "SOFTWARE_MANAGER",
		RoleName:     "SOFTWARE_MANAGER",
	})
	ta, err := svc.AddMembership(ownerCtx, application.AddMemberInput{
		TenantID: "ten_staff",
		Email:    "owner-assigned@anu.in",
		Password: "OwnerAdmin#1",
		RoleName: "TENANT_ADMIN",
	})
	if err != nil || ta.RoleName != "TENANT_ADMIN" {
		t.Fatalf("expected SOFTWARE_MANAGER to assign TENANT_ADMIN, got %+v err=%v", ta, err)
	}
}

func TestIAM_SelfRegisteredUserErrorsUntilWorkspaceApproved(t *testing.T) {
	ctx := context.Background()
	svc := application.NewService(memory.NewRepo(), auth.NewPBKDF2Hasher(10000), auth.NewTokenManager([]byte("test-secret-key")), auth.NewMemoryRevocationChecker(), audit.NewMemoryPublisher())

	u, err := svc.RegisterUser(ctx, application.RegisterUserInput{
		Email:    "newstaff@shop.in",
		Phone:    "9990001111",
		Password: "StrongPassword#1",
	})
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}

	// 1. User with zero memberships gets NeedsWorkspaceSetup with NO_WORKSPACE and valid setup_token
	res0, err := svc.Login(ctx, application.LoginInput{
		Identifier: "newstaff@shop.in",
		Password:   "StrongPassword#1",
		DeviceID:   "web",
	})
	if err != nil || !res0.NeedsWorkspaceSetup || res0.SetupReason != "NO_WORKSPACE" || res0.SetupToken == "" {
		t.Fatalf("expected NeedsWorkspaceSetup NO_WORKSPACE, got %+v err=%v", res0, err)
	}

	// 2. Adding a PENDING membership returns NeedsWorkspaceSetup with PENDING_APPROVAL
	if _, err := svc.AddMembership(ctx, application.AddMemberInput{
		TenantID:    "ten_shop",
		TenantCode:  "shop-123",
		CompanyName: "Shop",
		UserID:      u.UserID,
		RoleName:    "CASHIER",
		Status:      "PENDING",
	}); err != nil {
		t.Fatalf("add pending membership failed: %v", err)
	}
	resPend, err := svc.Login(ctx, application.LoginInput{
		Identifier: "newstaff@shop.in",
		Password:   "StrongPassword#1",
		DeviceID:   "web",
	})
	if err != nil || !resPend.NeedsWorkspaceSetup || resPend.SetupReason != "PENDING_APPROVAL" {
		t.Fatalf("expected NeedsWorkspaceSetup PENDING_APPROVAL, got %+v err=%v", resPend, err)
	}

	// 3. Approving (SetMemberStatus ACTIVE) allows normal tenant login immediately
	adminCtx := tenant.WithContext(ctx, tenant.SecurityContext{TenantID: "ten_shop", ActorID: "admin_1", RoleName: "TENANT_ADMIN"})
	if _, err := svc.SetMemberStatus(adminCtx, u.UserID, "ACTIVE"); err != nil {
		t.Fatalf("activate member failed: %v", err)
	}
	res, err := svc.Login(ctx, application.LoginInput{
		Identifier: "newstaff@shop.in",
		Password:   "StrongPassword#1",
		DeviceID:   "web",
	})
	if err != nil || res.AccessToken == "" {
		t.Fatalf("expected successful login after activation, got err=%v", err)
	}

	// 4. Tenant admin from another tenant CANNOT revoke this user's sessions (IDOR prevention)
	otherAdminCtx := tenant.WithContext(ctx, tenant.SecurityContext{TenantID: "ten_other", ActorID: "evil_admin", RoleName: "TENANT_ADMIN"})
	if err := svc.RevokeUserSessions(otherAdminCtx, u.UserID); !errors.Is(err, application.ErrMembershipNotFound) {
		t.Fatalf("expected ErrMembershipNotFound for cross-tenant revoke, got %v", err)
	}
	// Own tenant admin CAN revoke
	if err := svc.RevokeUserSessions(adminCtx, u.UserID); err != nil {
		t.Fatalf("expected same-tenant revoke to succeed, got %v", err)
	}
}

func TestIAM_MarkAndCheckVerifiedPhone(t *testing.T) {
	ctx := context.Background()
	svc := application.NewService(memory.NewRepo(), auth.NewPBKDF2Hasher(10000), auth.NewTokenManager([]byte("test-secret-key")), auth.NewMemoryRevocationChecker(), audit.NewMemoryPublisher())

	u, err := svc.RegisterUser(ctx, application.RegisterUserInput{
		Email:       "buyer@example.com",
		Password:    "StrongPassword#1",
		AccountType: "CUSTOMER",
	})
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}

	verified, _, err := svc.IsUserPhoneVerified(ctx, u.UserID, "9876543210")
	if err != nil || verified {
		t.Fatalf("expected unverified phone initially, got verified=%v err=%v", verified, err)
	}

	if _, err := svc.MarkUserPhoneVerified(ctx, u.UserID, "+91 98765-43210"); err != nil {
		t.Fatalf("MarkUserPhoneVerified failed: %v", err)
	}

	verified, list, err := svc.IsUserPhoneVerified(ctx, u.UserID, "9876543210")
	if err != nil || !verified || len(list) != 1 {
		t.Fatalf("expected matching verified phone, got verified=%v list=%v err=%v", verified, list, err)
	}
}

func TestIAM_BatchA_LockoutAndRevokedRefreshToken(t *testing.T) {
	ctx := context.Background()
	rev := auth.NewMemoryRevocationChecker()
	svc := application.NewService(memory.NewRepo(), auth.NewPBKDF2Hasher(10000), auth.NewTokenManager([]byte("test-secret-key")), rev, audit.NewMemoryPublisher())

	adminCtx := tenant.WithContext(ctx, tenant.SecurityContext{
		TenantID: "ten_lock", TenantCode: "lock-shop", PlatformRole: "SOFTWARE_MANAGER", ActorID: "owner_1",
	})
	u, err := svc.RegisterUser(ctx, application.RegisterUserInput{
		Email: "locked@shop.in", Password: "RightPassword#1",
	})
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if _, err := svc.AddMembership(adminCtx, application.AddMemberInput{
		TenantID: "ten_lock", TenantCode: "lock-shop", CompanyName: "Lock Shop",
		UserID: u.UserID, RoleName: "CASHIER", Status: "ACTIVE",
	}); err != nil {
		t.Fatalf("add member failed: %v", err)
	}

	// Obtain valid refresh token before lockout/revocation tests
	okRes, err := svc.Login(ctx, application.LoginInput{
		Identifier: "locked@shop.in", Password: "RightPassword#1", DeviceID: "pos-1",
	})
	if err != nil || okRes.RefreshToken == "" {
		t.Fatalf("initial login failed: %v", err)
	}

	// Revoke user sessions -> old refresh token must fail even before natural expiry
	if err := svc.RevokeUserSessions(adminCtx, u.UserID); err != nil {
		t.Fatalf("revoke sessions failed: %v", err)
	}
	if _, err := svc.Refresh(ctx, okRes.RefreshToken, "pos-1"); !errors.Is(err, application.ErrRefreshTokenInvalid) {
		t.Fatalf("expected ErrRefreshTokenInvalid after session revocation, got %v", err)
	}

	// 5 failed password attempts must trigger ErrAccountLocked
	for i := 0; i < 5; i++ {
		_, _ = svc.Login(ctx, application.LoginInput{
			Identifier: "locked@shop.in", Password: "WrongPassword!", DeviceID: "pos-1",
		})
	}
	if _, err := svc.Login(ctx, application.LoginInput{
		Identifier: "locked@shop.in", Password: "RightPassword#1", DeviceID: "pos-1",
	}); !errors.Is(err, application.ErrAccountLocked) {
		t.Fatalf("expected ErrAccountLocked after 5 failed attempts, got %v", err)
	}
}
