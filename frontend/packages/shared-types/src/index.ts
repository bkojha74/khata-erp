export type TenantStatus = "TRIAL" | "ACTIVE" | "SUSPENDED" | "ARCHIVED";
export type GSTRegime = "REGULAR" | "COMPOSITION" | "UNREGISTERED";
export type TaxCategory = "GOODS" | "SERVICES" | "EXEMPT" | "ZERO_RATED";
export type NegativeStockPolicy = "ALLOW_WARN" | "BLOCK";

export interface TenantBranding {
  companyName: string;
  tenantCode: string;
  logoLightUrl?: string;
  logoDarkUrl?: string;
  primaryHex: string;
  secondaryHex: string;
  accentHex: string;
  invoiceHeader?: string;
  invoiceFooter?: string;
}

export interface ApiTenantBranding {
  company_name?: string;
  logo_light_url?: string;
  logo_dark_url?: string;
  primary_hex?: string;
  secondary_hex?: string;
  accent_hex?: string;
  invoice_header?: string;
  invoice_footer?: string;
}

export interface TaxProfile {
  gst_regime: GSTRegime;
  gstin?: string;
  legal_name?: string;
  state_code: string;
  gst_enabled: boolean;
  tax_inclusive_retail: boolean;
  enable_round_off: boolean;
}

export interface TenantSettings {
  negative_stock_policy: NegativeStockPolicy | string;
  split_refund_precedence?: "KHATA_FIRST" | "CASH_FIRST" | string;
  eod_cutoff_hour?: number;
  default_currency?: string;
  timezone?: string;
}

export interface Tenant {
  tenant_id: string;
  tenant_code: string;
  company_name: string;
  domain?: string;
  status: TenantStatus;
  branding: ApiTenantBranding;
  tax_profile: TaxProfile;
  settings: TenantSettings;
  quota?: {
    max_branches: number;
    max_users: number;
    max_skus: number;
  };
  created_at: string;
}

export interface Branch {
  branch_id: string;
  tenant_id: string;
  name: string;
  state_code: string;
  address?: string;
  is_default: boolean;
  created_at: string;
}

export interface WorkspaceMembership {
  tenant_id: string;
  tenant_code: string;
  company_name: string;
  user_id: string;
  branch_ids: string[];
  role_name: string;
  status?: string;
}

export interface LoginResponse {
  access_token?: string;
  refresh_token?: string;
  expires_in_seconds?: number;
  expires_in?: number;
  needs_workspace_selection?: boolean;
  workspaces?: WorkspaceMembership[];
  active_workspace?: WorkspaceMembership;
  user_id?: string;
  tenant_id?: string;
  tenant_code?: string;
  branch_id?: string;
  role_name?: string;
  permissions?: string[];
  is_platform_manager?: boolean;
  impersonator_id?: string;
}

export interface AuthSession {
  access_token: string;
  refresh_token: string;
  expires_in: number;
  user_id: string;
  tenant_id: string;
  tenant_code: string;
  branch_id: string;
  role_name: string;
  permissions: string[];
  is_platform_manager?: boolean;
  impersonator_id?: string;
  needs_workspace_selection?: boolean;
  workspaces?: WorkspaceMembership[];
}

export interface UserMember {
  user_id: string;
  tenant_id: string;
  email?: string;
  phone?: string;
  role_name: string;
  branch_ids: string[];
  status: "ACTIVE" | "SUSPENDED";
  created_at: string;
}

export interface RoleDefinition {
  role_id: string;
  tenant_id: string;
  name: string;
  is_system: boolean;
  permissions: string[];
}

export interface SupportConsent {
  consent_id: string;
  tenant_id: string;
  granted_by: string;
  reason: string;
  expires_at: string;
}

export interface InventoryItem {
  item_id: string;
  tenant_id: string;
  branch_id?: string;
  sku: string;
  barcode?: string;
  name: string;
  category?: string;
  uom: string;
  hsn_code?: string;
  tax_category: string;
  gst_rate_bps: number;
  cess_bps?: number;
  tax_inclusive: boolean;
  selling_price_paise: number;
  wac_cost_paise: number;
  current_stock_milli: number;
  reorder_level_milli: number;
  active?: boolean;
  schema_version?: number;
  updated_at?: string;
}

export interface Supplier {
  supplier_id: string;
  tenant_id: string;
  name: string;
  phone?: string;
  gstin?: string;
  state_code?: string;
  payable_balance_paise?: number;
}

