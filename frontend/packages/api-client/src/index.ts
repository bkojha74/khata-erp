import {
  normalizeAuthSession,
  normalizeTenantBranding,
  type AgingSummary,
  type AuditEvent,
  type AuthSession,
  type Branch,
  type CashShift,
  type Customer,
  type DailyEODSnapshot,
  type Expense,
  type GSTRSummary,
  type InventoryItem,
  type KhataEntry,
  type LoginResponse,
  type MediaUploadResult,
  type MonthlyGSTReport,
  type NotificationReceipt,
  type OfflineConflict,
  type PaymentConfig,
  type PaymentSession,
  type ProfitBreakdownReport,
  type PurchaseBill,
  type CustomerOrder,
  type PublicShopItem,
  type PublicShopSummary,
  type RoleDefinition,
  type SaleInvoice,
  type StockMovement,
  type StockTransfer,
  type Supplier,
  type SupplierPayment,
  type SupportConsent,
  type Tenant,
  type TenantBranding,
  type UserMember
} from "@khata/shared-types";

export interface ApiClientConfig {
  baseUrl: string;
  getToken: () => string | null;
  getRefreshToken?: () => string | null;
  getDeviceId?: () => string | null;
  getTenantCode?: () => string | null;
  getBranchId?: () => string | null;
  onTokensRefreshed?: (session: AuthSession) => void;
  onUnauthorized?: () => void;
}

export class ApiError extends Error {
  public readonly status: number;
  public readonly bodyText: string;
  public readonly code?: string;

  constructor(status: number, bodyText: string, code?: string) {
    super(`API ${status}: ${bodyText}`);
    this.status = status;
    this.bodyText = bodyText;
    this.code = code;
  }
}

export function createTraceparent(): string {
  const cryptoObj = typeof globalThis !== "undefined" ? globalThis.crypto : undefined;
  if (cryptoObj && typeof cryptoObj.getRandomValues === "function") {
    const buf = new Uint8Array(24);
    cryptoObj.getRandomValues(buf);
    const toHex = (slice: Uint8Array) => Array.from(slice, (b) => b.toString(16).padStart(2, "0")).join("");
    return `00-${toHex(buf.subarray(0, 16))}-${toHex(buf.subarray(16, 24))}-01`;
  }
  const hex = (len: number) =>
    Array.from({ length: len }, () => Math.floor(Math.random() * 16).toString(16)).join("");
  return `00-${hex(32)}-${hex(16)}-01`;
}

export interface RequestOptions {
  idempotencyKey?: string;
  offlineOrigin?: boolean;
  skipAuthRefresh?: boolean;
}

export class ErpApiClient {
  private readonly cfg: ApiClientConfig;
  private refreshPromise: Promise<boolean> | null = null;

  constructor(cfg: ApiClientConfig) {
    this.cfg = cfg;
  }

  private buildHeaders(opts?: RequestOptions, includeContentType = true): Record<string, string> {
    const headers: Record<string, string> = {
      traceparent: createTraceparent()
    };
    if (includeContentType) {
      headers["Content-Type"] = "application/json";
    }
    const token = this.cfg.getToken();
    if (token) {
      headers.Authorization = `Bearer ${token}`;
    }
    const tenantCode = this.cfg.getTenantCode?.();
    if (tenantCode) {
      headers["X-Tenant-Code"] = tenantCode;
    }
    const branchId = this.cfg.getBranchId?.();
    if (branchId) {
      headers["X-Branch-ID"] = branchId;
    }
    if (opts?.idempotencyKey) {
      headers["Idempotency-Key"] = opts.idempotencyKey;
    }
    if (opts?.offlineOrigin) {
      headers["X-Offline-Origin"] = "true";
    }
    return headers;
  }

  private async tryRefresh(): Promise<boolean> {
    const refreshTok = this.cfg.getRefreshToken?.();
    if (!refreshTok) return false;
    if (!this.refreshPromise) {
      this.refreshPromise = (async () => {
        try {
          const deviceId = this.cfg.getDeviceId?.() || "web-browser";
          const res = await fetch(`${this.cfg.baseUrl}/api/v1/auth/refresh`, {
            method: "POST",
            headers: { "Content-Type": "application/json", traceparent: createTraceparent() },
            body: JSON.stringify({ refresh_token: refreshTok, device_id: deviceId })
          });
          if (!res.ok) return false;
          const raw = (await res.json()) as LoginResponse;
          const sess = normalizeAuthSession(raw);
          if (!sess.device_id) sess.device_id = deviceId;
          this.cfg.onTokensRefreshed?.(sess);
          return true;
        } catch {
          return false;
        } finally {
          this.refreshPromise = null;
        }
      })();
    }
    return this.refreshPromise;
  }

