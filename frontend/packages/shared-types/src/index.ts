export type TenantStatus = "TRIAL" | "ACTIVE" | "SUSPENDED" | "ARCHIVED";
export type GSTRegime = "REGULAR" | "COMPOSITION" | "UNREGISTERED";
export type TaxCategory = "GOODS" | "SERVICES" | "EXEMPT" | "ZERO_RATED";
export type NegativeStockPolicy = "ALLOW_WARN" | "BLOCK";

export interface TenantBranding {
  companyName: string;
  tenantCode: string;
  logoLightUrl?: string;
  logoDarkUrl?: string;
  shopImageUrl?: string;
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
  shop_image_url?: string;
  primary_hex?: string;
  secondary_hex?: string;
  accent_hex?: string;
  invoice_header?: string;
  invoice_footer?: string;
}

export interface MediaUploadResult {
  url: string;
  object_key: string;
  content_type: string;
  size_bytes: number;
  provider: "gcs-cdn" | "s3-cdn" | "local" | string;
}

export interface TaxProfile {
  gst_regime: GSTRegime;
  gstin?: string;
  legal_name?: string;
  state_code: string;
  postal_code?: string;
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
  plan?: {
    tier: string;
    slab_label?: string;
    monthly_rate_paise?: number;
    annual_rate_paise?: number;
    extra_branch_rate_paise?: number;
    max_branches: number;
    max_users: number;
    max_skus: number;
    storage_mb?: number;
    features?: string[];
  };
  created_at: string;
}

export interface PricingSlab {
  tier: string;
  label: string;
  monthly_rate_paise: number;
  annual_rate_paise?: number;
  extra_branch_rate_paise?: number;
  max_branches: number;
  max_users: number;
  max_skus: number;
  storage_mb?: number;
  features?: string[];
}

export interface PlatformConfig {
  config_id: string;
  default_max_branches: number;
  enforce_global_branch_limit: boolean;
  slabs: PricingSlab[];
  updated_at?: string;
  updated_by?: string;
}

export interface Branch {
  branch_id: string;
  tenant_id: string;
  name: string;
  code?: string;
  state_code: string;
  address?: string;
  manager_user_id?: string;
  manager_name?: string;
  manager_email?: string;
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
  support_access_token?: string;
  refresh_token?: string;
  device_id?: string;
  expires_in_seconds?: number;
  expires_in?: number;
  needs_workspace_selection?: boolean;
  needs_workspace_setup?: boolean;
  setup_reason?: "NO_WORKSPACE" | "PENDING_APPROVAL" | "SUSPENDED" | string;
  setup_token?: string;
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
  user_name?: string;
  user_email?: string;
  user_phone?: string;
  user_verified_phones?: string[];
  user_postal_code?: string;
  user_city?: string;
  user_address?: string;
}

export interface AuthSession {
  access_token: string;
  refresh_token: string;
  device_id?: string;
  expires_in: number;
  user_id: string;
  tenant_id: string;
  tenant_code: string;
  branch_id: string;
  role_name: string;
  permissions: string[];
  is_platform_manager?: boolean;
  impersonator_id?: string;
  user_name?: string;
  user_email?: string;
  user_phone?: string;
  user_verified_phones?: string[];
  user_postal_code?: string;
  user_city?: string;
  user_address?: string;
  needs_workspace_selection?: boolean;
  needs_workspace_setup?: boolean;
  setup_reason?: "NO_WORKSPACE" | "PENDING_APPROVAL" | "SUSPENDED" | string;
  setup_token?: string;
  workspaces?: WorkspaceMembership[];
}

export interface UserMember {
  user_id: string;
  tenant_id: string;
  email?: string;
  phone?: string;
  role_name: string;
  branch_ids: string[];
  status: "ACTIVE" | "SUSPENDED" | "PENDING";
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
  offer_label?: string;
  offer_discount_bps?: number;
  offer_discount_paise?: number;
  image_url?: string;
  wac_cost_paise: number;
  current_stock_milli: number;
  reorder_level_milli: number;
  active?: boolean;
  schema_version?: number;
  updated_at?: string;
}