export interface PurchaseBillLine {
  item_id: string;
  qty_milli: number;
  unit_cost_paise: number;
  line_total_paise?: number;
}

export interface PurchaseBill {
  purchase_id: string;
  tenant_id: string;
  doc_number: string;
  supplier_id: string;
  supplier_invoice_no: string;
  business_date?: string;
  grand_total_paise: number;
  lines: PurchaseBillLine[];
  created_at: string;
}

export interface Customer {
  customer_id: string;
  tenant_id: string;
  name: string;
  phone: string;
  gstin?: string;
  state_code?: string;
  credit_limit_paise: number;
  current_balance_paise: number;
}

export type KhataDirection = "DEBIT" | "CREDIT";
export type KhataSourceType = "POS_SALE" | "PAYMENT_IN" | "RETURN_CREDIT" | "DISCOUNT_ADJ" | "OPENING_BAL" | "REVERSAL";

export interface KhataEntry {
  entry_id: string;
  tenant_id: string;
  customer_id: string;
  txn_id: string;
  doc_number?: string;
  direction: KhataDirection;
  source_type: KhataSourceType | string;
  amount_paise: number;
  running_balance_paise: number;
  payment_mode?: string;
  notes?: string;
  reversal_of_entry_id?: string;
  created_at: string;
}

export interface AgingSummary {
  customer_id: string;
  total_receivable_paise: number;
  advance_credit_paise: number;
  bucket_0_15_paise: number;
  bucket_16_30_paise: number;
  bucket_31_60_paise: number;
  bucket_60_plus_paise: number;
}

export interface PaymentBreakdown {
  cash_paise: number;
  digital_paise: number;
  credit_to_khata_paise: number;
}

export interface InvoiceLine {
  item_id: string;
  sku: string;
  name: string;
  hsn_code?: string;
  tax_category?: string;
  qty_milli: number;
  unit_price_paise: number;
  discount_paise: number;
  taxable_paise: number;
  gst_rate_bps: number;
  cgst_paise: number;
  sgst_paise: number;
  igst_paise: number;
  cess_paise?: number;
  line_total_paise: number;
  unit_wac_cost_paise: number;
  line_cogs_paise: number;
  line_gross_profit_paise: number;
}

export interface SaleInvoice {
  invoice_id: string;
  tenant_id: string;
  branch_id: string;
  shift_id?: string;
  txn_id: string;
  invoice_number: string;
  offline_receipt_ref?: string;
  business_date: string;
  customer_id?: string;
  customer_gstin?: string;
  status: "FINALIZED" | "VOIDED" | "PARTIAL_RETURN" | "FULL_RETURN" | "NEEDS_RECONCILIATION";
  offline_origin?: boolean;
  price_drift_detected?: boolean;
  lines: InvoiceLine[];
  taxable_total_paise: number;
  discount_total_paise: number;
  tax_total_paise: number;
  round_off_paise?: number;
  grand_total_paise: number;
  cogs_total_paise: number;
  gross_profit_paise: number;
  payments: PaymentBreakdown;
  cashier_id: string;
  created_at: string;
}

export interface CashShift {
  shift_id: string;
  tenant_id: string;
  branch_id: string;
  cashier_id: string;
  opening_float_paise: number;
  expected_cash_paise: number;
  counted_cash_paise: number;
  variance_paise: number;
  status: "OPEN" | "CLOSED";
  opened_at: string;
  closed_at?: string;
}

export interface OfflineConflict {
  conflict_id: string;
  tenant_id: string;
  branch_id?: string;
  txn_id: string;
  idempotency_key?: string;
  device_id?: string;
  conflict_reason: string;
  invoice_id?: string;
  status: "OPEN" | "RESOLVED" | "VOIDED";
  created_at: string;
}

export interface Expense {
  expense_id: string;
  tenant_id: string;
  branch_id: string;
  business_date: string;
  category: string;
  description: string;
  amount_paise: number;
  payment_mode: "CASH_DRAWER" | "PETTY_CASH" | "BANK_UPI";
  created_at: string;
}

export interface GSTRRateBucket {
  gst_rate_bps: number;
  taxable_paise: number;
  cgst_paise: number;
  sgst_paise: number;
  igst_paise: number;
  cess_paise: number;
}