  private async request(path: string, init: RequestInit, opts?: RequestOptions): Promise<Response> {
    const url = `${this.cfg.baseUrl}${path}`;
    const isForm = typeof FormData !== "undefined" && init.body instanceof FormData;
    const includeJsonCT = init.body !== undefined && !isForm;
    let res = await fetch(url, {
      ...init,
      headers: { ...this.buildHeaders(opts, includeJsonCT), ...(init.headers as Record<string, string>) }
    });
    if (res.status === 401 && !opts?.skipAuthRefresh) {
      const refreshed = await this.tryRefresh();
      if (refreshed) {
        res = await fetch(url, {
          ...init,
          headers: { ...this.buildHeaders(opts, includeJsonCT), ...(init.headers as Record<string, string>) }
        });
      } else {
        this.cfg.onUnauthorized?.();
      }
    }
    if (!res.ok) {
      const errText = await res.text();
      let code: string | undefined;
      try {
        code = (JSON.parse(errText) as { code?: string }).code;
      } catch {
        // raw text fallback
      }
      throw new ApiError(res.status, errText, code);
    }
    return res;
  }

  async get<TRes>(path: string, opts?: RequestOptions): Promise<TRes> {
    const res = await this.request(path, { method: "GET" }, opts);
    return (await res.json()) as TRes;
  }

  async mutate<TReq, TRes>(
    path: string,
    body: TReq,
    idempotencyKey: string,
    method: "POST" | "PUT" | "PATCH" = "POST",
    opts?: Omit<RequestOptions, "idempotencyKey">
  ): Promise<TRes> {
    const res = await this.request(
      path,
      { method, body: JSON.stringify(body) },
      { ...opts, idempotencyKey }
    );
    if (res.status === 204) return undefined as TRes;
    return (await res.json()) as TRes;
  }

  async downloadBlob(path: string): Promise<Blob> {
    const res = await this.request(path, { method: "GET" });
    return await res.blob();
  }

  // Domain API wrappers matching Gateway BFF routes
  resolveTenant(params: { domain?: string; code?: string }) {
    const qs = new URLSearchParams();
    if (params.domain) qs.set("domain", params.domain);
    if (params.code) qs.set("code", params.code);
    return this.get<Tenant>(`/api/v1/tenants/resolve?${qs.toString()}`, { skipAuthRefresh: true });
  }

  async login(body: { identifier: string; password: string; tenant_code?: string; mfa_code?: string; device_id?: string }) {
    const devId = body.device_id || this.cfg.getDeviceId?.() || "web-browser";
    const raw = await this.mutate<typeof body, LoginResponse>(
      "/api/v1/auth/login",
      { ...body, device_id: devId },
      `login-${Date.now()}`,
      "POST",
      { skipAuthRefresh: true }
    );
    const sess = normalizeAuthSession(raw);
    if (!sess.device_id) sess.device_id = devId;
    return sess;
  }

  async uploadOnboardMedia(file: Blob | File, scope: "shop" | "onboarding" = "shop"): Promise<MediaUploadResult> {
    const form = new FormData();
    form.append("file", file, file instanceof File ? file.name : "shop.jpg");
    form.append("scope", scope);
    const res = await this.request(
      "/api/v1/auth/onboard-media",
      { method: "POST", body: form },
      { skipAuthRefresh: true }
    );
    return (await res.json()) as MediaUploadResult;
  }

  async uploadMedia(file: Blob | File, scope: "shop" | "items" = "items"): Promise<MediaUploadResult> {
    const form = new FormData();
    form.append("file", file, file instanceof File ? file.name : `${scope}.jpg`);
    form.append("scope", scope);
    const res = await this.request("/api/v1/media/upload", { method: "POST", body: form });
    return (await res.json()) as MediaUploadResult;
  }

  async onboardBusiness(body: {
    email: string;
    phone: string;
    password: string;
    company_name: string;
    state_code: string;
    postal_code?: string;
    city?: string;
    gstin?: string;
    gst_regime?: string;
    custom_domain?: string;
    shop_image_url?: string;
    device_id?: string;
  }) {
    const devId = body.device_id || this.cfg.getDeviceId?.() || "web-onboard";
    const raw = await this.mutate<typeof body, LoginResponse>(
      "/api/v1/auth/onboard",
      { ...body, device_id: devId },
      `onb-${Date.now()}`,
      "POST",
      { skipAuthRefresh: true }
    );
    const sess = normalizeAuthSession(raw);
    if (!sess.device_id) sess.device_id = devId;
    return sess;
  }

