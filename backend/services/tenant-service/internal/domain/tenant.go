package domain

import "time"

type TenantStatus string

const (
	StatusProvisioning TenantStatus = "PROVISIONING"
	StatusActive       TenantStatus = "ACTIVE"
	StatusSuspended    TenantStatus = "SUSPENDED"
	StatusArchived     TenantStatus = "ARCHIVED"
)

type Branding struct {
	LogoLightURL  string `json:"logo_light_url" bson:"logo_light_url"`
	LogoDarkURL   string `json:"logo_dark_url" bson:"logo_dark_url"`
	ShopImageURL  string `json:"shop_image_url,omitempty" bson:"shop_image_url,omitempty"`
	FaviconURL    string `json:"favicon_url" bson:"favicon_url"`
	StampURL      string `json:"stamp_url,omitempty" bson:"stamp_url,omitempty"`
	PrimaryHex    string `json:"primary_hex" bson:"primary_hex"`
	SecondaryHex  string `json:"secondary_hex" bson:"secondary_hex"`
	AccentHex     string `json:"accent_hex" bson:"accent_hex"`
	InvoiceHeader string `json:"invoice_header" bson:"invoice_header"`
	InvoiceFooter string `json:"invoice_footer" bson:"invoice_footer"`
}

type TaxProfile struct {
	GSTRegime          string `json:"gst_regime" bson:"gst_regime"` // REGULAR | COMPOSITION | UNREGISTERED
	GSTIN              string `json:"gstin" bson:"gstin"`
	LegalName          string `json:"legal_name" bson:"legal_name"`
	StateCode          string `json:"state_code" bson:"state_code"`
	PostalCode         string `json:"postal_code,omitempty" bson:"postal_code,omitempty"`
	GSTEnabled         bool   `json:"gst_enabled" bson:"gst_enabled"`
	TaxInclusiveRetail bool   `json:"tax_inclusive_retail" bson:"tax_inclusive_retail"`
	EnableRoundOff     bool   `json:"enable_round_off" bson:"enable_round_off"`
}

type Settings struct {
	NegativeStockPolicy   string `json:"negative_stock_policy" bson:"negative_stock_policy"`     // BLOCK | WARN | ALLOW_AND_FLAG_RECONCILIATION
	SplitRefundPrecedence string `json:"split_refund_precedence" bson:"split_refund_precedence"` // KHATA_FIRST | CASH_FIRST
	EODCutoffHour         int    `json:"eod_cutoff_hour" bson:"eod_cutoff_hour"`
}

type PlanQuota struct {
	Tier                 string   `json:"tier" bson:"tier"`
	SlabLabel            string   `json:"slab_label,omitempty" bson:"slab_label,omitempty"`
	MonthlyRatePaise     int64    `json:"monthly_rate_paise" bson:"monthly_rate_paise"`
	AnnualRatePaise      int64    `json:"annual_rate_paise,omitempty" bson:"annual_rate_paise,omitempty"`
	ExtraBranchRatePaise int64    `json:"extra_branch_rate_paise,omitempty" bson:"extra_branch_rate_paise,omitempty"`
	MaxUsers             int      `json:"max_users" bson:"max_users"`
	MaxSKUs              int      `json:"max_skus" bson:"max_skus"`
	MaxBranches          int      `json:"max_branches" bson:"max_branches"`
	StorageMB            int      `json:"storage_mb" bson:"storage_mb"`
	Features             []string `json:"features" bson:"features"`
}

type PricingSlab struct {
	Tier                 string   `json:"tier" bson:"tier"`
	Label                string   `json:"label" bson:"label"`
	MonthlyRatePaise     int64    `json:"monthly_rate_paise" bson:"monthly_rate_paise"`
	AnnualRatePaise      int64    `json:"annual_rate_paise" bson:"annual_rate_paise"`
	ExtraBranchRatePaise int64    `json:"extra_branch_rate_paise" bson:"extra_branch_rate_paise"`
	MaxUsers             int      `json:"max_users" bson:"max_users"`
	MaxSKUs              int      `json:"max_skus" bson:"max_skus"`
	MaxBranches          int      `json:"max_branches" bson:"max_branches"`
	StorageMB            int      `json:"storage_mb" bson:"storage_mb"`
	Features             []string `json:"features" bson:"features"`
}

// PlatformConfig holds SaaS-wide governance settings controlled exclusively by SOFTWARE_MANAGER.
type PlatformConfig struct {
	ConfigID                 string        `json:"config_id" bson:"_id"`
	DefaultMaxBranches       int           `json:"default_max_branches" bson:"default_max_branches"`
	EnforceGlobalBranchLimit bool          `json:"enforce_global_branch_limit" bson:"enforce_global_branch_limit"`
	Slabs                    []PricingSlab `json:"slabs" bson:"slabs"`
	UpdatedAt                time.Time     `json:"updated_at" bson:"updated_at"`
	UpdatedBy                string        `json:"updated_by,omitempty" bson:"updated_by,omitempty"`
}

// Tenant represents an isolated SaaS client organization.
// CompanyName is intentionally non-unique; TenantID (ULID) and TenantCode are globally unique.
type Tenant struct {
	TenantID        string       `json:"tenant_id" bson:"_id"`
	TenantCode      string       `json:"tenant_code" bson:"tenant_code"`
	CustomDomain    string       `json:"custom_domain,omitempty" bson:"custom_domain,omitempty"`
	CompanyName     string       `json:"company_name" bson:"company_name"`
	DefaultBranchID string       `json:"default_branch_id" bson:"default_branch_id"`
	Status          TenantStatus `json:"status" bson:"status"`
	TaxProfile      TaxProfile   `json:"tax_profile" bson:"tax_profile"`
	Branding        Branding     `json:"branding" bson:"branding"`
	Settings        Settings     `json:"settings" bson:"settings"`
	Plan            PlanQuota    `json:"plan" bson:"plan"`
	CurrencyCode    string       `json:"currency_code" bson:"currency_code"`
	Timezone        string       `json:"timezone" bson:"timezone"`
	CostingMethod   string       `json:"costing_method" bson:"costing_method"` // WAC
	SchemaVersion   int          `json:"schema_version" bson:"schema_version"`
	CreatedAt       time.Time    `json:"created_at" bson:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at" bson:"updated_at"`
}

// Branch represents a physical store or warehouse under a tenant.
type Branch struct {
	BranchID      string    `json:"branch_id" bson:"_id"`
	TenantID      string    `json:"tenant_id" bson:"tenant_id"`
	Name          string    `json:"name" bson:"name"`
	Code          string    `json:"code" bson:"code"`
	StateCode     string    `json:"state_code" bson:"state_code"`
	IsDefault     bool      `json:"is_default" bson:"is_default"`
	Address       string    `json:"address,omitempty" bson:"address,omitempty"`
	ManagerUserID string    `json:"manager_user_id,omitempty" bson:"manager_user_id,omitempty"`
	ManagerName   string    `json:"manager_name,omitempty" bson:"manager_name,omitempty"`
	ManagerEmail  string    `json:"manager_email,omitempty" bson:"manager_email,omitempty"`
	CreatedAt     time.Time `json:"created_at" bson:"created_at"`
}