export interface GSTRSummary {
  tenant_id: string;
  business_date: string;
  b2b_count: number;
  b2c_count: number;
  total_taxable_paise: number;
  total_tax_paise: number;
  rate_breakdown: GSTRRateBucket[];
}

export interface ProfitDimension {
  key: string;
  label: string;
  revenue_paise: number;
  cogs_paise: number;
  gross_profit_paise: number;
  margin_bps: number;
  invoice_count?: number;
}

export interface InventoryEODLine {
  item_id: string;
  sku: string;
  name: string;
  opening_milli: number;
  purchased_in_milli: number;
  sold_out_milli: number;
  adjusted_milli: number;
  closing_milli: number;
  closing_value_paise: number;
}

export interface ProfitBreakdownReport {
  tenant_id: string;
  branch_id: string;
  business_date: string;
  summary: {
    net_taxable_revenue_paise: number;
    cogs_paise: number;
    gross_profit_paise: number;
    operating_expense_paise: number;
    net_profit_paise: number;
    gross_margin_bps: number;
    cash_collected_paise: number;
  };
  by_item: ProfitDimension[];
  by_category: ProfitDimension[];
  by_cashier: ProfitDimension[];
  by_payment_mode: ProfitDimension[];
  cash_collected_paise: number;
  credit_issued_paise: number;
}

export interface AuditEvent {
  audit_id: string;
  tenant_id: string;
  actor_id: string;
  action: string;
  entity_type: string;
  entity_id: string;
  txn_id?: string;
  trace_id?: string;
  prev_audit_hash?: string;
  integrity_hash: string;
  timestamp_utc: string;
}

export interface NotificationReceipt {
  notification_id: string;
  tenant_id: string;
  channel: "WHATSAPP" | "SMS" | "EMAIL";
  recipient: string;
  customer_id: string;
  message: string;
  status: string;
  sent_at: string;
}

export interface MenuItem {
  id: string;
  label: string;
  route: string;
  requiredPermission?: string;
  platformOnly?: boolean;
}

export const WORLD_STANDARD_MENU: MenuItem[] = [
  { id: "dashboard", label: "Dashboard", route: "/" },
  { id: "pos", label: "Quick Sale (POS)", route: "/sales/pos", requiredPermission: "sales:invoice:create" },
  { id: "sales", label: "Sales & Returns", route: "/sales", requiredPermission: "sales:invoice:read" },
  { id: "khatabook", label: "Khatabook Ledgers", route: "/khatabook", requiredPermission: "khatabook:customer:read" },
  { id: "inventory", label: "Inventory", route: "/inventory", requiredPermission: "inventory:item:read" },
  { id: "eod", label: "Daily Close & Reports", route: "/reports", requiredPermission: "reports:sales:read" },
  { id: "audit", label: "Audit & Traceability", route: "/audit", requiredPermission: "audit:log:read" },
  { id: "admin", label: "Company & Users", route: "/admin", requiredPermission: "tenant:admin:manage" },
  { id: "platform", label: "Platform Console", route: "/platform", platformOnly: true }
];

export function hasPermission(userPerms: string[], required?: string): boolean {
  if (!required) return true;
  if (userPerms.includes("*")) return true;
  return userPerms.includes(required);
}

/** Normalizes backend snake_case Tenant payload into UI TenantBranding. */
export function normalizeTenantBranding(t: Partial<Tenant> & { branding?: ApiTenantBranding }): TenantBranding {
  return {
    companyName: t.branding?.company_name || t.company_name || "Khata ERP Workspace",
    tenantCode: t.tenant_code || "default",
    logoLightUrl: t.branding?.logo_light_url,
    logoDarkUrl: t.branding?.logo_dark_url,
    primaryHex: t.branding?.primary_hex || "#0F766E",
    secondaryHex: t.branding?.secondary_hex || "#1E293B",
    accentHex: t.branding?.accent_hex || "#F59E0B",
    invoiceHeader: t.branding?.invoice_header,
    invoiceFooter: t.branding?.invoice_footer
  };
}

/** Decodes JWT payload claims safely (for UI state only; verification happens server-side). */
export function decodeJwtClaims(token: string): Record<string, unknown> {
  try {
    const parts = token.split(".");
    if (parts.length < 2) return {};
    const b64 = parts[1].replace(/-/g, "+").replace(/_/g, "/");
    const padded = b64 + "=".repeat((4 - (b64.length % 4)) % 4);
    const jsonStr =
      typeof atob === "function"
        ? atob(padded)
        : Buffer.from(padded, "base64").toString("utf8");
    return JSON.parse(jsonStr) as Record<string, unknown>;
  } catch {
    return {};
  }
}

