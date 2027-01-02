"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  formatPaiseINR,
  generateIdempotencyKey,
  sanitizeMediaUrl,
  type AuditEvent,
  type Branch,
  type Customer,
  type InventoryItem,
  type OfflineConflict,
  type ProfitBreakdownReport,
  type PurchaseBill,
  type RoleDefinition,
  type SaleInvoice,
  type Tenant,
  type UserMember
} from "@khata/shared-types";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErpAppShell } from "../../components/ErpAppShell";
import { ImageUploadField } from "../../components/ImageUploadField";
import { MfaEnrollmentCard } from "../../components/MfaEnrollmentCard";
import {
  KpiCard,
  OperationalWatchlistCard,
  PaymentMixCard,
  RevenueGrowthChart
} from "../../components/AdminAnalytics";
import {
  CustomersDetailTable,
  DetailPopupModal,
  InventorySkusDetailTable,
  InvoicesDetailTable,
  SummaryStrip
} from "../../components/DashboardDetailModal";
import { useAuth } from "../../context/AuthContext";
import { formatFriendlyError } from "../../lib/errors";

type AdminTab = "overview" | "team" | "plan" | "settings" | "security";
type AdminPopupCard =
  | "staff"
  | "branches"
  | "plan"
  | "revenue"
  | "khata_due"
  | "invoices"
  | "products"
  | "customers";

interface BrandingSnapshot {
  companyName: string;
  primaryHex: string;
  secondaryHex: string;
  accentHex: string;
  shopImageUrl?: string;
  logoLightUrl?: string;
  invoiceHeader?: string;
  invoiceFooter?: string;
}

const DEFAULT_THEME_COLORS = {
  primaryHex: "#0F766E",
  secondaryHex: "#1E293B",
  accentHex: "#F59E0B"
};

function CollapsibleCard({
  title,
  badge,
  subtitle,
  defaultOpen = false,
  children
}: {
  title: string;
  badge?: React.ReactNode;
  subtitle?: string;
  defaultOpen?: boolean;
  children: React.ReactNode;
}) {
  const [open, setOpen] = useState(defaultOpen);
  return (
    <div className="kh-card" style={{ marginBottom: 16 }}>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        style={{
          width: "100%",
          background: "transparent",
          border: "none",
          padding: 0,
          cursor: "pointer",
          display: "flex",
          justifyContent: "space-between",
          alignItems: "center",
          gap: 10,
          textAlign: "left",
          color: "var(--brand-text)"
        }}
      >
        <div style={{ minWidth: 0 }}>
          <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
            <h3 style={{ margin: 0, fontSize: 16 }}>{title}</h3>
            {badge}
          </div>
          {subtitle && (
            <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 3 }}>{subtitle}</div>
          )}
        </div>
        <span className="kh-badge" style={{ flexShrink: 0 }}>
          {open ? "▾ Hide" : "▸ Configure"}
        </span>
      </button>
      {open && <div style={{ marginTop: 14, paddingTop: 14, borderTop: "1px solid var(--brand-border)" }}>{children}</div>}
    </div>
  );
}

const ALL_PERMISSIONS = [
  "inventory:item:read",
  "inventory:item:create",
  "inventory:item:update",
  "inventory:stock:adjust",
  "inventory:purchase:create",
  "inventory:supplier:manage",
  "sales:invoice:create",
  "sales:invoice:read",
  "sales:shift:manage",
  "sales:return:create",
  "offline:conflict:resolve",
  "khatabook:customer:read",
  "khatabook:entry:create",
  "expenses:entry:read",
  "expenses:entry:create",
  "reports:sales:read",
  "reports:profit:read",
  "audit:log:read",
  "tenant:admin:manage"
];

function QuotaMeter({ label, used, limit }: { label: string; used: number; limit: number }) {
  const safeLimit = limit > 0 ? limit : Math.max(used, 1);
  const pct = Math.min(100, Math.round((used / safeLimit) * 100));
  const barColor = pct >= 90 ? "var(--brand-danger)" : pct >= 70 ? "#F59E0B" : "var(--brand-primary)";
  return (
    <div style={{ marginBottom: 12 }}>
      <div style={{ display: "flex", justifyContent: "space-between", fontSize: 12, marginBottom: 4 }}>
        <span style={{ fontWeight: 600 }}>{label}</span>
        <span style={{ color: "var(--brand-muted)" }}>
          <strong>{used}</strong> / {limit > 0 ? limit : "∞"} ({limit > 0 ? `${pct}%` : "Unlimited"})
        </span>
      </div>
      <div style={{ height: 8, borderRadius: 999, background: "#E2E8F0", overflow: "hidden" }}>
        <div style={{ width: `${limit > 0 ? pct : 25}%`, height: "100%", background: barColor, borderRadius: 999 }} />
      </div>
    </div>
  );
}