  async logout(refreshToken?: string): Promise<void> {
    try {
      await this.request(
        "/api/v1/auth/logout",
        {
          method: "POST",
          body: JSON.stringify({ refresh_token: refreshToken || "" })
        },
        { skipAuthRefresh: true }
      );
    } catch {
      // ignore network failure during best-effort logout
    }
  }

  async switchWorkspace(targetTenantId: string) {
    const raw = await this.mutate<{ target_tenant_id: string; device_id: string }, LoginResponse>(
      "/api/v1/auth/switch-workspace",
      { target_tenant_id: targetTenantId, device_id: "web-browser" },
      `switch-${Date.now()}`
    );
    return normalizeAuthSession(raw);
  }

  async setupWorkspace(
    setupToken: string,
    body: {
      action: "join" | "onboard" | "customer";
      tenant_code?: string;
      company_name?: string;
      name?: string;
      state_code?: string;
      postal_code?: string;
      city?: string;
      address?: string;
      gstin?: string;
      gst_regime?: string;
      shop_image_url?: string;
    }
  ): Promise<
    LoginResponse & {
      membership_status?: string;
      created?: boolean;
      tenant_id?: string;
      tenant_code?: string;
      company_name?: string;
    }
  > {
    const res = await this.request(
      "/api/v1/auth/setup-workspace",
      {
        method: "POST",
        headers: { Authorization: `Bearer ${setupToken}` },
        body: JSON.stringify(body)
      },
      { skipAuthRefresh: true, idempotencyKey: `setup-${Date.now()}` }
    );
    return (await res.json()) as LoginResponse & {
      membership_status?: string;
      created?: boolean;
      tenant_id?: string;
      tenant_code?: string;
      company_name?: string;
    };
  }

  // Hyperlocal Marketplace & Customer Order APIs
  listMarketplaceShops(params?: { postal_code?: string; q?: string }) {
    const qs = new URLSearchParams();
    if (params?.postal_code) qs.set("postal_code", params.postal_code);
    if (params?.q) qs.set("q", params.q);
    return this.get<{ shops: PublicShopSummary[] }>(`/api/v1/marketplace/shops?${qs.toString()}`, { skipAuthRefresh: true });
  }

  listShopItems(tenantCode: string) {
    return this.get<{ items: PublicShopItem[] }>(
      `/api/v1/marketplace/shops/${encodeURIComponent(tenantCode)}/items`,
      { skipAuthRefresh: true }
    );
  }

  getMarketplacePhoneStatus(phone: string) {
    const qs = new URLSearchParams({ phone });
    return this.get<{ verified: boolean; verified_phones?: string[] }>(
      `/api/v1/marketplace/phone-status?${qs.toString()}`,
      { skipAuthRefresh: true }
    );
  }

  sendMarketplacePhoneOTP(phone: string) {
    return this.mutate<
      { phone: string },
      { sent: boolean; phone: string; expires_in_seconds: number; dev_otp?: string }
    >("/api/v1/marketplace/phone-otp/send", { phone }, "", "POST", { skipAuthRefresh: true });
  }

  verifyMarketplacePhoneOTP(phone: string, otp: string) {
    return this.mutate<{ phone: string; otp: string }, { verified: boolean; phone: string; verified_phones?: string[] }>(
      "/api/v1/marketplace/phone-otp/verify",
      { phone, otp },
      "",
      "POST",
      { skipAuthRefresh: true }
    );
  }

  getMarketplacePaymentConfig() {
    return this.get<PaymentConfig>("/api/v1/marketplace/payment-config", { skipAuthRefresh: true });
  }

  verifyMarketplacePayment(body: {
    order_id: string;
    gateway_order_id: string;
    payment_id?: string;
    signature?: string;
  }) {
    return this.mutate<typeof body, { verified: boolean; trace_id?: string; order: CustomerOrder }>(
      "/api/v1/marketplace/payments/verify",
      body,
      "",
      "POST",
      { skipAuthRefresh: true }
    );
  }

  reportMarketplacePaymentFailure(body: {
    order_id: string;
    gateway_order_id?: string;
    payment_id?: string;
    method?: string;
    error_code?: string;
    error_reason?: string;
    error_source?: string;
    error_step?: string;
    error_description?: string;
  }) {
    return this.mutate<typeof body, { recorded: boolean; trace_id?: string; order: CustomerOrder }>(
      "/api/v1/marketplace/payments/failure",
      body,
      "",
      "POST",
      { skipAuthRefresh: true }
    );
  }

