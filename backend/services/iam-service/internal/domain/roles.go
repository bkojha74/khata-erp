package domain

import "time"

// BuiltInRoles defines standard ERP RBAC templates per tenant.
var BuiltInRoles = map[string][]string{
	"TENANT_ADMIN": {
		"*",
	},
	"INVENTORY_MANAGER": {
		"inventory:item:read", "inventory:item:create", "inventory:item:update",
		"inventory:stock:in", "inventory:stock:adjust", "inventory:purchase:create",
		"inventory:supplier:manage", "offline:conflict:resolve", "reports:inventory:read",
	},
	"CASHIER": {
		"inventory:item:read", "sales:invoice:create", "sales:invoice:read",
		"sales:shift:manage", "sales:return:create",
		"khatabook:customer:read", "khatabook:entry:create", "notifications:read",
	},
	"ACCOUNTANT": {
		"inventory:item:read", "inventory:cost:read", "sales:invoice:read",
		"khatabook:customer:read", "khatabook:entry:read",
		"expenses:entry:read", "reports:sales:read", "reports:inventory:read",
		"reports:profit:read", "audit:log:read",
	},
}

type User struct {
	UserID              string    `json:"user_id" bson:"_id"`
	Name                string    `json:"name,omitempty" bson:"name,omitempty"`
	Email               string    `json:"email" bson:"email,omitempty"`
	Phone               string    `json:"phone" bson:"phone,omitempty"`
	PostalCode          string    `json:"postal_code,omitempty" bson:"postal_code,omitempty"`
	City                string    `json:"city,omitempty" bson:"city,omitempty"`
	Address             string    `json:"address,omitempty" bson:"address,omitempty"`
	AccountType         string    `json:"account_type,omitempty" bson:"account_type,omitempty"` // CUSTOMER | STAFF | ""
	EmailHash           string    `json:"-" bson:"email_hash,omitempty"`
	PhoneHash           string    `json:"-" bson:"phone_hash,omitempty"`
	PhoneSearchTokens   []string  `json:"-" bson:"phone_search_tokens,omitempty"`
	VerifiedPhones      []string  `json:"verified_phones,omitempty" bson:"verified_phones,omitempty"`
	PasswordHash        string    `json:"-" bson:"password_hash"`
	MFAEnabled          bool      `json:"mfa_enabled" bson:"mfa_enabled"`
	MFASecretEnc        string    `json:"-" bson:"mfa_secret_enc,omitempty"`
	MFAPendingSecretEnc string    `json:"-" bson:"mfa_pending_secret_enc,omitempty"`
	LastTOTPStep        int64     `json:"-" bson:"last_totp_step,omitempty"`
	PlatformRole        string    `json:"platform_role" bson:"platform_role"` // NONE | SOFTWARE_MANAGER | PLATFORM_AUDITOR
	TokenVersion        int64     `json:"token_version" bson:"token_version"`
	Active              bool      `json:"active" bson:"active"`
	CreatedAt           time.Time `json:"created_at" bson:"created_at"`
}

type TenantMembership struct {
	TenantID    string    `json:"tenant_id" bson:"tenant_id"`
	TenantCode  string    `json:"tenant_code" bson:"tenant_code"`
	CompanyName string    `json:"company_name" bson:"company_name"`
	UserID      string    `json:"user_id" bson:"user_id"`
	Email       string    `json:"email,omitempty" bson:"email,omitempty"`
	Phone       string    `json:"phone,omitempty" bson:"phone,omitempty"`
	BranchIDs   []string  `json:"branch_ids" bson:"branch_ids"`
	RoleID      string    `json:"role_id" bson:"role_id"`
	RoleName    string    `json:"role_name" bson:"role_name"`
	Status      string    `json:"status" bson:"status"` // ACTIVE | INVITED | SUSPENDED
	CreatedAt   time.Time `json:"created_at" bson:"created_at"`
}

type Role struct {
	RoleID      string   `json:"role_id" bson:"_id"`
	TenantID    string   `json:"tenant_id" bson:"tenant_id"`
	Name        string   `json:"name" bson:"name"`
	IsSystem    bool     `json:"is_system" bson:"is_system"`
	Permissions []string `json:"permissions" bson:"permissions"`
}

type RefreshTokenRecord struct {
	TokenID      string     `json:"token_id" bson:"_id"`
	UserID       string     `json:"user_id" bson:"user_id"`
	TenantID     string     `json:"tenant_id" bson:"tenant_id"`
	TokenHash    string     `json:"token_hash" bson:"token_hash"`
	DeviceID     string     `json:"device_id" bson:"device_id"`
	FamilyID     string     `json:"family_id" bson:"family_id"`
	TokenVersion int64      `json:"token_version" bson:"token_version"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty" bson:"revoked_at,omitempty"`
	ExpiresAt    time.Time  `json:"expires_at" bson:"expires_at"`
}

type SupportConsent struct {
	ConsentID       string     `json:"consent_id" bson:"_id"`
	TenantID        string     `json:"tenant_id" bson:"tenant_id"`
	GrantedByUserID string     `json:"granted_by_user_id" bson:"granted_by_user_id"`
	Reason          string     `json:"reason" bson:"reason"`
	ExpiresAt       time.Time  `json:"expires_at" bson:"expires_at"`
	UsedAt          *time.Time `json:"used_at,omitempty" bson:"used_at,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty" bson:"revoked_at,omitempty"`
}