export default function AdminPage() {
  const { api, session, branding, setBranding, branches, refreshTenantContext } = useAuth();
  const [tab, setTab] = useState<AdminTab>("overview");
  const [activePopup, setActivePopup] = useState<AdminPopupCard | null>(null);
  const [tenant, setTenant] = useState<Tenant | null>(null);
  const [members, setMembers] = useState<UserMember[]>([]);
  const [roles, setRoles] = useState<RoleDefinition[]>([]);
  const [items, setItems] = useState<InventoryItem[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [sales, setSales] = useState<SaleInvoice[]>([]);
  const [purchases, setPurchases] = useState<PurchaseBill[]>([]);
  const [conflicts, setConflicts] = useState<OfflineConflict[]>([]);
  const [auditEvents, setAuditEvents] = useState<AuditEvent[]>([]);
  const [todayProfit, setTodayProfit] = useState<ProfitBreakdownReport | null>(null);
  const [lastSyncedAt, setLastSyncedAt] = useState("");
  const [loading, setLoading] = useState(false);
  const [confirmAction, setConfirmAction] = useState<{
    title: string;
    message: string;
    confirmLabel: string;
    danger?: boolean;
    run: () => Promise<void>;
  } | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);

  // Team search & filter
  const [memberQuery, setMemberQuery] = useState("");
  const [memberRoleFilter, setMemberRoleFilter] = useState("ALL");

  // Branding state
  const [companyName, setCompanyName] = useState(branding.companyName);
  const [primaryHex, setPrimaryHex] = useState(branding.primaryHex);
  const [secondaryHex, setSecondaryHex] = useState(branding.secondaryHex);
  const [accentHex, setAccentHex] = useState(branding.accentHex);
  const [shopImageUrl, setShopImageUrl] = useState(branding.shopImageUrl || "");
  const [logoLightUrl, setLogoLightUrl] = useState(branding.logoLightUrl || "");
  const [invoiceHeader, setInvoiceHeader] = useState(branding.invoiceHeader || "");
  const [invoiceFooter, setInvoiceFooter] = useState(branding.invoiceFooter || "");
  const [previousBranding, setPreviousBranding] = useState<BrandingSnapshot | null>(null);
  const [brandingBusy, setBrandingBusy] = useState(false);

  // Tax & operational settings
  const [gstRegime, setGstRegime] = useState("REGULAR");
  const [gstin, setGstin] = useState("");
  const [legalName, setLegalName] = useState("");
  const [taxStateCode, setTaxStateCode] = useState("27");
  const [taxPostalCode, setTaxPostalCode] = useState("");
  const [gstEnabled, setGstEnabled] = useState(true);
  const [taxInclusiveRetail, setTaxInclusiveRetail] = useState(false);
  const [enableRoundOff, setEnableRoundOff] = useState(true);
  const [negStockPolicy, setNegStockPolicy] = useState("ALLOW_AND_FLAG_RECONCILIATION");
  const [refundPrecedence, setRefundPrecedence] = useState("KHATA_FIRST");
  const [eodCutoffHour, setEodCutoffHour] = useState("23");

  // Custom role creation
  const [newRoleName, setNewRoleName] = useState("");
  const [newRolePerms, setNewRolePerms] = useState<string[]>(["inventory:item:read", "sales:invoice:read"]);

  // Branch & Staff forms
  const [branchName, setBranchName] = useState("");
  const [branchState, setBranchState] = useState("27");
  const [branchManagerId, setBranchManagerId] = useState("");
  const [inviteEmail, setInviteEmail] = useState("");
  const [invitePhone, setInvitePhone] = useState("");
  const [invitePassword, setInvitePassword] = useState("");
  const [inviteRole, setInviteRole] = useState("CASHIER");
  const [inviteBranchId, setInviteBranchId] = useState("*");
  const [supportReason, setSupportReason] = useState("");
  const [staffRecipient, setStaffRecipient] = useState("ALL");
  const [staffMessage, setStaffMessage] = useState("");
  const [msg, setMsg] = useState("");

  useEffect(() => {
    setCompanyName(branding.companyName);
    setPrimaryHex(branding.primaryHex);
    setSecondaryHex(branding.secondaryHex);
    setAccentHex(branding.accentHex);
    setShopImageUrl(branding.shopImageUrl || "");
    setLogoLightUrl(branding.logoLightUrl || "");
    setInvoiceHeader(branding.invoiceHeader || "");
    setInvoiceFooter(branding.invoiceFooter || "");
  }, [branding]);

  useEffect(() => {
    if (!session?.tenant_id || typeof window === "undefined") return;
    try {
      const raw = window.localStorage.getItem(`khata_prev_branding_${session.tenant_id}`);
      if (raw) setPreviousBranding(JSON.parse(raw) as BrandingSnapshot);
    } catch {
      // ignore invalid stored snapshot
    }
  }, [session?.tenant_id]);

  async function saveBrandingSnapshot(next: BrandingSnapshot, label: string, recordPrevious: boolean) {
    setBrandingBusy(true);
    try {
      if (recordPrevious) {
        const snapshot: BrandingSnapshot = {
          companyName: branding.companyName,
          primaryHex: branding.primaryHex,
          secondaryHex: branding.secondaryHex,
          accentHex: branding.accentHex,
          shopImageUrl: branding.shopImageUrl,
          logoLightUrl: branding.logoLightUrl,
          invoiceHeader: branding.invoiceHeader,
          invoiceFooter: branding.invoiceFooter
        };
        setPreviousBranding(snapshot);
        if (session?.tenant_id && typeof window !== "undefined") {
          window.localStorage.setItem(`khata_prev_branding_${session.tenant_id}`, JSON.stringify(snapshot));
        }
      }
      await api.updateBranding(
        {
          ...(tenant?.branding || {}),
          company_name: next.companyName.trim() || branding.companyName,
          primary_hex: next.primaryHex,
          secondary_hex: next.secondaryHex,
          accent_hex: next.accentHex,
          shop_image_url: (next.shopImageUrl ?? "").trim(),
          logo_light_url: (next.logoLightUrl ?? "").trim(),
          invoice_header: (next.invoiceHeader ?? "").trim(),
          invoice_footer: (next.invoiceFooter ?? "").trim()
        },
        generateIdempotencyKey("brd")
      );
      setBranding({
        ...branding,
        companyName: next.companyName.trim() || branding.companyName,
        primaryHex: next.primaryHex,
        secondaryHex: next.secondaryHex,
        accentHex: next.accentHex,
        shopImageUrl: (next.shopImageUrl ?? "").trim() || undefined,
        logoLightUrl: (next.logoLightUrl ?? "").trim() || undefined,
        invoiceHeader: (next.invoiceHeader ?? "").trim() || undefined,
        invoiceFooter: (next.invoiceFooter ?? "").trim() || undefined
      });
      setCompanyName(next.companyName.trim() || branding.companyName);
      setPrimaryHex(next.primaryHex);
      setSecondaryHex(next.secondaryHex);
      setAccentHex(next.accentHex);
      setShopImageUrl((next.shopImageUrl ?? "").trim());
      setLogoLightUrl((next.logoLightUrl ?? "").trim());
      setInvoiceHeader((next.invoiceHeader ?? "").trim());
      setInvoiceFooter((next.invoiceFooter ?? "").trim());
      setMsg(label);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to update branding");
    } finally {
      setBrandingBusy(false);
    }
  }

  const loadAdminData = useCallback(async () => {
    if (!session?.access_token) return;
    setLoading(true);
    const today = new Date().toISOString().slice(0, 10);
    try {
      const [mRes, rRes, tRes, iRes, cRes, sRes, pRes, confRes, repRes, audRes] = await Promise.allSettled([
        api.listMembers(),
        api.listRoles(),
        api.getTenant(),
        api.listAllItems(),
        api.listCustomers(),
        api.listSales(),
        api.listPurchases(),
        api.listOfflineConflicts(),
        api.getProfitBreakdown(today),
        api.listAuditEvents()
      ]);
      if (mRes.status === "fulfilled") setMembers(mRes.value.members || []);
      if (rRes.status === "fulfilled") setRoles(rRes.value.roles || []);
      if (iRes.status === "fulfilled") setItems(iRes.value.items || []);
      if (cRes.status === "fulfilled") setCustomers(cRes.value.customers || []);
      if (sRes.status === "fulfilled") setSales(sRes.value.sales || []);
      if (pRes.status === "fulfilled") setPurchases(pRes.value.purchases || []);
      if (confRes.status === "fulfilled") setConflicts(confRes.value.conflicts || []);
      if (repRes.status === "fulfilled") setTodayProfit(repRes.value);
      if (audRes.status === "fulfilled") setAuditEvents((audRes.value.events || []).slice(0, 20));
      if (tRes.status === "fulfilled") {
        const t = tRes.value;
        setTenant(t);
        if (t.tax_profile) {
          setGstRegime(t.tax_profile.gst_regime || "REGULAR");
          setGstin(t.tax_profile.gstin || "");
          setLegalName(t.tax_profile.legal_name || t.company_name || "");
          setTaxStateCode(t.tax_profile.state_code || "27");
          setTaxPostalCode(t.tax_profile.postal_code || "");
          setGstEnabled(Boolean(t.tax_profile.gst_enabled));
          setTaxInclusiveRetail(Boolean(t.tax_profile.tax_inclusive_retail));
          setEnableRoundOff(Boolean(t.tax_profile.enable_round_off));
        }
        if (t.settings) {
          setNegStockPolicy(t.settings.negative_stock_policy || "ALLOW_AND_FLAG_RECONCILIATION");
          setRefundPrecedence(t.settings.split_refund_precedence || "KHATA_FIRST");
          if (t.settings.eod_cutoff_hour !== undefined) setEodCutoffHour(String(t.settings.eod_cutoff_hour));
        }
      }
      setLastSyncedAt(new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }));
    } finally {
      setLoading(false);
    }
  }, [api, session]);

  useEffect(() => {
    void loadAdminData();
  }, [loadAdminData]);

  const metrics = useMemo(() => {
    const todayIso = new Date().toISOString().slice(0, 10);
    const activeMembers = members.filter((m) => m.status === "ACTIVE").length;
    const suspendedMembers = members.length - activeMembers;
    const activeSkus = items.filter((it) => it.active !== false).length;
    const lowStockSkus = items.filter((it) => it.current_stock_milli <= it.reorder_level_milli).length;
    const inventoryValPaise = items.reduce(
      (sum, it) => sum + Math.round((Math.max(0, it.current_stock_milli) * (it.wac_cost_paise || 0)) / 1000),
      0
    );

    const finalizedSales = sales.filter((s) => s.status !== "VOIDED" && s.status !== "FULL_RETURN");
    const totalRevenuePaise = finalizedSales.reduce((s, inv) => s + (inv.grand_total_paise || 0), 0);
    const totalGrossProfitPaise = finalizedSales.reduce((s, inv) => s + (inv.gross_profit_paise || 0), 0);
    const todayOrdersCount = finalizedSales.filter((s) => (s.business_date || s.created_at || "").startsWith(todayIso)).length;
    const returnedOrVoided = sales.length - finalizedSales.length;
    const avgOrderPaise = finalizedSales.length > 0 ? Math.round(totalRevenuePaise / finalizedSales.length) : 0;

    const totalKhataDuePaise = customers.reduce((s, c) => s + Math.max(0, c.current_balance_paise || 0), 0);
    const creditAccountsCount = customers.filter((c) => (c.current_balance_paise || 0) > 0).length;
    const totalCreditLimitPaise = customers.reduce((s, c) => s + (c.credit_limit_paise || 0), 0);

    const planTier = tenant?.plan?.tier || "STANDARD";
    const slabLabel = tenant?.plan?.slab_label || planTier;
    const monthlyRatePaise = tenant?.plan?.monthly_rate_paise ?? 99900;
    const extraBranchRatePaise = tenant?.plan?.extra_branch_rate_paise ?? 0;
    const maxUsers = tenant?.plan?.max_users ?? tenant?.quota?.max_users ?? 0;
    const maxSkus = tenant?.plan?.max_skus ?? tenant?.quota?.max_skus ?? 0;
    const maxBranches = tenant?.plan?.max_branches ?? tenant?.quota?.max_branches ?? 0;
    const grossMarginPct =
      totalRevenuePaise > 0 ? ((totalGrossProfitPaise / totalRevenuePaise) * 100).toFixed(1) : "0.0";

    return {
      activeMembers,
      suspendedMembers,
      activeSkus,
      lowStockSkus,
      inventoryValPaise,
      totalRevenuePaise,
      totalGrossProfitPaise,
      todayOrdersCount,
      returnedOrVoided,
      avgOrderPaise,
      totalKhataDuePaise,
      creditAccountsCount,
      totalCreditLimitPaise,
      planTier,
      slabLabel,
      monthlyRatePaise,
      extraBranchRatePaise,
      maxUsers,
      maxSkus,
      maxBranches,
      grossMarginPct
    };
  }, [members, items, sales, customers, tenant]);

  const customerMap = useMemo(() => new Map(customers.map((c) => [c.customer_id, c])), [customers]);

  const isPlatformOwner = Boolean(
    session?.is_platform_manager ||
      session?.role_name === "SOFTWARE_MANAGER" ||
      session?.role_name === "PLATFORM_MANAGER"
  );

  const roleOptions = useMemo(
    () => Array.from(new Set(["TENANT_ADMIN", "INVENTORY_MANAGER", "CASHIER", "ACCOUNTANT", ...roles.map((r) => r.name)])),
    [roles]
  );

  const assignableRoles = useMemo(
    () =>
      Array.from(
        new Set([
          ...(isPlatformOwner ? ["TENANT_ADMIN"] : []),
          "INVENTORY_MANAGER",
          "CASHIER",
          "ACCOUNTANT",
          ...roles.map((r) => r.name).filter((rn) => rn !== "TENANT_ADMIN")
        ])
      ),
    [roles, isPlatformOwner]
  );

  const filteredMembers = useMemo(() => {
    const q = memberQuery.trim().toLowerCase();
    return members.filter((m) => {
      if (memberRoleFilter !== "ALL" && m.role_name !== memberRoleFilter) return false;
      if (!q) return true;
      return (
        (m.email || "").toLowerCase().includes(q) ||
        (m.phone || "").toLowerCase().includes(q) ||
        m.user_id.toLowerCase().includes(q) ||
        m.role_name.toLowerCase().includes(q)
      );
    });
  }, [members, memberQuery, memberRoleFilter]);

  const tabs: { id: AdminTab; label: string }[] = [
    { id: "overview", label: "Overview" },
    { id: "team", label: `Team & RBAC (${members.length})` },
    { id: "plan", label: `Plan & Branches (${branches.length})` },
    { id: "settings", label: "Business & Tax Settings" },
    { id: "security", label: "Security & Activity" }
  ];

  return (
    <ErpAppShell todayProfitPaise={todayProfit?.summary.net_profit_paise}>
      <div
        className="kh-card"
        style={{
          marginBottom: 14,
          display: "flex",
          justifyContent: "space-between",
          alignItems: "center",
          gap: 12,
          flexWrap: "wrap"
        }}
      >
        <div>
          <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
            <h2 style={{ margin: 0, fontSize: 20 }}>Tenant Admin Portal</h2>
            <span className="kh-badge" style={{ background: "#DCFCE7", color: "#166534" }}>
              {tenant?.status || "ACTIVE"}
            </span>
            <span className="kh-badge" style={{ background: "#FEF3C7", color: "#92400E" }}>
              Plan: {metrics.planTier}
            </span>
          </div>
          <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 4 }}>
            Manage staff access, store quotas, GST settings, branding, and live business health for{" "}
            <strong>{branding.companyName}</strong>
            {lastSyncedAt ? ` • Synced at ${lastSyncedAt}` : ""}
          </div>
        </div>
        <button type="button" className="kh-btn kh-btn-secondary" disabled={loading} onClick={() => void loadAdminData()}>
          {loading ? "Refreshing..." : "Refresh Dashboard"}
        </button>
      </div>

      <div className="kh-tab-bar">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            className={`kh-tab-btn ${tab === t.id ? "active" : ""}`}
            onClick={() => setTab(t.id)}
          >
            {t.label}
          </button>
        ))}
      </div>

      {msg && (
        <div
          className="kh-card"
          style={{
            marginBottom: 14,
            borderColor: "var(--brand-primary)",
            display: "flex",
            justifyContent: "space-between",
            alignItems: "center",
            gap: 10
          }}
        >
          <span style={{ fontSize: 13, fontWeight: 600 }}>{msg}</span>
          <button type="button" className="kh-btn kh-btn-secondary" style={{ padding: "4px 8px", fontSize: 11 }} onClick={() => setMsg("")}>
            Dismiss
          </button>
        </div>
      )}

      {tab === "overview" && (
        <>
          <section className="kh-grid-4" style={{ marginBottom: 16 }}>
            <KpiCard
              title="Active Staff Users"
              value={String(metrics.activeMembers)}
              subtitle={`${metrics.suspendedMembers} suspended • ${roleOptions.length} roles`}
              icon="users"
              subtitleColor="var(--brand-success)"
              selected={activePopup === "staff"}
              onClick={() => setActivePopup("staff")}
            />
            <KpiCard
              title="Store Branches"
              value={String(branches.length)}
              subtitle={metrics.maxBranches > 0 ? `${branches.length} of ${metrics.maxBranches} branch quota` : "Active locations"}
              icon="branches"
              valueColor="#2563EB"
              selected={activePopup === "branches"}
              onClick={() => setActivePopup("branches")}
            />
            <KpiCard
              title="Workspace Plan"
              value={metrics.planTier}
              subtitle={metrics.maxSkus > 0 ? `${items.length}/${metrics.maxSkus} SKUs • ${members.length}/${metrics.maxUsers || "∞"} Users` : "Active workspace"}
              icon="plan"
              valueColor="#D97706"
              selected={activePopup === "plan"}
              onClick={() => setActivePopup("plan")}
            />
            <KpiCard
              title="Total Sales Revenue"
              value={formatPaiseINR(metrics.totalRevenuePaise)}
              subtitle={`Profit: ${formatPaiseINR(metrics.totalGrossProfitPaise)} (${metrics.grossMarginPct}% margin)`}
              icon="revenue"
              subtitleColor="var(--brand-success)"
              selected={activePopup === "revenue"}
              onClick={() => setActivePopup("revenue")}
            />
            <KpiCard
              title="Unpaid Khata Credit"
              value={formatPaiseINR(metrics.totalKhataDuePaise)}
              subtitle={`${metrics.creditAccountsCount} customer(s) with pending dues`}
              icon="alert"
              valueColor={metrics.totalKhataDuePaise > 0 ? "#DC2626" : "var(--brand-text)"}
              selected={activePopup === "khata_due"}
              onClick={() => setActivePopup("khata_due")}
            />
            <KpiCard
              title="Total Sales Invoices"
              value={String(sales.length)}
              subtitle={`${metrics.todayOrdersCount} today • Avg ${formatPaiseINR(metrics.avgOrderPaise)} • ${metrics.returnedOrVoided} returned`}
              icon="orders"
              selected={activePopup === "invoices"}
              onClick={() => setActivePopup("invoices")}
            />
            <KpiCard
              title="Total Products (SKUs)"
              value={String(items.length)}
              subtitle={`${metrics.activeSkus} active • Stock Val: ${formatPaiseINR(metrics.inventoryValPaise)}`}
              icon="products"
              subtitleColor={metrics.lowStockSkus > 0 ? "#DC2626" : "var(--brand-muted)"}
              selected={activePopup === "products"}
              onClick={() => setActivePopup("products")}
            />
            <KpiCard
              title="Total Customers"
              value={String(customers.length)}
              subtitle={`Credit Limits Pool: ${formatPaiseINR(metrics.totalCreditLimitPaise)}`}
              icon="customers"
              selected={activePopup === "customers"}
              onClick={() => setActivePopup("customers")}
            />
          </section>

          <RevenueGrowthChart sales={sales} />

          <section className="kh-grid-2">
            <PaymentMixCard sales={sales} />
            <OperationalWatchlistCard items={items} customers={customers} purchases={purchases} conflicts={conflicts} />
          </section>
        </>
      )}

      {tab === "team" && (
        <>
          <div className="kh-card" style={{ marginBottom: 16 }}>
            <h3 style={{ marginTop: 0 }}>Team Members &amp; RBAC ({members.length})</h3>
            <p style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 0 }}>
              Enter Email + Password (8+ chars) to create a new staff account and assign a role, or enter an existing user&apos;s Email (leave Password blank) to assign/update their role.{" "}
              {!isPlatformOwner && (
                <strong>Only the application owner can create or manage TENANT_ADMIN accounts.</strong>
              )}
            </p>
            <form
              className="kh-form-row"
              style={{ marginBottom: 14 }}
              onSubmit={async (e) => {
                e.preventDefault();
                try {
                  const saved = await api.inviteMember(
                    {
                      email: inviteEmail.trim(),
                      phone: invitePhone.trim() || undefined,
                      password: invitePassword || undefined,
                      role_name: inviteRole,
                      branch_ids: [inviteBranchId || "*"]
                    },
                    generateIdempotencyKey("mem")
                  );
                  setInviteEmail("");
                  setInvitePhone("");
                  setInvitePassword("");
                  setInviteBranchId("*");
                  setMsg(`Assigned ${saved.email || saved.user_id} as ${saved.role_name}.`);
                  void loadAdminData();
                } catch (err) {
                  setMsg(err instanceof Error ? err.message : "Failed to create or assign member");
                }
              }}
            >
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Staff Email *</label>
                <input className="kh-input" type="email" placeholder="staff@store.in" value={inviteEmail} onChange={(e) => setInviteEmail(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Phone (optional)</label>
                <input className="kh-input" placeholder="10-digit mobile" value={invitePhone} onChange={(e) => setInvitePhone(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Password (8+ for new user)</label>
                <input className="kh-input" type="password" placeholder="Min 8 chars" value={invitePassword} onChange={(e) => setInvitePassword(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Role *</label>
                <select className="kh-select" value={inviteRole} onChange={(e) => setInviteRole(e.target.value)}>
                  {assignableRoles.map((rn) => (
                    <option key={rn} value={rn}>
                      {rn}
                    </option>
                  ))}
                </select>
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Branch Scope</label>
                <select className="kh-select" value={inviteBranchId} onChange={(e) => setInviteBranchId(e.target.value)}>
                  <option value="*">All Branches (*)</option>
                  {branches.map((b) => (
                    <option key={b.branch_id} value={b.branch_id}>
                      {b.name} ({b.state_code})
                    </option>
                  ))}
                </select>
              </div>
              <button className="kh-btn" type="submit">
                Create / Assign
              </button>
            </form>

            <div className="kh-form-row" style={{ marginBottom: 12 }}>
              <input
                className="kh-input"
                placeholder="Search staff by email, phone, or role..."
                value={memberQuery}
                onChange={(e) => setMemberQuery(e.target.value)}
              />
              <select className="kh-select" value={memberRoleFilter} onChange={(e) => setMemberRoleFilter(e.target.value)}>
                <option value="ALL">All Roles ({members.length})</option>
                {roleOptions.map((rn) => (
                  <option key={rn} value={rn}>
                    {rn}
                  </option>
                ))}
              </select>
            </div>

            <table className="kh-table">
              <thead>
                <tr>
                  <th>User</th>
                  <th>Role</th>
                  <th>Branches</th>
                  <th>Status</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {filteredMembers.map((m) => (
                  <tr key={m.user_id}>
                    <td>
                      <div style={{ fontWeight: 600 }}>{m.email || m.user_id}</div>
                      {m.phone && <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{m.phone}</div>}
                    </td>
                    <td>
                      {m.role_name === "TENANT_ADMIN" && !isPlatformOwner ? (
                        <span className="kh-badge" style={{ background: "#FEF3C7", color: "#92400E" }}>
                          TENANT_ADMIN (Owner Only)
                        </span>
                      ) : (
                        <select
                          className="kh-select"
                          style={{ maxWidth: 200 }}
                          value={m.role_name}
                          onChange={async (e) => {
                            const nextRole = e.target.value;
                            try {
                              await api.inviteMember(
                                { user_id: m.user_id, email: m.email, role_name: nextRole, branch_ids: m.branch_ids || ["*"] },
                                generateIdempotencyKey("mrole")
                              );
                              setMsg(`Updated ${m.email || m.user_id} role to ${nextRole}.`);
                              void loadAdminData();
                            } catch (err) {
                              setMsg(err instanceof Error ? err.message : "Failed to update role");
                            }
                          }}
                        >
                          {Array.from(new Set([...assignableRoles, m.role_name])).map((rn) => (
                            <option key={rn} value={rn}>
                              {rn}
                            </option>
                          ))}
                        </select>
                      )}
                    </td>
                    <td>
                      {m.role_name === "TENANT_ADMIN" && !isPlatformOwner ? (
                        <span className="kh-badge">All Branches</span>
                      ) : (
                        <select
                          className="kh-select"
                          style={{ maxWidth: 180 }}
                          value={(m.branch_ids && m.branch_ids[0]) || "*"}
                          onChange={async (e) => {
                            const nextBranch = e.target.value;
                            try {
                              await api.inviteMember(
                                { user_id: m.user_id, email: m.email, role_name: m.role_name, branch_ids: [nextBranch] },
                                generateIdempotencyKey("mbr")
                              );
                              setMsg(`Updated ${m.email || m.user_id} branch assignment.`);
                              void loadAdminData();
                            } catch (err) {
                              setMsg(err instanceof Error ? err.message : "Failed to update branch scope");
                            }
                          }}
                        >
                          <option value="*">All Branches (*)</option>
                          {branches.map((b) => (
                            <option key={b.branch_id} value={b.branch_id}>
                              {b.name}
                            </option>
                          ))}
                        </select>
                      )}
                    </td>
                    <td>
                      <span
                        className="kh-badge"
                        style={{
                          background: m.status === "ACTIVE" ? "#DCFCE7" : m.status === "PENDING" ? "#FEF3C7" : "#FEE2E2",
                          color: m.status === "ACTIVE" ? "#166534" : m.status === "PENDING" ? "#92400E" : "#991B1B"
                        }}
                      >
                        {m.status}
                      </span>
                    </td>
                    <td style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                      {m.role_name === "TENANT_ADMIN" && !isPlatformOwner ? (
                        <span style={{ fontSize: 11, color: "var(--brand-muted)" }}>Protected</span>
                      ) : (
                        <>
                          <button
                            className="kh-btn kh-btn-secondary"
                            onClick={() => {
                              const next = m.status === "ACTIVE" ? "SUSPENDED" : "ACTIVE";
                              const exec = async () => {
                                try {
                                  await api.setMemberStatus(m.user_id, next, generateIdempotencyKey("mst"));
                                  setMsg(`${m.email || m.user_id} marked ${next}.`);
                                  void loadAdminData();
                                } catch (err) {
                                  setMsg(formatFriendlyError(err, "Failed to update member status"));
                                }
                              };
                              if (next === "SUSPENDED") {
                                setConfirmAction({
                                  title: "Suspend Team Member?",
                                  message: `Suspend ${m.email || m.user_id}? Their active sessions will be terminated and workspace access blocked until reactivated.`,
                                  confirmLabel: "Suspend Member",
                                  danger: true,
                                  run: exec
                                });
                              } else {
                                void exec();
                              }
                            }}
                          >
                            {m.status === "ACTIVE" ? "Suspend" : m.status === "PENDING" ? "Approve & Activate" : "Activate"}
                          </button>
                          <button
                            type="button"
                            className="kh-btn kh-btn-secondary"
                            onClick={() =>
                              setConfirmAction({
                                title: "Revoke All Active Sessions?",
                                message: `Sign out ${m.email || m.user_id} across all web and mobile devices immediately?`,
                                confirmLabel: "Revoke Sessions",
                                danger: true,
                                run: async () => {
                                  try {
                                    await api.revokeUserSessions(m.user_id, generateIdempotencyKey("revk"));
                                    setMsg(`Revoked all active sessions for ${m.email || m.user_id}.`);
                                  } catch (err) {
                                    setMsg(formatFriendlyError(err, "Failed to revoke sessions"));
                                  }
                                }
                              })
                            }
                          >
                            Revoke Sessions
                          </button>
                        </>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <CollapsibleCard
            title="Send Staff Notification / Alert"
            badge={<span className="kh-badge" style={{ background: "#E0F2FE", color: "#0369A1" }}>In-App</span>}
            subtitle="Broadcast shift updates, offer alerts, or direct notes to cashiers and store staff"
          >
            <form
              className="kh-form-row"
              onSubmit={async (e) => {
                e.preventDefault();
                if (!staffMessage.trim()) return;
                try {
                  await api.sendReminder(
                    {
                      channel: "IN_APP",
                      recipient: staffRecipient,
                      customer_id: "STAFF",
                      message: staffMessage.trim()
                    },
                    generateIdempotencyKey("stmsg")
                  );
                  setStaffMessage("");
                  setMsg(`Notification sent to ${staffRecipient}.`);
                } catch (err) {
                  setMsg(err instanceof Error ? err.message : "Failed to send staff notification");
                }
              }}
            >
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Recipient</label>
                <select className="kh-select" value={staffRecipient} onChange={(e) => setStaffRecipient(e.target.value)}>
                  <option value="ALL">All Store Staff</option>
                  <option value="CASHIER">All Cashiers</option>
                  {members.map((m) => (
                    <option key={m.user_id} value={m.user_id}>
                      {m.email || m.phone || m.user_id} ({m.role_name})
                    </option>
                  ))}
                </select>
              </div>
              <div style={{ flex: 2, minWidth: 240 }}>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Message *</label>
                <input
                  className="kh-input"
                  placeholder="e.g. Weekend 10% offer live on Basmati Rice SKU — collect pending Khata dues today"
                  value={staffMessage}
                  onChange={(e) => setStaffMessage(e.target.value)}
                  required
                />
              </div>
              <button className="kh-btn" type="submit">
                Send Notification
              </button>
            </form>
          </CollapsibleCard>

          <CollapsibleCard
            title="Custom Roles Builder"
            badge={<span className="kh-badge">{roles.length} saved</span>}
            subtitle="Create store-specific RBAC roles (wildcard '*' reserved for application owner)"
          >
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                try {
                  await api.createRole({ name: newRoleName.trim().toUpperCase(), permissions: newRolePerms }, generateIdempotencyKey("rol"));
                  setNewRoleName("");
                  setMsg("Custom role created.");
                  void loadAdminData();
                } catch (err) {
                  setMsg(err instanceof Error ? err.message : "Failed to create role");
                }
              }}
            >
              <div className="kh-form-row" style={{ marginBottom: 10 }}>
                <input
                  className="kh-input"
                  placeholder="Custom Role Name (e.g. SHIFT_SUPERVISOR)"
                  value={newRoleName}
                  onChange={(e) => setNewRoleName(e.target.value)}
                  required
                />
                <button className="kh-btn" type="submit">
                  Create Role ({newRolePerms.length} perms)
                </button>
              </div>
              <div style={{ display: "flex", flexWrap: "wrap", gap: 6, fontSize: 11 }}>
                {ALL_PERMISSIONS.map((perm) => {
                  const checked = newRolePerms.includes(perm);
                  return (
                    <label
                      key={perm}
                      style={{
                        display: "flex",
                        gap: 4,
                        alignItems: "center",
                        background: checked ? "#F0FDFA" : "var(--brand-surface)",
                        border: `1px solid ${checked ? "var(--brand-primary)" : "var(--brand-border)"}`,
                        padding: "4px 8px",
                        borderRadius: 6,
                        cursor: "pointer"
                      }}
                    >
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() =>
                          setNewRolePerms((prev) => (checked ? prev.filter((p) => p !== perm) : [...prev, perm]))
                        }
                      />
                      {perm}
                    </label>
                  );
                })}
              </div>
            </form>
          </CollapsibleCard>
        </>
      )}

      {tab === "plan" && (
        <div className="kh-grid-2">
          <div className="kh-card">
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12, gap: 8, flexWrap: "wrap" }}>
              <h3 style={{ margin: 0 }}>Subscription Plan &amp; Quotas</h3>
              <span className="kh-badge" style={{ background: "#FEF3C7", color: "#92400E" }}>
                Slab: {metrics.slabLabel} ({formatPaiseINR(metrics.monthlyRatePaise)}/mo)
              </span>
            </div>
            <div style={{ padding: "8px 10px", borderRadius: 8, background: "var(--brand-surface)", fontSize: 12, marginBottom: 12 }}>
              <strong>Billing Slab Rate:</strong> {formatPaiseINR(metrics.monthlyRatePaise)}/month
              {metrics.extraBranchRatePaise > 0 ? ` • +${formatPaiseINR(metrics.extraBranchRatePaise)}/extra branch` : ""}
              <div style={{ color: "var(--brand-muted)", marginTop: 2, fontSize: 11 }}>
                Branch limit and slab pricing are managed exclusively by the Platform Admin.
              </div>
            </div>
            <QuotaMeter label="Team Staff Users" used={members.length} limit={metrics.maxUsers} />
            <QuotaMeter label="Inventory SKUs" used={items.length} limit={metrics.maxSkus} />
            <QuotaMeter label="Store Branches" used={branches.length} limit={metrics.maxBranches} />

            <div style={{ fontSize: 12, fontWeight: 700, color: "var(--brand-muted)", marginTop: 14, marginBottom: 6 }}>
              ENABLED WORKSPACE FEATURES
            </div>
            <div style={{ display: "flex", flexWrap: "wrap", gap: 6 }}>
              {(tenant?.plan?.features?.length
                ? tenant.plan.features
                : ["POS_OFFLINE", "KHATABOOK", "GST_BILLING", "MULTI_BRANCH", "WORM_AUDIT"]
              ).map((feat) => (
                <span key={feat} className="kh-badge" style={{ background: "#F0FDFA", color: "var(--brand-primary)" }}>
                  ✓ {feat}
                </span>
              ))}
            </div>
          </div>

          <form
            className="kh-card"
            onSubmit={async (e) => {
              e.preventDefault();
              try {
                const mgr = members.find((m) => m.user_id === branchManagerId);
                const created = await api.createBranch(
                  {
                    name: branchName.trim(),
                    state_code: branchState.trim() || "27",
                    manager_user_id: mgr?.user_id || branchManagerId,
                    manager_name: mgr?.email || mgr?.phone || mgr?.user_id,
                    manager_email: mgr?.email
                  },
                  generateIdempotencyKey("br")
                );
                setBranchName("");
                setBranchManagerId("");
                await refreshTenantContext();
                await loadAdminData();
                setMsg(`Added branch "${created.name}" (${created.state_code}) led by ${created.manager_email || created.manager_name || "assigned manager"}.`);
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "Failed to add branch");
              }
            }}
          >
            <h3 style={{ marginTop: 0 }}>Store Branches ({branches.length})</h3>
            <div className="kh-form-row" style={{ marginBottom: 12 }}>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Branch Name *</label>
                <input className="kh-input" placeholder="e.g. Koramangala Branch" value={branchName} onChange={(e) => setBranchName(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>GST State Code *</label>
                <input className="kh-input" placeholder="27" value={branchState} onChange={(e) => setBranchState(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Branch Manager *</label>
                <select className="kh-select" value={branchManagerId} onChange={(e) => setBranchManagerId(e.target.value)} required>
                  <option value="">Select Manager</option>
                  {members
                    .filter((m) => m.status === "ACTIVE")
                    .map((m) => (
                      <option key={m.user_id} value={m.user_id}>
                        {m.email || m.phone || m.user_id} ({m.role_name})
                      </option>
                    ))}
                </select>
              </div>
              <button className="kh-btn" type="submit">
                + Add Branch
              </button>
            </div>
            <table className="kh-table">
              <thead>
                <tr>
                  <th>Branch Name</th>
                  <th>State</th>
                  <th>Branch Manager</th>
                  <th>Type</th>
                </tr>
              </thead>
              <tbody>
                {branches.map((b: Branch) => (
                  <tr key={b.branch_id}>
                    <td style={{ fontWeight: 600 }}>{b.name}</td>
                    <td>{b.state_code}</td>
                    <td>
                      <select
                        className="kh-select"
                        style={{ maxWidth: 220, padding: "4px 8px", fontSize: 12 }}
                        value={b.manager_user_id || ""}
                        onChange={async (e) => {
                          const nextId = e.target.value;
                          if (!nextId) return;
                          const mgr = members.find((m) => m.user_id === nextId);
                          try {
                            await api.updateBranchManager(
                              b.branch_id,
                              {
                                manager_user_id: nextId,
                                manager_name: mgr?.email || mgr?.phone || nextId,
                                manager_email: mgr?.email
                              },
                              generateIdempotencyKey("brmgr")
                            );
                            await refreshTenantContext();
                            setMsg(`Assigned ${mgr?.email || nextId} as manager of ${b.name}.`);
                          } catch (err) {
                            setMsg(err instanceof Error ? err.message : "Failed to update branch manager");
                          }
                        }}
                      >
                        <option value="">Unassigned — Pick Manager</option>
                        {members
                          .filter((m) => m.status === "ACTIVE")
                          .map((m) => (
                            <option key={m.user_id} value={m.user_id}>
                              {m.email || m.phone || m.user_id} ({m.role_name})
                            </option>
                          ))}
                      </select>
                    </td>
                    <td>
                      <span className="kh-badge">{b.is_default ? "MAIN / DEFAULT" : "BRANCH"}</span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </form>
        </div>
      )}

      {tab === "settings" && (
        <div>
          <CollapsibleCard
            title="White-Label Theme & Branding"
            subtitle="Customize brand name, primary/sidebar/accent colors, or revert to previous / default theme"
            badge={
              <span style={{ display: "inline-flex", alignItems: "center", gap: 4 }}>
                <span style={{ width: 14, height: 14, borderRadius: 4, background: branding.primaryHex, border: "1px solid #cbd5e1" }} />
                <span style={{ width: 14, height: 14, borderRadius: 4, background: branding.secondaryHex, border: "1px solid #cbd5e1" }} />
                <span style={{ width: 14, height: 14, borderRadius: 4, background: branding.accentHex, border: "1px solid #cbd5e1" }} />
              </span>
            }
          >
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                await saveBrandingSnapshot(
                  { companyName, primaryHex, secondaryHex, accentHex, shopImageUrl, logoLightUrl, invoiceHeader, invoiceFooter },
                  "White-label branding updated.",
                  true
                );
              }}
            >
              <div style={{ marginBottom: 10 }}>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Company / Brand Display Name</label>
                <input className="kh-input" value={companyName} onChange={(e) => setCompanyName(e.target.value)} placeholder="Company Name" />
              </div>
              <div style={{ marginBottom: 12 }}>
                <ImageUploadField
                  label="Shop / Office Front Photo (shown in Marketplace & Storefront)"
                  value={shopImageUrl}
                  onChange={setShopImageUrl}
                  onUpload={(blob) => api.uploadMedia(blob, "shop")}
                />
              </div>
              <div style={{ marginBottom: 12 }}>
                <ImageUploadField
                  label="Sidebar & Receipt Logo URL (optional)"
                  value={logoLightUrl}
                  onChange={setLogoLightUrl}
                  onUpload={(blob) => api.uploadMedia(blob, "shop")}
                />
              </div>
              <div className="kh-form-2" style={{ marginBottom: 12 }}>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Invoice Header Note (optional)</label>
                  <input className="kh-input" placeholder="e.g. Authorized Kirana Distributor" value={invoiceHeader} onChange={(e) => setInvoiceHeader(e.target.value)} />
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Invoice Footer Note (optional)</label>
                  <input className="kh-input" placeholder="e.g. Thank you for shopping with us!" value={invoiceFooter} onChange={(e) => setInvoiceFooter(e.target.value)} />
                </div>
              </div>
              <div className="kh-form-row" style={{ marginBottom: 12 }}>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Primary Color</label>
                  <div style={{ display: "flex", gap: 6 }}>
                    <input type="color" value={/^#[0-9a-f]{6}$/i.test(primaryHex) ? primaryHex : "#0f766e"} onChange={(e) => setPrimaryHex(e.target.value)} style={{ width: 38, height: 34, padding: 2, border: "1px solid var(--brand-border)", borderRadius: 6 }} />
                    <input className="kh-input" value={primaryHex} onChange={(e) => setPrimaryHex(e.target.value)} />
                  </div>
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Sidebar Color</label>
                  <div style={{ display: "flex", gap: 6 }}>
                    <input type="color" value={/^#[0-9a-f]{6}$/i.test(secondaryHex) ? secondaryHex : "#1e293b"} onChange={(e) => setSecondaryHex(e.target.value)} style={{ width: 38, height: 34, padding: 2, border: "1px solid var(--brand-border)", borderRadius: 6 }} />
                    <input className="kh-input" value={secondaryHex} onChange={(e) => setSecondaryHex(e.target.value)} />
                  </div>
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Accent Color</label>
                  <div style={{ display: "flex", gap: 6 }}>
                    <input type="color" value={/^#[0-9a-f]{6}$/i.test(accentHex) ? accentHex : "#f59e0b"} onChange={(e) => setAccentHex(e.target.value)} style={{ width: 38, height: 34, padding: 2, border: "1px solid var(--brand-border)", borderRadius: 6 }} />
                    <input className="kh-input" value={accentHex} onChange={(e) => setAccentHex(e.target.value)} />
                  </div>
                </div>
              </div>
              <div style={{ display: "flex", alignItems: "center", gap: 10, padding: 10, borderRadius: 8, background: secondaryHex, color: "#fff", marginBottom: 12 }}>
                {sanitizeMediaUrl(shopImageUrl) && (
                  <img src={sanitizeMediaUrl(shopImageUrl)} alt={companyName} style={{ width: 34, height: 34, borderRadius: 6, objectFit: "cover", border: "1px solid rgba(255,255,255,0.25)" }} />
                )}
                <span style={{ fontWeight: 700 }}>{companyName}</span>
                <span style={{ marginLeft: "auto", background: primaryHex, padding: "4px 10px", borderRadius: 6, fontSize: 12, fontWeight: 600 }}>Primary</span>
                <span style={{ background: accentHex, color: "#0F172A", padding: "4px 10px", borderRadius: 6, fontSize: 12, fontWeight: 600 }}>Accent</span>
              </div>
              <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
                <button className="kh-btn" type="submit" disabled={brandingBusy}>
                  {brandingBusy ? "Saving..." : "Save Theme"}
                </button>
                <button
                  type="button"
                  className="kh-btn kh-btn-secondary"
                  disabled={brandingBusy || !previousBranding}
                  title={previousBranding ? `Restore previous saved colors (${previousBranding.primaryHex})` : "Save a theme change first to enable revert"}
                  onClick={() => {
                    if (previousBranding) {
                      void saveBrandingSnapshot(previousBranding, "Reverted to previous theme & branding.", false);
                    }
                  }}
                >
                  Revert to Previous Theme
                </button>
                <button
                  type="button"
                  className="kh-btn kh-btn-secondary"
                  disabled={brandingBusy}
                  onClick={() => {
                    void saveBrandingSnapshot(
                      {
                        companyName: companyName.trim() || branding.companyName,
                        shopImageUrl,
                        logoLightUrl,
                        invoiceHeader,
                        invoiceFooter,
                        ...DEFAULT_THEME_COLORS
                      },
                      "Reset theme colors to Khata-ERP defaults (#0F766E / #1E293B / #F59E0B).",
                      true
                    );
                  }}
                >
                  Reset to Default Theme
                </button>
              </div>
            </form>
          </CollapsibleCard>

          <CollapsibleCard
            title="Tax Profile & Operational Settings"
            subtitle="GST regime, GSTIN, legal name, negative-stock policy, refund order & EOD cutoff"
            badge={<span className="kh-badge">{gstRegime} • State {taxStateCode}</span>}
          >
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                try {
                  await api.updateTenantSettings(
                    {
                      tax_profile: {
                        gst_regime: gstRegime,
                        gstin: gstin.trim(),
                        legal_name: legalName.trim(),
                        state_code: taxStateCode.trim() || "27",
                        postal_code: taxPostalCode.trim(),
                        gst_enabled: gstEnabled,
                        tax_inclusive_retail: taxInclusiveRetail,
                        enable_round_off: enableRoundOff
                      },
                      settings: {
                        ...(tenant?.settings || {}),
                        negative_stock_policy: negStockPolicy,
                        split_refund_precedence: refundPrecedence,
                        eod_cutoff_hour: Number(eodCutoffHour) || 23
                      }
                    },
                    generateIdempotencyKey("set")
                  );
                  setMsg("Tax profile and operational settings updated.");
                  void loadAdminData();
                } catch (err) {
                  setMsg(err instanceof Error ? err.message : "Failed to save settings");
                }
              }}
            >
              <div className="kh-form-2" style={{ marginBottom: 10 }}>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>GST Regime</label>
                  <select className="kh-select" value={gstRegime} onChange={(e) => setGstRegime(e.target.value)}>
                    <option value="REGULAR">GST REGULAR</option>
                    <option value="COMPOSITION">COMPOSITION</option>
                    <option value="UNREGISTERED">UNREGISTERED</option>
                  </select>
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>GSTIN</label>
                  <input className="kh-input" placeholder="27ABCDE1234F1Z5" value={gstin} onChange={(e) => setGstin(e.target.value)} />
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Legal Business Name</label>
                  <input className="kh-input" placeholder="Legal Business Name" value={legalName} onChange={(e) => setLegalName(e.target.value)} />
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Home State Code</label>
                  <input className="kh-input" placeholder="27" value={taxStateCode} onChange={(e) => setTaxStateCode(e.target.value)} />
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Store PIN / ZIP Code (Locality Search)</label>
                  <input className="kh-input" placeholder="e.g. 400001" value={taxPostalCode} onChange={(e) => setTaxPostalCode(e.target.value)} />
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Negative Stock Policy</label>
                  <select className="kh-select" value={negStockPolicy} onChange={(e) => setNegStockPolicy(e.target.value)}>
                    <option value="ALLOW_AND_FLAG_RECONCILIATION">Allow &amp; Flag</option>
                    <option value="WARN">Warn</option>
                    <option value="BLOCK">Block</option>
                  </select>
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Return Refund Order</label>
                  <select className="kh-select" value={refundPrecedence} onChange={(e) => setRefundPrecedence(e.target.value)}>
                    <option value="KHATA_FIRST">Khata First</option>
                    <option value="CASH_FIRST">Cash First</option>
                  </select>
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>EOD Cutoff Hour (0–23)</label>
                  <input type="number" min="0" max="23" className="kh-input" value={eodCutoffHour} onChange={(e) => setEodCutoffHour(e.target.value)} />
                </div>
              </div>
              <div style={{ display: "flex", gap: 14, flexWrap: "wrap", fontSize: 12, marginBottom: 12 }}>
                <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  <input type="checkbox" checked={gstEnabled} onChange={(e) => setGstEnabled(e.target.checked)} />
                  GST Enabled
                </label>
                <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  <input type="checkbox" checked={taxInclusiveRetail} onChange={(e) => setTaxInclusiveRetail(e.target.checked)} />
                  Tax-Inclusive Retail Default
                </label>
                <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  <input type="checkbox" checked={enableRoundOff} onChange={(e) => setEnableRoundOff(e.target.checked)} />
                  Auto Invoice Round-Off
                </label>
              </div>
              <button className="kh-btn" type="submit">
                Save Tax &amp; Policy Settings
              </button>
            </form>
          </CollapsibleCard>
        </div>
      )}

      {tab === "security" && (
        <>
          <CollapsibleCard
            title="Account TOTP 2FA Security"
            subtitle="Enroll Google Authenticator or Authy TOTP two-factor authentication on your account"
          >
            <MfaEnrollmentCard
              description="Enroll Google Authenticator / Authy for your admin login before enabling REQUIRE_ADMIN_MFA=true in production."
              onMessage={setMsg}
            />
          </CollapsibleCard>

          <CollapsibleCard
            title="Grant Temporary Support Access"
            subtitle="Issue a time-boxed (60-minute) read-only consent token for Platform Support diagnostics"
            badge={<span className="kh-badge">60m Token</span>}
          >
            <form
              onSubmit={async (e) => {
                e.preventDefault();
                const c = await api.grantSupportConsent({ reason: supportReason, duration_minutes: 60 }, generateIdempotencyKey("sc"));
                setMsg(`Support Consent ID granted: ${c.consent_id}`);
                setSupportReason("");
              }}
            >
              <div className="kh-form-row">
                <input
                  className="kh-input"
                  placeholder="Ticket reason (e.g. GSTR mismatch troubleshooting)"
                  value={supportReason}
                  onChange={(e) => setSupportReason(e.target.value)}
                  required
                />
                <button className="kh-btn" type="submit">
                  Issue 60m Consent Token
                </button>
              </div>
            </form>
          </CollapsibleCard>

          <div className="kh-card">
            <h3 style={{ marginTop: 0 }}>Recent Admin &amp; Workspace Audit Events ({auditEvents.length})</h3>
            {auditEvents.length === 0 ? (
              <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>No audit events loaded yet.</div>
            ) : (
              <table className="kh-table">
                <thead>
                  <tr>
                    <th>Time (UTC)</th>
                    <th>Action</th>
                    <th>Entity</th>
                    <th>Actor</th>
                  </tr>
                </thead>
                <tbody>
                  {auditEvents.map((ev) => (
                    <tr key={ev.audit_id}>
                      <td style={{ fontSize: 12 }}>{ev.timestamp_utc.replace("T", " ").slice(0, 19)}</td>
                      <td>
                        <span className="kh-badge">{ev.action}</span>
                      </td>
                      <td style={{ fontSize: 12 }}>
                        {ev.entity_type} ({ev.entity_id})
                      </td>
                      <td style={{ fontSize: 12 }}>{ev.actor_id}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        </>
      )}

      {(() => {
        const creditCustomers = [...customers]
          .filter((c) => (c.current_balance_paise || 0) > 0)
          .sort((a, b) => b.current_balance_paise - a.current_balance_paise);
        const sortedSales = [...sales].sort((a, b) => (b.created_at || "").localeCompare(a.created_at || ""));

        const meta: Record<
          AdminPopupCard,
          { title: string; subtitle: string; href?: string; hrefLabel?: string; tabTarget?: AdminTab; tabLabel?: string }
        > = {
          staff: {
            title: "Team Staff & Access Breakdown",
            subtitle: `${metrics.activeMembers} active • ${metrics.suspendedMembers} suspended • ${members.length} total accounts`,
            tabTarget: "team",
            tabLabel: "Manage Team & RBAC ›"
          },
          branches: {
            title: "Store Branches & Assigned Managers",
            subtitle: `${branches.length}${metrics.maxBranches > 0 ? ` / ${metrics.maxBranches}` : ""} active branches`,
            tabTarget: "plan",
            tabLabel: "Manage Branches ›"
          },
          plan: {
            title: `Workspace Plan — ${metrics.slabLabel}`,
            subtitle: `${formatPaiseINR(metrics.monthlyRatePaise)}/mo${metrics.extraBranchRatePaise > 0 ? ` • +${formatPaiseINR(metrics.extraBranchRatePaise)}/extra branch` : ""}`,
            tabTarget: "plan",
            tabLabel: "Open Plan & Quotas ›"
          },
          revenue: {
            title: "Total Sales Revenue & Gross Margin",
            subtitle: `${formatPaiseINR(metrics.totalRevenuePaise)} revenue • ${formatPaiseINR(metrics.totalGrossProfitPaise)} profit (${metrics.grossMarginPct}% margin)`,
            href: "/reports",
            hrefLabel: "Open Daily Close & Reports ›"
          },
          khata_due: {
            title: "Unpaid Khata Credit Accounts",
            subtitle: `${metrics.creditAccountsCount} customer(s) • Total Due ${formatPaiseINR(metrics.totalKhataDuePaise)}`,
            href: "/khatabook",
            hrefLabel: "Open Khatabook Ledgers ›"
          },
          invoices: {
            title: "Recent Sales Invoices",
            subtitle: `${sales.length} total invoices • ${metrics.todayOrdersCount} today • ${metrics.returnedOrVoided} returned/voided`,
            href: "/sales",
            hrefLabel: "Open Sales & Returns ›"
          },
          products: {
            title: "Inventory SKU Catalog & Valuation",
            subtitle: `${items.length} SKUs (${metrics.activeSkus} active, ${metrics.lowStockSkus} low stock) • Valuation ${formatPaiseINR(metrics.inventoryValPaise)}`,
            href: "/inventory",
            hrefLabel: "Open Inventory ›"
          },
          customers: {
            title: "Customer Directory & Credit Pool",
            subtitle: `${customers.length} customers • Total Credit Limit Pool ${formatPaiseINR(metrics.totalCreditLimitPaise)}`,
            href: "/khatabook",
            hrefLabel: "Open Khatabook Ledgers ›"
          }
        };

        const current = activePopup ? meta[activePopup] : null;
        return (
          <DetailPopupModal
            open={Boolean(activePopup)}
            title={current?.title || ""}
            subtitle={current?.subtitle}
            onClose={() => setActivePopup(null)}
            footerHref={current?.href}
            footerLabel={current?.hrefLabel}
            footerButtonLabel={current?.tabLabel}
            onFooterButtonClick={current?.tabTarget ? () => setTab(current.tabTarget!) : undefined}
          >
            {activePopup === "staff" && (
              <table className="kh-table">
                <thead>
                  <tr>
                    <th>User (Email / Phone)</th>
                    <th>Role</th>
                    <th>Branches</th>
                    <th>Status</th>
                  </tr>
                </thead>
                <tbody>
                  {members.map((m) => (
                    <tr key={m.user_id}>
                      <td>
                        <strong>{m.email || m.phone || m.user_id}</strong>
                        {m.phone && m.email && <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{m.phone}</div>}
                      </td>
                      <td>
                        <span className="kh-badge">{m.role_name}</span>
                      </td>
                      <td style={{ fontSize: 12 }}>
                        {m.branch_ids?.length ? m.branch_ids.length : "All"}
                      </td>
                      <td>
                        <span
                          className="kh-badge"
                          style={{
                            background: m.status === "ACTIVE" ? "#DCFCE7" : "#FEE2E2",
                            color: m.status === "ACTIVE" ? "#166534" : "#B91C1C"
                          }}
                        >
                          {m.status}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}

            {activePopup === "branches" && (
              <table className="kh-table">
                <thead>
                  <tr>
                    <th>Branch Name</th>
                    <th>State Code</th>
                    <th>Manager</th>
                    <th>Type</th>
                  </tr>
                </thead>
                <tbody>
                  {branches.map((b) => (
                    <tr key={b.branch_id}>
                      <td>
                        <strong>{b.name}</strong>
                        {b.code && <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{b.code}</div>}
                      </td>
                      <td>{b.state_code}</td>
                      <td>{b.manager_name || b.manager_email || "Unassigned"}</td>
                      <td>
                        <span className="kh-badge">{b.is_default ? "MAIN / DEFAULT" : "BRANCH"}</span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}

            {activePopup === "plan" && (
              <div style={{ display: "grid", gap: 12 }}>
                <SummaryStrip
                  tiles={[
                    { label: "Current Slab", value: metrics.planTier, bg: "#FEF3C7", valueColor: "#92400E" },
                    { label: "Monthly Rate", value: formatPaiseINR(metrics.monthlyRatePaise), bg: "#EFF6FF" },
                    { label: "Staff Used", value: `${members.length} / ${metrics.maxUsers || "∞"}`, bg: "#F0FDF4" },
                    { label: "Branches Used", value: `${branches.length} / ${metrics.maxBranches || "∞"}`, bg: "#F5F3FF" }
                  ]}
                />
                <QuotaMeter label="Team Staff Users" used={members.length} limit={metrics.maxUsers} />
                <QuotaMeter label="Inventory SKUs" used={items.length} limit={metrics.maxSkus} />
                <QuotaMeter label="Store Branches" used={branches.length} limit={metrics.maxBranches} />
              </div>
            )}

            {activePopup === "revenue" && (
              <>
                <SummaryStrip
                  tiles={[
                    { label: "Total Revenue", value: formatPaiseINR(metrics.totalRevenuePaise), bg: "#F5F3FF", valueColor: "#7C3AED" },
                    { label: "Gross Profit", value: formatPaiseINR(metrics.totalGrossProfitPaise), bg: "#F0FDF4", valueColor: "#15803D" },
                    { label: "Gross Margin", value: `${metrics.grossMarginPct}%`, bg: "#EFF6FF" },
                    { label: "Avg Order Value", value: formatPaiseINR(metrics.avgOrderPaise), bg: "#FFFBEB" }
                  ]}
                />
                <InvoicesDetailTable
                  invoices={sortedSales.filter((s) => s.status !== "VOIDED" && s.status !== "FULL_RETURN")}
                  branches={branches}
                  customerMap={customerMap}
                  emptyMessage="No finalized sales recorded yet."
                />
              </>
            )}

            {activePopup === "khata_due" && (
              <CustomersDetailTable
                customers={creditCustomers}
                emptyMessage="All customers currently have zero Khata dues."
              />
            )}

            {activePopup === "invoices" && (
              <InvoicesDetailTable
                invoices={sortedSales}
                branches={branches}
                customerMap={customerMap}
                emptyMessage="No sales invoices recorded yet."
              />
            )}

            {activePopup === "products" && (
              <InventorySkusDetailTable
                items={items}
                branches={branches}
                emptyMessage="No inventory SKUs added yet."
              />
            )}

            {activePopup === "customers" && (
              <CustomersDetailTable
                customers={customers}
                emptyMessage="No customers added yet."
              />
            )}
          </DetailPopupModal>
        );
      })()}

      <ConfirmDialog
        open={Boolean(confirmAction)}
        title={confirmAction?.title || "Confirm Action"}
        message={confirmAction?.message || ""}
        confirmLabel={confirmAction?.confirmLabel || "Confirm"}
        danger={confirmAction?.danger}
        busy={confirmBusy}
        onCancel={() => setConfirmAction(null)}
        onConfirm={async () => {
          if (!confirmAction) return;
          setConfirmBusy(true);
          try {
            await confirmAction.run();
          } finally {
            setConfirmBusy(false);
            setConfirmAction(null);
          }
        }}
      />
    </ErpAppShell>
  );
}