  retryMarketplaceOrderPayment(orderId: string, body?: { return_url?: string }) {
    return this.mutate<{ return_url?: string }, { order: CustomerOrder; payment_session: PaymentSession; trace_id?: string }>(
      `/api/v1/marketplace/orders/${encodeURIComponent(orderId)}/retry-payment`,
      body ?? {},
      "",
      "POST",
      { skipAuthRefresh: true }
    );
  }

  placeMarketplaceOrder(
    body: {
      tenant_code: string;
      branch_id?: string;
      customer_name: string;
      customer_phone: string;
      customer_email?: string;
      postal_code?: string;
      delivery_address?: string;
      fulfillment_type: "DELIVERY" | "PICKUP";
      payment_method: "PAY_ONLINE" | "PAY_ON_DELIVERY";
      online_payment_ref?: string;
      return_url?: string;
      otp?: string;
      items: { item_id: string; qty_milli: number }[];
    },
    idempotencyKey: string
  ) {
    return this.mutate<typeof body, CustomerOrder>("/api/v1/marketplace/orders", body, idempotencyKey, "POST", {
      skipAuthRefresh: true
    });
  }

  listMyMarketplaceOrders() {
    return this.get<{ orders: CustomerOrder[] }>("/api/v1/marketplace/orders", { skipAuthRefresh: true });
  }

  listStoreOrders() {
    return this.get<{ orders: CustomerOrder[] }>("/api/v1/orders");
  }

  updateStoreOrderStatus(
    orderId: string,
    body: {
      status?: string;
      extra_discount_paise?: number;
      discount_notes?: string;
      payment_status?: string;
      delivery_notes?: string;
    },
    idempotencyKey: string
  ) {
    return this.mutate<typeof body, CustomerOrder>(
      `/api/v1/orders/${encodeURIComponent(orderId)}/status`,
      body,
      idempotencyKey,
      "POST"
    );
  }

  invoiceStoreOrder(
    orderId: string,
    body: {
      extra_discount_paise?: number;
      line_discounts?: Record<string, number>;
      discount_notes?: string;
      payment_mode?: "DIGITAL" | "CASH";
      mark_delivered?: boolean;
    },
    idempotencyKey: string
  ) {
    return this.mutate<typeof body, { order: CustomerOrder; invoice: SaleInvoice }>(
      `/api/v1/orders/${encodeURIComponent(orderId)}/invoice`,
      body,
      idempotencyKey,
      "POST"
    );
  }

  getTenant(): Promise<Tenant> {
    return this.get<Tenant>("/api/v1/tenant/branding");
  }

  async getBranding(): Promise<TenantBranding> {
    const t = await this.get<Tenant>("/api/v1/tenant/branding");
    return normalizeTenantBranding(t);
  }

  async updateBranding(body: Partial<TenantBranding> & Record<string, unknown>, idempotencyKey: string): Promise<TenantBranding> {
    const t = await this.mutate<typeof body, Tenant>("/api/v1/tenant/branding", body, idempotencyKey, "PUT");
    return normalizeTenantBranding(t);
  }

  updateTenantSettings(body: Record<string, unknown>, idempotencyKey: string) {
    return this.mutate<typeof body, Tenant>("/api/v1/tenant/settings", body, idempotencyKey, "PATCH");
  }

  listBranches() {
    return this.get<{ branches: Branch[] }>("/api/v1/tenant/branches");
  }

  createBranch(
    body: {
      name: string;
      state_code: string;
      address?: string;
      manager_user_id?: string;
      manager_name?: string;
      manager_email?: string;
    },
    idempotencyKey: string
  ) {
    return this.mutate<typeof body, Branch>("/api/v1/tenant/branches", body, idempotencyKey, "POST");
  }

  updateBranchManager(
    branchId: string,
    body: { manager_user_id: string; manager_name?: string; manager_email?: string },
    idempotencyKey: string
  ) {
    return this.mutate<typeof body, Branch>(`/api/v1/tenant/branches/${branchId}`, body, idempotencyKey, "PATCH");
  }

  listMembers() {
    return this.get<{ members: UserMember[]; next_cursor?: string; has_more?: boolean }>("/api/v1/iam/members");
  }

  inviteMember(
    body: { tenant_id?: string; company_name?: string; email?: string; phone?: string; user_id?: string; role_name: string; branch_ids: string[]; password?: string },
    key: string
  ) {
    return this.mutate<typeof body, UserMember>("/api/v1/iam/members", body, key, "POST");
  }