/** Normalizes iam-service LoginResult + JWT claims into AuthSession. */
export function normalizeAuthSession(raw: LoginResponse): AuthSession {
  const token = raw.access_token || "";
  const claims = token ? decodeJwtClaims(token) : {};
  const ws = raw.active_workspace;
  const roleName =
    raw.role_name ||
    ws?.role_name ||
    (typeof claims.role === "string" ? claims.role : "") ||
    "CASHIER";
  const prole = typeof claims.prole === "string" ? claims.prole : "";
  const perms = Array.isArray(raw.permissions)
    ? raw.permissions
    : Array.isArray(claims.perms)
      ? (claims.perms as string[])
      : ["*"];

  return {
    access_token: token,
    refresh_token: raw.refresh_token || "",
    expires_in: raw.expires_in_seconds ?? raw.expires_in ?? 900,
    user_id: raw.user_id || ws?.user_id || (typeof claims.sub === "string" ? claims.sub : ""),
    tenant_id: raw.tenant_id || ws?.tenant_id || (typeof claims.tid === "string" ? claims.tid : ""),
    tenant_code: raw.tenant_code || ws?.tenant_code || (typeof claims.tcode === "string" ? claims.tcode : ""),
    branch_id:
      raw.branch_id ||
      ws?.branch_ids?.[0] ||
      (typeof claims.bid === "string" ? claims.bid : "") ||
      "default",
    role_name: roleName,
    permissions: perms,
    is_platform_manager:
      raw.is_platform_manager ??
      (prole === "SOFTWARE_MANAGER" || roleName === "SOFTWARE_MANAGER" || roleName === "PLATFORM_MANAGER"),
    impersonator_id: raw.impersonator_id || (typeof claims.imp === "string" ? claims.imp : undefined),
    needs_workspace_selection: raw.needs_workspace_selection,
    workspaces: raw.workspaces
  };
}

/** Formats integer paise deterministically into INR display string without float drift. */
export function formatPaiseINR(paise: number): string {
  const negative = paise < 0;
  const abs = Math.abs(Math.trunc(paise));
  const rupees = Math.floor(abs / 100);
  const rem = String(abs % 100).padStart(2, "0");
  return `${negative ? "-" : ""}₹${rupees.toLocaleString("en-IN")}.${rem}`;
}

/** Formats integer milli-units (e.g., 2500 = 2.5 units). */
export function formatMilliQty(milli: number, unit = ""): string {
  const formatted =
    milli % 1000 === 0
      ? String(Math.trunc(milli / 1000))
      : (milli / 1000).toFixed(3).replace(/\.?0+$/, "");
  return unit ? `${formatted} ${unit}` : formatted;
}

/** Deterministic integer-only client GST preview matching Go pkg/gst rounding. */
export function computeLinePreviewPaise(params: {
  qtyMilli: number;
  unitPricePaise: number;
  discountPaise?: number;
  gstRateBps: number;
  taxInclusive?: boolean;
  gstEnabled?: boolean;
}): { taxablePaise: number; taxPaise: number; totalPaise: number } {
  const gross = Math.round((params.qtyMilli * params.unitPricePaise) / 1000);
  const afterDisc = Math.max(0, gross - (params.discountPaise ?? 0));
  if (params.gstEnabled === false || params.gstRateBps <= 0) {
    return { taxablePaise: afterDisc, taxPaise: 0, totalPaise: afterDisc };
  }
  if (params.taxInclusive) {
    const taxable = Math.round((afterDisc * 10000) / (10000 + params.gstRateBps));
    return { taxablePaise: taxable, taxPaise: afterDisc - taxable, totalPaise: afterDisc };
  }
  const tax = Math.round((afterDisc * params.gstRateBps) / 10000);
  return { taxablePaise: afterDisc, taxPaise: tax, totalPaise: afterDisc + tax };
}

/** Generates a sortable 26-char ULID-like client idempotency key / provisional ref. */
export function generateIdempotencyKey(prefix = "cli"): string {
  const ts = Date.now().toString(36).toUpperCase().padStart(9, "0");
  const rand = Math.random().toString(36).slice(2, 12).toUpperCase().padStart(10, "0");
  return `${prefix}-${ts}-${rand}`;
}