export interface StockMovement {
  movement_id: string;
  tenant_id: string;
  branch_id?: string;
  item_id: string;
  txn_id: string;
  type: string;
  qty_delta_milli: number;
  balance_after_milli: number;
  unit_cost_paise: number;
  reason_code?: string;
  actor_id?: string;
  created_at: string;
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

export interface SupplierPayment {
  payment_id: string;
  tenant_id: string;
  branch_id?: string;
  supplier_id: string;
  amount_paise: number;
  payment_mode: "CASH" | "BANK_UPI" | string;
  reference_no?: string;
  notes?: string;
  actor_id?: string;
  created_at: string;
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

export interface StockTransferLine {
  source_item_id: string;
  dest_item_id?: string;
  sku: string;
  name: string;
  uom: string;
  qty_milli: number;
  unit_wac_paise: number;
  value_paise: number;
}

export interface StockTransfer {
  transfer_id: string;
  tenant_id: string;
  doc_number: string;
  txn_id: string;
  from_branch_id: string;
  to_branch_id: string;
  status: "IN_TRANSIT" | "RECEIVED" | "CANCELLED" | string;
  lines: StockTransferLine[];
  total_qty_milli: number;
  total_value_paise: number;
  notes?: string;
  created_by: string;
  received_by?: string;
  cancelled_by?: string;
  created_at: string;
  received_at?: string;
  cancelled_at?: string;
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
  cash_sales_paise?: number;
  cash_khata_collected_paise?: number;
  cash_refunds_paise?: number;
  cash_drawer_expenses_paise?: number;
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

export interface GSTTaxBreakdown {
  taxable_paise: number;
  cgst_paise: number;
  sgst_paise: number;
  igst_paise: number;
  cess_paise: number;
  total_tax_paise: number;
}

export interface MonthlyGSTReport {
  tenant_id: string;
  month: string;
  invoice_count: number;
  return_count: number;
  purchase_bill_count: number;
  b2b_count: number;
  b2c_count: number;
  output_tax: GSTTaxBreakdown;
  input_tax_credit: GSTTaxBreakdown;
  net_tax_payable: GSTTaxBreakdown;
  total_net_payable_paise: number;
  itc_carry_forward_paise: number;
  status: "TAX_DUE" | "ITC_SURPLUS" | "NIL_FILING" | string;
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

export interface DailyEODSnapshot {
  snapshot_id: string;
  tenant_id: string;
  branch_id: string;
  business_date: string;
  sales_summary: {
    invoice_count: number;
    gross_sales_paise: number;
    returns_paise: number;
    net_sales_paise: number;
    tax_collected_paise: number;
    round_off_net_paise?: number;
    cash_paise: number;
    digital_paise: number;
    credit_to_khata_paise: number;
  };
  profit_summary: {
    net_taxable_revenue_paise: number;
    cogs_paise: number;
    gross_profit_paise: number;
    operating_expense_paise: number;
    net_profit_paise: number;
    gross_margin_bps?: number;
  };
  cash_reconciliation?: {
    opening_float_paise?: number;
    expected_cash_paise?: number;
    counted_cash_paise?: number;
    variance_paise?: number;
  };
  inventory_snapshot?: InventoryEODLine[];
  closed_by?: string;
  created_at?: string;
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
  before_state?: unknown;
  after_state?: Record<string, unknown>;
  prev_audit_hash?: string;
  integrity_hash: string;
  timestamp_utc: string;
}

export interface NotificationReceipt {
  notification_id: string;
  tenant_id: string;
  channel: "IN_APP" | "WHATSAPP" | "SMS" | "EMAIL";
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

export interface PublicBranchSummary {
  branch_id: string;
  name: string;
  state_code: string;
  address?: string;
}

export interface PublicShopSummary {
  tenant_id: string;
  tenant_code: string;
  company_name: string;
  postal_code?: string;
  state_code: string;
  address?: string;
  primary_hex?: string;
  logo_light_url?: string;
  shop_image_url?: string;
  locality_match: "EXACT_PIN" | "SAME_PIN_PREFIX" | "ALL" | string;
  branches: PublicBranchSummary[];
}

export interface PublicShopItem {
  item_id: string;
  branch_id?: string;
  sku: string;
  name: string;
  category?: string;
  uom: string;
  hsn_code?: string;
  tax_category: string;
  gst_rate_bps: number;
  cess_bps?: number;
  tax_inclusive: boolean;
  selling_price_paise: number;
  offer_label?: string;
  offer_discount_bps?: number;
  offer_discount_paise?: number;
  image_url?: string;
  current_stock_milli: number;
}

export type OrderStatus =
  | "PLACED"
  | "PACKING"
  | "INVOICED"
  | "OUT_FOR_DELIVERY"
  | "READY_FOR_PICKUP"
  | "DELIVERED"
  | "PICKED_UP"
  | "CANCELLED";

export interface CustomerOrderLine {
  item_id: string;
  branch_id?: string;
  sku: string;
  name: string;
  uom?: string;
  hsn_code?: string;
  tax_category?: string;
  qty_milli: number;
  unit_price_paise: number;
  offer_discount_paise: number;
  gst_rate_bps: number;
  cess_bps?: number;
  tax_inclusive: boolean;
  line_total_paise: number;
}

export interface PaymentConfig {
  provider: "razorpay" | "cashfree" | "none" | string;
  enabled: boolean;
  mode?: string;
  key_id?: string;
  env?: "sandbox" | "production" | string;
  currency: string;
}

export interface PaymentSession {
  provider: "razorpay" | "cashfree" | string;
  gateway_order_id: string;
  payment_session_id?: string;
  key_id?: string;
  env?: "sandbox" | "production" | string;
  amount_paise: number;
  currency: string;
  order_id: string;
}

export interface PaymentAttempt {
  attempt_id: string;
  provider: string;
  gateway_order_id?: string;
  payment_id?: string;
  method?: string;
  status: string;
  error_code?: string;
  error_reason?: string;
  error_source?: string;
  error_step?: string;
  error_description?: string;
  trace_id?: string;
  recorded_at: string;
}

export interface CustomerOrder {
  order_id: string;
  order_number: string;
  tenant_id: string;
  tenant_code: string;
  company_name: string;
  branch_id?: string;
  customer_user_id: string;
  customer_name: string;
  customer_phone: string;
  customer_email?: string;
  customer_postal_code?: string;
  delivery_address?: string;
  fulfillment_type: "DELIVERY" | "PICKUP" | string;
  payment_method: "PAY_ONLINE" | "PAY_ON_DELIVERY" | string;
  payment_status: "PAID_ONLINE" | "PENDING_ONLINE" | "PENDING_ON_DELIVERY" | "COLLECTED" | "PAYMENT_FAILED" | string;
  payment_provider?: string;
  gateway_order_id?: string;
  payment_session?: PaymentSession;
  online_payment_ref?: string;
  payment_failure_code?: string;
  payment_failure_reason?: string;
  payment_failure_source?: string;
  payment_failure_step?: string;
  payment_failed_at?: string;
  payment_attempts?: PaymentAttempt[];
  lines: CustomerOrderLine[];
  extra_discount_paise?: number;
  discount_notes?: string;
  estimated_total_paise: number;
  final_total_paise: number;
  status: OrderStatus | string;
  invoice_id?: string;
  invoice_number?: string;
  delivery_notes?: string;
  created_at: string;
  updated_at: string;
  completed_at?: string;
}

export const WORLD_STANDARD_MENU: MenuItem[] = [
  { id: "dashboard", label: "Dashboard", route: "/" },
  { id: "pos", label: "Quick Sale (POS)", route: "/sales/pos", requiredPermission: "sales:invoice:create" },
  { id: "orders", label: "Online Orders", route: "/orders", requiredPermission: "sales:invoice:read" },
  { id: "sales", label: "Sales & Returns", route: "/sales", requiredPermission: "sales:invoice:read" },
  { id: "khatabook", label: "Khatabook Ledgers", route: "/khatabook", requiredPermission: "khatabook:customer:read" },
  { id: "inventory", label: "Inventory", route: "/inventory", requiredPermission: "inventory:item:read" },
  { id: "eod", label: "Daily Close & Reports", route: "/reports", requiredPermission: "reports:sales:read" },
  { id: "audit", label: "Audit & Traceability", route: "/audit", requiredPermission: "audit:log:read" },
  { id: "admin", label: "Company & Users", route: "/admin", requiredPermission: "tenant:admin:manage" },
  { id: "settings", label: "Settings", route: "/settings" },
  { id: "platform", label: "Platform Console", route: "/platform", platformOnly: true }
];

export function hasPermission(userPerms: string[], required?: string): boolean {
  if (!required) return true;
  if (userPerms.includes("*")) return true;
  return userPerms.includes(required);
}

export function sanitizeMediaUrl(raw?: string): string | undefined {
  if (!raw) return undefined;
  const s = raw.trim();
  if (!s) return undefined;
  if (
    (s.startsWith("/") && !s.startsWith("//") && !s.startsWith("/\\")) ||
    /^https?:\/\//i.test(s) ||
    /^data:image\/(png|jpe?g|webp|gif);base64,/i.test(s)
  ) {
    return s;
  }
  return undefined;
}

export function isValidUpiVpa(raw?: string): boolean {
  if (!raw) return false;
  return /^[a-zA-Z0-9._-]{2,256}@[a-zA-Z]{2,64}$/.test(raw.trim());
}

/** Normalizes backend snake_case Tenant payload into UI TenantBranding. */
export function normalizeTenantBranding(t: Partial<Tenant> & { branding?: ApiTenantBranding }): TenantBranding {
  return {
    companyName: t.branding?.company_name || t.company_name || "Khata ERP Workspace",
    tenantCode: t.tenant_code || "default",
    logoLightUrl: sanitizeMediaUrl(t.branding?.logo_light_url),
    logoDarkUrl: sanitizeMediaUrl(t.branding?.logo_dark_url),
    shopImageUrl: sanitizeMediaUrl(t.branding?.shop_image_url),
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
  const token = raw.access_token || raw.support_access_token || "";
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
      : [];

  return {
    access_token: token,
    refresh_token: raw.refresh_token || "",
    device_id: raw.device_id,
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
    user_name: raw.user_name,
    user_email: raw.user_email,
    user_phone: raw.user_phone,
    user_verified_phones: raw.user_verified_phones,
    user_postal_code: raw.user_postal_code,
    user_city: raw.user_city,
    user_address: raw.user_address,
    needs_workspace_selection: raw.needs_workspace_selection,
    needs_workspace_setup: raw.needs_workspace_setup,
    setup_reason: raw.setup_reason,
    setup_token: raw.setup_token,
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

function divRoundHalfUp(numerator: number, denominator: number): number {
  if (denominator === 0) return 0;
  const q = Math.trunc(numerator / denominator);
  const rem = Math.abs(numerator % denominator);
  if (rem * 2 >= denominator) {
    return numerator >= 0 ? q + 1 : q - 1;
  }
  return q;
}

/** Deterministic integer-only client GST preview matching Go pkg/gst rounding. */
export function computeLinePreviewPaise(params: {
  qtyMilli: number;
  unitPricePaise: number;
  discountPaise?: number;
  billDiscountPaise?: number;
  gstRateBps: number;
  cessBps?: number;
  taxInclusive?: boolean;
  taxCategory?: string;
  gstRegime?: string;
  gstEnabled?: boolean;
}): { taxablePaise: number; taxPaise: number; totalPaise: number } {
  const gross = divRoundHalfUp(params.qtyMilli * params.unitPricePaise, 1000);
  const afterDisc = Math.max(0, gross - (params.discountPaise ?? 0) - (params.billDiscountPaise ?? 0));
  const regime = (params.gstRegime || "REGULAR").toUpperCase();
  const cat = (params.taxCategory || "TAXABLE").toUpperCase();
  if (params.gstEnabled === false || regime !== "REGULAR" || cat !== "TAXABLE" || params.gstRateBps <= 0) {
    return { taxablePaise: afterDisc, taxPaise: 0, totalPaise: afterDisc };
  }
  const combinedRate = params.gstRateBps + (params.cessBps ?? 0);
  if (params.taxInclusive) {
    const taxable = divRoundHalfUp(afterDisc * 10000, 10000 + combinedRate);
    return { taxablePaise: taxable, taxPaise: afterDisc - taxable, totalPaise: afterDisc };
  }
  const gstPaise = divRoundHalfUp(afterDisc * params.gstRateBps, 10000);
  const cessPaise = params.cessBps ? divRoundHalfUp(afterDisc * params.cessBps, 10000) : 0;
  return { taxablePaise: afterDisc, taxPaise: gstPaise + cessPaise, totalPaise: afterDisc + gstPaise + cessPaise };
}

/** Allocates bill-level discount proportionally across lines matching Go gst.AllocateBillDiscount. */
export function allocateBillDiscountPaise(lineNets: number[], billDiscountPaise: number): number[] {
  const alloc = lineNets.map(() => 0);
  if (billDiscountPaise <= 0 || lineNets.length === 0) return alloc;
  let total = 0;
  for (const n of lineNets) {
    if (n > 0) total += n;
  }
  if (total <= 0) return alloc;
  const target = Math.min(billDiscountPaise, total);
  let assigned = 0;
  for (let i = 0; i < lineNets.length; i++) {
    const n = lineNets[i];
    if (n <= 0) continue;
    const share = Math.trunc((n * target) / total);
    alloc[i] = share;
    assigned += share;
  }
  let rem = target - assigned;
  for (let i = 0; i < lineNets.length && rem > 0; i++) {
    if (alloc[i] < lineNets[i]) {
      alloc[i]++;
      rem--;
    }
  }
  return alloc;
}

/** Rounds total paise to the nearest ₹1 (100 paise) matching Go gst.RoundToNearestRupee. */
export function roundToNearestRupeePaise(paise: number): { roundedTotalPaise: number; roundOffPaise: number } {
  const rem = paise % 100;
  if (rem === 0) return { roundedTotalPaise: paise, roundOffPaise: 0 };
  let roundOff = 0;
  if (rem >= 50) roundOff = 100 - rem;
  else if (rem <= -50) roundOff = -100 - rem;
  else roundOff = -rem;
  return { roundedTotalPaise: paise + roundOff, roundOffPaise: roundOff };
}

/** Exact client-side cart calculation matching sales-service BuildFinalizedInvoiceWithOptions. */
export function computeCartTotalsPaise(params: {
  lines: {
    qtyMilli: number;
    unitPricePaise: number;
    discountPaise?: number;
    gstRateBps: number;
    cessBps?: number;
    taxInclusive?: boolean;
    taxCategory?: string;
  }[];
  billDiscountPaise?: number;
  gstRegime?: string;
  enableRoundOff?: boolean;
}): { taxable: number; tax: number; grand: number; roundOff: number; lineSavings: number } {
  const billDisc = Math.max(0, Math.trunc(params.billDiscountPaise ?? 0));
  const lineNets = params.lines.map((l) => {
    const gross = Math.trunc((l.qtyMilli * l.unitPricePaise) / 1000);
    return Math.max(0, gross - (l.discountPaise ?? 0));
  });
  const billShares = allocateBillDiscountPaise(lineNets, billDisc);

  let taxable = 0;
  let tax = 0;
  let grand = 0;
  let lineSavings = 0;
  for (let i = 0; i < params.lines.length; i++) {
    const ln = params.lines[i];
    const p = computeLinePreviewPaise({
      qtyMilli: ln.qtyMilli,
      unitPricePaise: ln.unitPricePaise,
      discountPaise: ln.discountPaise,
      billDiscountPaise: billShares[i],
      gstRateBps: ln.gstRateBps,
      cessBps: ln.cessBps,
      taxInclusive: ln.taxInclusive,
      taxCategory: ln.taxCategory,
      gstRegime: params.gstRegime
    });
    taxable += p.taxablePaise;
    tax += p.taxPaise;
    grand += p.totalPaise;
    lineSavings += ln.discountPaise ?? 0;
  }
  let roundOff = 0;
  if (params.enableRoundOff) {
    const r = roundToNearestRupeePaise(grand);
    grand = r.roundedTotalPaise;
    roundOff = r.roundOffPaise;
  }
  return { taxable, tax, grand, roundOff, lineSavings };
}

/** Computes total integer paise discount from item-level percentage/flat offers. */
export function computeItemOfferDiscountPaise(
  item: Pick<InventoryItem, "selling_price_paise" | "offer_discount_bps" | "offer_discount_paise">,
  qtyMilli: number
): number {
  const gross = Math.round(((item.selling_price_paise || 0) * qtyMilli) / 1000);
  if (gross <= 0) return 0;
  let disc = 0;
  if ((item.offer_discount_bps || 0) > 0) {
    disc += Math.round((gross * (item.offer_discount_bps || 0)) / 10000);
  }
  if ((item.offer_discount_paise || 0) > 0) {
    disc += Math.round(((item.offer_discount_paise || 0) * qtyMilli) / 1000);
  }
  return Math.min(gross, Math.max(0, disc));
}

/** Formats an active item offer into a concise badge label. */
export function formatItemOfferLabel(
  item: Pick<InventoryItem, "offer_label" | "offer_discount_bps" | "offer_discount_paise">
): string {
  const parts: string[] = [];
  if (item.offer_label?.trim()) parts.push(item.offer_label.trim());
  if ((item.offer_discount_bps || 0) > 0) {
    const bps = item.offer_discount_bps || 0;
    parts.push(`${(bps / 100).toFixed(bps % 100 === 0 ? 0 : 1)}% OFF`);
  }
  if ((item.offer_discount_paise || 0) > 0) {
    parts.push(`₹${((item.offer_discount_paise || 0) / 100).toFixed(0)} OFF`);
  }
  return parts.join(" • ");
}

/** Resolves a branch display name from branch_id using workspace branches. */
export function resolveBranchName(
  branchId: string | undefined,
  branches: Pick<Branch, "branch_id" | "name" | "is_default">[]
): string {
  if (branchId && branchId !== "default") {
    const found = branches.find((b) => b.branch_id === branchId);
    if (found) return found.name;
    return branchId;
  }
  const def = branches.find((b) => b.is_default) ?? branches[0];
  return def?.name || "Main Branch";
}

/** Generates a sortable ULID-like client idempotency key / provisional ref using Web Crypto when available. */
export function generateIdempotencyKey(prefix = "cli"): string {
  const ts = Date.now().toString(36).toUpperCase().padStart(9, "0");
  const cryptoObj = typeof globalThis !== "undefined" ? globalThis.crypto : undefined;
  if (cryptoObj && typeof cryptoObj.getRandomValues === "function") {
    const buf = new Uint8Array(8);
    cryptoObj.getRandomValues(buf);
    const rand = Array.from(buf, (b) => b.toString(36).padStart(2, "0")).join("").slice(0, 12).toUpperCase();
    return `${prefix}-${ts}-${rand}`;
  }
  const rand = Math.random().toString(36).slice(2, 12).toUpperCase().padStart(10, "0");
  return `${prefix}-${ts}-${rand}`;
}

/** Extracts digits from a phone string and compares exact or trailing 10-digit subscriber numbers. */
export function phonesMatch(a?: string | null, b?: string | null): boolean {
  const da = (a || "").replace(/\D/g, "");
  const db = (b || "").replace(/\D/g, "");
  if (!da || !db) return false;
  if (da === db) return true;
  if (da.length >= 10 && db.length >= 10) {
    return da.slice(-10) === db.slice(-10);
  }
  return false;
}

export { buildUpiPayUri, encodeQrMatrix } from "./qr";
export { getUiDictionary, type LocaleDictionary, type UiLocale } from "./i18n";

/** Matches historical order lines against live in-stock storefront items for 1-tap reorder. */
export function buildShopReorderCart(
  liveItems: PublicShopItem[],
  orderLines: Pick<CustomerOrderLine, "item_id" | "sku" | "qty_milli">[]
): { item: PublicShopItem; qtyMilli: number; discountPaise: number }[] {
  const nextCart: { item: PublicShopItem; qtyMilli: number; discountPaise: number }[] = [];
  for (const ln of orderLines) {
    const match = liveItems.find((it) => it.item_id === ln.item_id || it.sku === ln.sku);
    if (match && match.current_stock_milli > 0) {
      const qtyMilli = Math.min(ln.qty_milli, match.current_stock_milli);
      nextCart.push({
        item: match,
        qtyMilli,
        discountPaise: computeItemOfferDiscountPaise(match, qtyMilli)
      });
    }
  }
  return nextCart;
}