  setMemberStatus(userId: string, status: "ACTIVE" | "SUSPENDED", key: string) {
    return this.mutate<{ status: string }, UserMember>(`/api/v1/iam/members/${userId}/status`, { status }, key, "PATCH");
  }

  revokeUserSessions(userId: string, key: string) {
    return this.mutate<Record<string, never>, void>(`/api/v1/iam/users/${encodeURIComponent(userId)}/revoke`, {}, key, "POST");
  }

  listRoles() {
    return this.get<{ roles: RoleDefinition[] }>("/api/v1/iam/roles");
  }

  createRole(body: { name: string; permissions: string[] }, key: string) {
    return this.mutate<typeof body, RoleDefinition>("/api/v1/iam/roles", body, key, "POST");
  }

  enrollMfa(key: string) {
    return this.mutate<Record<string, never>, { secret: string; otpauth_uri: string }>("/api/v1/auth/mfa/enroll", {}, key, "POST");
  }

  verifyMfa(code: string, key: string) {
    return this.mutate<{ code: string }, void>("/api/v1/auth/mfa/verify", { code }, key, "POST");
  }

  grantSupportConsent(body: { reason: string; duration_minutes: number }, key: string) {
    return this.mutate<{ reason: string; ttl_minutes: number }, SupportConsent>(
      "/api/v1/iam/support-consent",
      { reason: body.reason, ttl_minutes: body.duration_minutes },
      key,
      "POST"
    );
  }

  async assumeSupportSession(body: { consent_id: string; target_tenant_id: string }, key: string) {
    const raw = await this.mutate<typeof body, LoginResponse>("/api/v1/iam/support-sessions", body, key, "POST");
    return normalizeAuthSession(raw);
  }

  listItems(params?: { q?: string; barcode?: string; all_branches?: boolean; cursor?: string; limit?: number }) {
    const qs = new URLSearchParams();
    if (params?.q) qs.set("q", params.q);
    if (params?.barcode) qs.set("barcode", params.barcode);
    if (params?.all_branches) qs.set("all_branches", "true");
    if (params?.cursor) qs.set("cursor", params.cursor);
    if (params?.limit) qs.set("limit", String(params.limit));
    return this.get<{ items: InventoryItem[]; next_cursor?: string; has_more?: boolean }>(`/api/v1/inventory/items?${qs.toString()}`);
  }

  async listAllItems(params?: { q?: string; barcode?: string; all_branches?: boolean }): Promise<{ items: InventoryItem[] }> {
    const all: InventoryItem[] = [];
    let cursor = "";
    for (let page = 0; page < 50; page++) {
      const res = await this.listItems({ ...params, limit: 200, cursor: cursor || undefined });
      if (res.items?.length) all.push(...res.items);
      if (!res.next_cursor || res.next_cursor === cursor) break;
      cursor = res.next_cursor;
    }
    return { items: all };
  }

  createItem(
    body: {
      sku: string;
      barcode?: string;
      name: string;
      category?: string;
      hsn_code: string;
      tax_category?: string;
      gst_rate_bps: number;
      cess_bps?: number;
      uom: string;
      opening_stock_milli?: number;
      reorder_level_milli?: number;
      opening_cost_paise?: number;
      selling_price_paise: number;
      offer_label?: string;
      offer_discount_bps?: number;
      offer_discount_paise?: number;
      image_url?: string;
      tax_inclusive?: boolean;
    },
    key: string
  ) {
    return this.mutate<typeof body, InventoryItem>("/api/v1/inventory/items", body, key, "POST");
  }

