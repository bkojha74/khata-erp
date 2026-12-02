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
	LogoLightURL  string `json:"logo_light_url"`
	LogoDarkURL   string `json:"logo_dark_url"`
	FaviconURL    string `json:"favicon_url"`
	PrimaryHex    string `json:"primary_hex"`
	SecondaryHex  string `json:"secondary_hex"`
	AccentHex     string `json:"accent_hex"`
	InvoiceHeader string `json:"invoice_header"`
	InvoiceFooter string `json:"invoice_footer"`
}

type TaxProfile struct {
	GSTIN              string `json:"gstin"`
	LegalName          string `json:"legal_name"`
	StateCode          string `json:"state_code"`
	GSTEnabled         bool   `json:"gst_enabled"`
	TaxInclusiveRetail bool   `json:"tax_inclusive_retail"`
}

// Tenant represents an isolated SaaS client organization.
// CompanyName is intentionally non-unique; TenantID (ULID) and TenantCode are globally unique.
type Tenant struct {
	TenantID      string       `json:"tenant_id" bson:"_id"`
	TenantCode    string       `json:"tenant_code" bson:"tenant_code"`
	CustomDomain  string       `json:"custom_domain,omitempty" bson:"custom_domain,omitempty"`
	CompanyName   string       `json:"company_name" bson:"company_name"`
	Status        TenantStatus `json:"status" bson:"status"`
	TaxProfile    TaxProfile   `json:"tax_profile" bson:"tax_profile"`
	Branding      Branding     `json:"branding" bson:"branding"`
	CurrencyCode  string       `json:"currency_code" bson:"currency_code"`
	Timezone      string       `json:"timezone" bson:"timezone"`
	CostingMethod string       `json:"costing_method" bson:"costing_method"` // WAC
	SchemaVersion int          `json:"schema_version" bson:"schema_version"`
	CreatedAt     time.Time    `json:"created_at" bson:"created_at"`
	UpdatedAt     time.Time    `json:"updated_at" bson:"updated_at"`
}