  listMovements(params?: { item_id?: string; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (params?.item_id) qs.set("item_id", params.item_id);
    if (params?.limit) qs.set("limit", String(params.limit));
    if (params?.cursor) qs.set("cursor", params.cursor);
    return this.get<{ movements: StockMovement[]; next_cursor?: string; has_more?: boolean }>(
      `/api/v1/inventory/movements?${qs.toString()}`
    );
  }

  updateItem(itemId: string, body: Partial<InventoryItem>, key: string) {
    return this.mutate<typeof body, InventoryItem>(`/api/v1/inventory/items/${itemId}`, body, key, "PATCH");
  }

  adjustStock(body: { item_id: string; qty_delta_milli: number; type: string; reason_code: string }, key: string) {
    return this.mutate<typeof body, InventoryItem>("/api/v1/inventory/adjustments", body, key, "POST");
  }

  listTransfers(params?: { status?: string; all_branches?: boolean; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (params?.status) qs.set("status", params.status);
    if (params?.all_branches) qs.set("all_branches", "true");
    if (params?.limit) qs.set("limit", String(params.limit));
    if (params?.cursor) qs.set("cursor", params.cursor);
    return this.get<{ transfers: StockTransfer[]; next_cursor?: string; has_more?: boolean }>(
      `/api/v1/inventory/transfers?${qs.toString()}`
    );
  }

  createTransfer(
    body: {
      from_branch_id?: string;
      to_branch_id: string;
      notes?: string;
      lines: { item_id: string; qty_milli: number }[];
    },
    key: string
  ) {
    return this.mutate<typeof body, StockTransfer>("/api/v1/inventory/transfers", body, key, "POST");
  }

  receiveTransfer(transferId: string, key: string) {
    return this.mutate<Record<string, never>, StockTransfer>(
      `/api/v1/inventory/transfers/${encodeURIComponent(transferId)}/receive`,
      {},
      key,
      "POST"
    );
  }

  cancelTransfer(transferId: string, reason: string | undefined, key: string) {
    return this.mutate<{ reason?: string }, StockTransfer>(
      `/api/v1/inventory/transfers/${encodeURIComponent(transferId)}/cancel`,
      reason ? { reason } : {},
      key,
      "POST"
    );
  }

  listSuppliers() {
    return this.get<{ suppliers: Supplier[] }>("/api/v1/suppliers");
  }

  createSupplier(body: { name: string; phone: string; gstin?: string; state_code?: string }, key: string) {
    return this.mutate<typeof body, Supplier>("/api/v1/suppliers", body, key, "POST");
  }

  recordSupplierPayment(
    supplierId: string,
    body: { amount_paise: number; payment_mode: "CASH" | "BANK_UPI" | string; reference_no?: string; notes?: string },
    key: string
  ) {
    return this.mutate<typeof body, { supplier: Supplier; payment: SupplierPayment }>(
      `/api/v1/suppliers/${encodeURIComponent(supplierId)}/payments`,
      body,
      key,
      "POST"
    );
  }

  listPurchases(params?: { business_date?: string; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (params?.business_date) qs.set("business_date", params.business_date);
    if (params?.limit) qs.set("limit", String(params.limit));
    if (params?.cursor) qs.set("cursor", params.cursor);
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return this.get<{ purchases: PurchaseBill[]; next_cursor?: string; has_more?: boolean }>(`/api/v1/purchases${suffix}`);
  }

  createPurchase(
    body: {
      supplier_id: string;
      supplier_invoice_no: string;
      business_date?: string;
      buyer_state_code?: string;
      payment_mode?: string;
      lines: { item_id: string; qty_milli: number; unit_cost_paise: number }[];
    },
    key: string
  ) {
    return this.mutate<typeof body, PurchaseBill>("/api/v1/purchases", body, key, "POST");
  }

  listCustomers(qOrParams?: string | { q?: string; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (typeof qOrParams === "string") {
      if (qOrParams) qs.set("q", qOrParams);
    } else if (qOrParams) {
      if (qOrParams.q) qs.set("q", qOrParams.q);
      if (qOrParams.limit) qs.set("limit", String(qOrParams.limit));
      if (qOrParams.cursor) qs.set("cursor", qOrParams.cursor);
    }
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return this.get<{ customers: Customer[]; next_cursor?: string; has_more?: boolean }>(`/api/v1/khatabook/customers${suffix}`);
  }

  createCustomer(body: { name: string; phone: string; gstin?: string; state_code?: string; credit_limit_paise: number }, key: string) {
    return this.mutate<typeof body, Customer>("/api/v1/khatabook/customers", body, key, "POST");
  }

  updateCustomer(
    customerId: string,
    body: { name?: string; phone?: string; gstin?: string; state_code?: string; credit_limit_paise?: number },
    key: string
  ) {
    return this.mutate<typeof body, Customer>(
      `/api/v1/khatabook/customers/${encodeURIComponent(customerId)}`,
      body,
      key,
      "PATCH"
    );
  }

  postKhataEntry(
    body: {
      customer_id: string;
      direction: "DEBIT" | "CREDIT";
      source_type: string;
      amount_paise: number;
      payment_mode?: string;
      notes?: string;
      enforce_credit_limit?: boolean;
    },
    key: string,
    offlineOrigin = false
  ) {
    return this.mutate<typeof body, KhataEntry>("/api/v1/khatabook/entries", body, key, "POST", { offlineOrigin });
  }

  getCustomerLedger(customerId: string, params?: { from?: string; to?: string; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (params?.from) qs.set("from", params.from);
    if (params?.to) qs.set("to", params.to);
    if (params?.limit) qs.set("limit", String(params.limit));
    if (params?.cursor) qs.set("cursor", params.cursor);
    return this.get<{
      customer: Customer;
      entries: KhataEntry[];
      aging?: AgingSummary;
      current_balance_paise?: number;
      next_cursor?: string;
      has_more?: boolean;
    }>(`/api/v1/khatabook/customers/${customerId}/ledger?${qs.toString()}`);
  }

  reverseKhataEntry(entryId: string, reason: string, key: string) {
    return this.mutate<{ reason: string }, KhataEntry>(
      `/api/v1/khatabook/entries/${entryId}/reverse`,
      { reason },
      key,
      "POST"
    );
  }

  async listSales(businessDateOrParams?: string | { business_date?: string; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (typeof businessDateOrParams === "string") {
      if (businessDateOrParams) qs.set("business_date", businessDateOrParams);
    } else if (businessDateOrParams) {
      if (businessDateOrParams.business_date) qs.set("business_date", businessDateOrParams.business_date);
      if (businessDateOrParams.limit) qs.set("limit", String(businessDateOrParams.limit));
      if (businessDateOrParams.cursor) qs.set("cursor", businessDateOrParams.cursor);
    }
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    const res = await this.get<{ invoices?: SaleInvoice[]; sales?: SaleInvoice[]; next_cursor?: string; has_more?: boolean }>(
      `/api/v1/sales${suffix}`
    );
    return {
      sales: res.invoices ?? res.sales ?? [],
      next_cursor: res.next_cursor,
      has_more: res.has_more
    };
  }

  getSale(invoiceId: string) {
    return this.get<SaleInvoice>(`/api/v1/sales/${encodeURIComponent(invoiceId)}`);
  }

  createSale(body: Record<string, unknown>, key: string, offlineOrigin = false) {
    return this.mutate<typeof body, SaleInvoice>("/api/v1/sales", body, key, "POST", { offlineOrigin });
  }

  returnOrVoidSale(body: Record<string, unknown>, key: string) {
    return this.mutate<typeof body, Record<string, unknown>>("/api/v1/sales/returns", body, key, "POST");
  }

  listShifts() {
    return this.get<{ shifts: CashShift[] }>("/api/v1/sales/shifts");
  }

  openShift(openingFloatPaise: number, key: string) {
    return this.mutate<{ opening_float_paise: number }, CashShift>("/api/v1/sales/shifts/open", { opening_float_paise: openingFloatPaise }, key, "POST");
  }

  closeShift(shiftId: string, countedCashPaise: number, key: string) {
    return this.mutate<{ counted_cash_paise: number }, CashShift>(
      `/api/v1/sales/shifts/${shiftId}/close`,
      { counted_cash_paise: countedCashPaise },
      key,
      "POST"
    );
  }

  listOfflineConflicts() {
    return this.get<{ conflicts: OfflineConflict[] }>("/api/v1/sales/offline-conflicts");
  }

  resolveOfflineConflict(conflictId: string, note: string, key: string) {
    return this.mutate<{ note: string }, OfflineConflict>(
      `/api/v1/sales/offline-conflicts/${conflictId}/resolve`,
      { note },
      key,
      "POST"
    );
  }

  listExpenses(businessDateOrParams?: string | { business_date?: string; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (typeof businessDateOrParams === "string") {
      if (businessDateOrParams) qs.set("business_date", businessDateOrParams);
    } else if (businessDateOrParams) {
      if (businessDateOrParams.business_date) qs.set("business_date", businessDateOrParams.business_date);
      if (businessDateOrParams.limit) qs.set("limit", String(businessDateOrParams.limit));
      if (businessDateOrParams.cursor) qs.set("cursor", businessDateOrParams.cursor);
    }
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return this.get<{ expenses: Expense[]; next_cursor?: string; has_more?: boolean }>(`/api/v1/expenses${suffix}`);
  }

  recordExpense(body: { business_date?: string; category: string; description: string; amount_paise: number; payment_mode: string }, key: string) {
    return this.mutate<typeof body, Expense>("/api/v1/expenses", body, key, "POST");
  }

  closeDayEod(body: Record<string, unknown>, key: string) {
    return this.mutate<typeof body, DailyEODSnapshot>("/api/v1/reports/eod/close", body, key, "POST");
  }

  getEodSnapshot(businessDate: string) {
    return this.get<DailyEODSnapshot>(`/api/v1/reports/eod?business_date=${encodeURIComponent(businessDate)}`);
  }

  getGstrSummary(businessDate: string) {
    return this.get<GSTRSummary>(`/api/v1/reports/gstr?business_date=${encodeURIComponent(businessDate)}`);
  }

  getMonthlyGstReport(month: string) {
    return this.get<MonthlyGSTReport>(`/api/v1/reports/gstr/monthly?month=${encodeURIComponent(month)}`);
  }

  getProfitBreakdown(businessDate: string) {
    return this.get<ProfitBreakdownReport>(`/api/v1/reports/profit?business_date=${encodeURIComponent(businessDate)}`);
  }

  listAuditEvents(params?: { entity_type?: string; txn_id?: string; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (params?.entity_type) qs.set("entity_type", params.entity_type);
    if (params?.txn_id) qs.set("txn_id", params.txn_id);
    if (params?.limit) qs.set("limit", String(params.limit));
    if (params?.cursor) qs.set("cursor", params.cursor);
    return this.get<{ events: AuditEvent[]; count: number; next_cursor?: string; has_more?: boolean }>(
      `/api/v1/audit/events?${qs.toString()}`
    );
  }

  verifyAuditChain() {
    return this.get<{ valid: boolean; checked: number; error?: string }>("/api/v1/audit/verify");
  }

  archiveAuditEvents(businessDate?: string, key = `worm-${Date.now()}`) {
    const qs = businessDate ? `?business_date=${encodeURIComponent(businessDate)}` : "";
    return this.mutate<Record<string, never>, { archive_uri: string; archived_events: number }>(
      `/api/v1/audit/archive${qs}`,
      {},
      key,
      "POST"
    );
  }

  sendReminder(body: { channel: "IN_APP" | "WHATSAPP" | "SMS" | "EMAIL"; recipient: string; customer_id: string; message: string }, key: string) {
    return this.mutate<typeof body, NotificationReceipt>("/api/v1/notifications/reminders", body, key, "POST");
  }

  listNotifications(channelOrParams?: string | { channel?: string; limit?: number; cursor?: string }) {
    const qs = new URLSearchParams();
    if (typeof channelOrParams === "string") {
      if (channelOrParams) qs.set("channel", channelOrParams);
    } else if (channelOrParams) {
      if (channelOrParams.channel) qs.set("channel", channelOrParams.channel);
      if (channelOrParams.limit) qs.set("limit", String(channelOrParams.limit));
      if (channelOrParams.cursor) qs.set("cursor", channelOrParams.cursor);
    }
    const suffix = qs.toString() ? `?${qs.toString()}` : "";
    return this.get<{ notifications: NotificationReceipt[]; next_cursor?: string; has_more?: boolean }>(
      `/api/v1/notifications${suffix}`
    );
  }

  listPlatformTenants() {
    return this.get<{ tenants: Tenant[] }>("/api/v1/platform/tenants");
  }

  createPlatformTenant(
    body: { company_name: string; state_code: string; gstin?: string; gst_regime?: string; custom_domain?: string; plan_tier?: string },
    key: string
  ) {
    return this.mutate<typeof body, Tenant>("/api/v1/platform/tenants", body, key, "POST");
  }

  updatePlatformTenantStatus(tenantId: string, status: "ACTIVE" | "SUSPENDED", key: string) {
    return this.mutate<{ status: string }, Tenant>(`/api/v1/platform/tenants/${tenantId}/status`, { status }, key, "PATCH");
  }

  updatePlatformTenantPlan(
    tenantId: string,
    body: {
      tier: string;
      slab_label?: string;
      monthly_rate_paise: number;
      annual_rate_paise?: number;
      extra_branch_rate_paise?: number;
      max_users: number;
      max_skus: number;
      max_branches?: number;
      features?: string[];
    },
    key: string
  ) {
    return this.mutate<typeof body, Tenant>(`/api/v1/platform/tenants/${tenantId}/plan`, body, key, "PATCH");
  }

  getPlatformConfig() {
    return this.get<import("@khata/shared-types").PlatformConfig>("/api/v1/platform/config");
  }

  updatePlatformConfig(
    body: {
      default_max_branches: number;
      enforce_global_branch_limit?: boolean;
      slabs?: import("@khata/shared-types").PricingSlab[];
    },
    key: string
  ) {
    return this.mutate<typeof body, import("@khata/shared-types").PlatformConfig>("/api/v1/platform/config", body, key, "PUT");
  }
}
