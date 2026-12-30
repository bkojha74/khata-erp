"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import {
  formatPaiseINR,
  type Customer,
  type InventoryItem,
  type OfflineConflict,
  type ProfitBreakdownReport,
  type PurchaseBill,
  type SaleInvoice
} from "@khata/shared-types";
import {
  KpiCard,
  OperationalWatchlistCard,
  PaymentMixCard,
  RevenueGrowthChart
} from "../components/AdminAnalytics";
import { CashierWorkspace } from "../components/CashierWorkspace";
import {
  CustomersDetailTable,
  DetailPopupModal,
  InventorySkusDetailTable,
  InvoicesDetailTable,
  SummaryStrip
} from "../components/DashboardDetailModal";
import { ErpAppShell } from "../components/ErpAppShell";
import { useAuth } from "../context/AuthContext";
import { importItemsBatch, SAMPLE_STORE_ITEMS } from "../lib/catalogImport";

type DashboardPopupTab =
  | "daily_sales"
  | "daily_profit"
  | "receivables"
  | "alerts"
  | "inv_total"
  | "inv_in_stock"
  | "inv_low_stock"
  | "inv_out_of_stock";

export default function DashboardPage() {
  const router = useRouter();
  const { api, session, authReady, branches } = useAuth();
  const isCashier = session?.role_name === "CASHIER";
  const isCustomer = session?.role_name === "CUSTOMER";
  const [profit, setProfit] = useState<ProfitBreakdownReport | null>(null);
  const [sales, setSales] = useState<SaleInvoice[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [items, setItems] = useState<InventoryItem[]>([]);
  const [purchases, setPurchases] = useState<PurchaseBill[]>([]);
  const [conflicts, setConflicts] = useState<OfflineConflict[]>([]);
  const [loading, setLoading] = useState(false);
  const [sampleBusy, setSampleBusy] = useState(false);
  const [guideDismissed, setGuideDismissed] = useState(false);
  const [activePopup, setActivePopup] = useState<DashboardPopupTab | null>(null);

  useEffect(() => {
    if (!session?.tenant_id || typeof window === "undefined") return;
    try {
      setGuideDismissed(window.localStorage.getItem(`khata_onboarding_dismissed_${session.tenant_id}`) === "1");
    } catch {
      // ignore storage errors
    }
  }, [session?.tenant_id]);

  const loadDashboard = useCallback(async () => {
    if (!session?.access_token || isCashier || isCustomer) return;
    setLoading(true);
    const dNow = new Date();
    const today = `${dNow.getFullYear()}-${String(dNow.getMonth() + 1).padStart(2, "0")}-${String(dNow.getDate()).padStart(2, "0")}`;
    try {
      const [pRes, saRes, cuRes, itRes, puRes, cfRes] = await Promise.allSettled([
        api.getProfitBreakdown(today),
        api.listSales(),
        api.listCustomers(),
        api.listAllItems(),
        api.listPurchases(),
        api.listOfflineConflicts()
      ]);
      if (pRes.status === "fulfilled") setProfit(pRes.value);
      if (saRes.status === "fulfilled") setSales(saRes.value.sales || []);
      if (cuRes.status === "fulfilled") setCustomers(cuRes.value.customers || []);
      if (itRes.status === "fulfilled") setItems(itRes.value.items || []);
      if (puRes.status === "fulfilled") setPurchases(puRes.value.purchases || []);
      if (cfRes.status === "fulfilled") setConflicts(cfRes.value.conflicts || []);
    } finally {
      setLoading(false);
    }
  }, [api, session, isCashier]);

  useEffect(() => {
    if (authReady && !session?.access_token) {
      router.replace("/login");
    } else if (authReady && isCustomer) {
      router.replace("/shop");
    }
  }, [authReady, session, isCustomer, router]);

  useEffect(() => {
    void loadDashboard();
  }, [loadDashboard]);

  const now = new Date();
  const todayIso = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;

  const metrics = useMemo(() => {
    const activeSales = sales.filter((s) => s.status !== "VOIDED" && s.status !== "FULL_RETURN");
    const todaySalesList = activeSales.filter((s) => (s.business_date || s.created_at || "").startsWith(todayIso));
    const activeSkus = items.filter((i) => i.active !== false);
    const inStockSkus = activeSkus.filter((i) => i.current_stock_milli > 0);
    const lowStockSkus = activeSkus.filter((i) => i.current_stock_milli <= i.reorder_level_milli);
    const outOfStockSkus = activeSkus.filter((i) => i.current_stock_milli <= 0);
    const openConflicts = conflicts.filter((c) => c.status === "OPEN");
    const receivablesPaise = customers.reduce((acc, c) => acc + c.current_balance_paise, 0);
    const creditCustomers = [...customers]
      .filter((c) => c.current_balance_paise > 0)
      .sort((a, b) => b.current_balance_paise - a.current_balance_paise);

    return {
      todaySalesList,
      activeSkus,
      inStockSkus,
      lowStockSkus,
      outOfStockSkus,
      openConflicts,
      receivablesPaise,
      creditCustomers
    };
  }, [sales, items, conflicts, customers, todayIso]);

  const customerMap = useMemo(() => new Map(customers.map((c) => [c.customer_id, c])), [customers]);

  if (!authReady || !session?.access_token || isCustomer) {
    return null;
  }

  if (isCashier) {
    return (
      <ErpAppShell>
        <CashierWorkspace />
      </ErpAppShell>
    );
  }

  const dailySales = profit?.summary.net_taxable_revenue_paise ?? 0;
  const dailyProfit = profit?.summary.net_profit_paise ?? 0;
  const shownReceivables = metrics.receivablesPaise;
  const shownLowStock = metrics.lowStockSkus.length;
  const conflictsCount = metrics.openConflicts.length;

  const showOnboardingGuide =
    !loading && !guideDismissed && (items.length === 0 || customers.length === 0 || sales.length === 0);

  return (
    <ErpAppShell todayProfitPaise={dailyProfit}>
      {showOnboardingGuide && (
        <section
          className="kh-card"
          style={{ marginBottom: 16, background: "#F0FDFA", borderColor: "#5EEAD4" }}
          aria-label="Quick Start Store Setup Checklist"
        >
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, flexWrap: "wrap", marginBottom: 10 }}>
            <div>
              <strong style={{ fontSize: 15, color: "var(--brand-primary)" }}>Quick Start Guide — 3 Steps to Go Live</strong>
              <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
                Complete these essentials once to unlock live billing, Khatabook tracking, and daily GST profits.
              </div>
            </div>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              style={{ padding: "4px 10px", fontSize: 11 }}
              onClick={() => {
                setGuideDismissed(true);
                if (session?.tenant_id) {
                  try {
                    window.localStorage.setItem(`khata_onboarding_dismissed_${session.tenant_id}`, "1");
                  } catch {
                    // ignore
                  }
                }
              }}
            >
              Dismiss Guide
            </button>
          </div>
          <div className="kh-grid-3" style={{ gap: 10 }}>
            <div className="kh-card" style={{ padding: 12, background: "#FFFFFF" }}>
              <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 4 }}>
                {items.length > 0 ? "✅" : "1️⃣"} Add or Import SKUs ({items.length})
              </div>
              <div style={{ fontSize: 12, color: "var(--brand-muted)", marginBottom: 8 }}>
                Upload a CSV or load 8 starter retail items in 1 click.
              </div>
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                <Link href="/inventory" className="kh-btn kh-btn-secondary" style={{ textDecoration: "none", fontSize: 12, padding: "5px 10px" }}>
                  Open Inventory
                </Link>
                {items.length === 0 && (
                  <button
                    type="button"
                    className="kh-btn"
                    style={{ fontSize: 12, padding: "5px 10px" }}
                    disabled={sampleBusy}
                    onClick={async () => {
                      setSampleBusy(true);
                      try {
                        await importItemsBatch(api, SAMPLE_STORE_ITEMS);
                        await loadDashboard();
                      } finally {
                        setSampleBusy(false);
                      }
                    }}
                  >
                    {sampleBusy ? "Loading..." : "Load Sample Items"}
                  </button>
                )}
              </div>
            </div>
            <div className="kh-card" style={{ padding: 12, background: "#FFFFFF" }}>
              <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 4 }}>
                {customers.length > 0 ? "✅" : "2️⃣"} Add First Khata Customer ({customers.length})
              </div>
              <div style={{ fontSize: 12, color: "var(--brand-muted)", marginBottom: 8 }}>
                Track Udhaar credit limits &amp; send WhatsApp payment reminders.
              </div>
              <Link href="/khatabook" className="kh-btn kh-btn-secondary" style={{ textDecoration: "none", fontSize: 12, padding: "5px 10px" }}>
                Add Customer →
              </Link>
            </div>
            <div className="kh-card" style={{ padding: 12, background: "#FFFFFF" }}>
              <div style={{ fontWeight: 700, fontSize: 13, marginBottom: 4 }}>
                {sales.length > 0 ? "✅" : "3️⃣"} Issue First GST Bill ({sales.length})
              </div>
              <div style={{ fontSize: 12, color: "var(--brand-muted)", marginBottom: 8 }}>
                Press F2 to scan &amp; F9 to finalize Cash/UPI/Khata invoices.
              </div>
              <Link href="/sales/pos" className="kh-btn" style={{ textDecoration: "none", fontSize: 12, padding: "5px 10px" }}>
                Open POS Terminal →
              </Link>
            </div>
          </div>
        </section>
      )}

      {/* Top 4 Selectable KPI Cards */}
      {loading && sales.length === 0 && items.length === 0 && !profit ? (
        <section className="kh-grid-4" style={{ marginBottom: 16 }} aria-busy="true" aria-label="Loading dashboard metrics">
          {[1, 2, 3, 4].map((idx) => (
            <div key={idx} className="kh-card" style={{ display: "grid", gap: 10 }}>
              <div className="kh-skeleton" style={{ width: "55%", height: 14 }} />
              <div className="kh-skeleton" style={{ width: "70%", height: 28 }} />
              <div className="kh-skeleton" style={{ width: "80%", height: 12 }} />
            </div>
          ))}
        </section>
      ) : (
        <section className="kh-grid-4" style={{ marginBottom: 16 }}>
        <KpiCard
          title="Daily Sales (Net Taxable)"
          value={formatPaiseINR(dailySales)}
          subtitle={`${metrics.todaySalesList.length} finalized invoice(s) today`}
          icon="revenue"
          selected={activePopup === "daily_sales"}
          onClick={() => setActivePopup("daily_sales")}
        />
        <KpiCard
          title="Daily Net Profit"
          value={formatPaiseINR(dailyProfit)}
          subtitle={
            profit
              ? `Gross margin ${(profit.summary.gross_margin_bps / 100).toFixed(2)}% • COGS ${formatPaiseINR(profit.summary.cogs_paise)}`
              : "Live margin & expense split"
          }
          icon="orders"
          valueColor="var(--brand-primary)"
          subtitleColor="var(--brand-success)"
          selected={activePopup === "daily_profit"}
          onClick={() => setActivePopup("daily_profit")}
        />
        <KpiCard
          title="Khatabook Receivables"
          value={formatPaiseINR(shownReceivables)}
          subtitle={`${metrics.creditCustomers.length} customer(s) with pending due`}
          icon="customers"
          valueColor={shownReceivables > 0 ? "#B45309" : "var(--brand-text)"}
          selected={activePopup === "receivables"}
          onClick={() => setActivePopup("receivables")}
        />
        <KpiCard
          title="Low Stock SKUs / Sync Alerts"
          value={`${shownLowStock} SKU${shownLowStock === 1 ? "" : "s"}`}
          subtitle={`${conflictsCount} open offline sync conflict(s)`}
          icon="alert"
          valueColor={shownLowStock > 0 || conflictsCount > 0 ? "#DC2626" : "var(--brand-text)"}
          selected={activePopup === "alerts"}
          onClick={() => setActivePopup("alerts")}
        />
      </section>
      )}

      {/* Quick Actions & Clickable Profit Split */}
      <section className="kh-grid-2" style={{ marginBottom: 16 }}>
        <div className="kh-card">
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
            <h3 style={{ margin: 0 }}>Quick Actions</h3>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              style={{ padding: "5px 10px", fontSize: 12 }}
              disabled={loading}
              onClick={() => void loadDashboard()}
            >
              {loading ? "Syncing..." : "Refresh"}
            </button>
          </div>
          <div style={{ display: "flex", flexWrap: "wrap", gap: 10 }}>
            <Link href="/sales/pos" className="kh-btn" style={{ textDecoration: "none" }}>
              Open POS Counter (F2/F9)
            </Link>
            <Link href="/khatabook" className="kh-btn kh-btn-secondary" style={{ textDecoration: "none" }}>
              Record Khata Payment
            </Link>
            <Link href="/inventory" className="kh-btn kh-btn-secondary" style={{ textDecoration: "none" }}>
              Add Purchase / Adjust Stock
            </Link>
            <Link href="/reports" className="kh-btn kh-btn-secondary" style={{ textDecoration: "none" }}>
              Close Day (EOD) &amp; Export
            </Link>
          </div>
        </div>

        <button
          type="button"
          onClick={() => setActivePopup("daily_profit")}
          aria-pressed={activePopup === "daily_profit"}
          className={`kh-card kh-card-clickable${activePopup === "daily_profit" ? " is-selected" : ""}`}
        >
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
            <h3 style={{ margin: 0 }}>Profit Split ({profit ? "Live" : "Sample Preview"})</h3>
            <span style={{ fontSize: 12, fontWeight: 600, color: "var(--brand-primary)" }}>Details ›</span>
          </div>
          <div style={{ fontSize: 13, color: "var(--brand-muted)", lineHeight: 1.8 }}>
            <div>Accrual Gross Margin: {profit ? `${(profit.summary.gross_margin_bps / 100).toFixed(2)}%` : "21.18%"}</div>
            <div>Cash + Digital Collected: {formatPaiseINR(profit?.cash_collected_paise ?? 950000)}</div>
            <div>Credit Issued to Khata: {formatPaiseINR(profit?.credit_issued_paise ?? 230000)}</div>
          </div>
        </button>
      </section>

      {/* Revenue Chart + Payment Mix + Watchlist (Consistent with Tenant Overview) */}
      <RevenueGrowthChart sales={sales} />

      <section className="kh-grid-2" style={{ marginBottom: 16 }}>
        <PaymentMixCard sales={sales} />
        <OperationalWatchlistCard items={items} customers={customers} purchases={purchases} conflicts={conflicts} />
      </section>

      {/* Bottom Selectable Inventory Summary (Consistent with Cashier Dashboard) */}
      <section className="kh-card">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
          <h3 style={{ margin: 0, fontSize: 16 }}>Inventory Summary</h3>
          <Link href="/inventory" style={{ fontSize: 12, color: "var(--brand-primary)", fontWeight: 600, textDecoration: "none" }}>
            View All Stock ›
          </Link>
        </div>
        <div className="kh-grid-4">
          {[
            {
              key: "inv_total" as const,
              count: metrics.activeSkus.length,
              label: "Total Products",
              color: "#1D4ED8",
              bg: "#F8FAFC",
              border: "#E2E8F0"
            },
            {
              key: "inv_in_stock" as const,
              count: metrics.inStockSkus.length,
              label: "In Stock",
              color: "#15803D",
              bg: "#F0FDF4",
              border: "#BBF7D0"
            },
            {
              key: "inv_low_stock" as const,
              count: metrics.lowStockSkus.length,
              label: "Low Stock",
              color: "#D97706",
              bg: "#FFFBEB",
              border: "#FDE68A"
            },
            {
              key: "inv_out_of_stock" as const,
              count: metrics.outOfStockSkus.length,
              label: "Out of Stock",
              color: "#DC2626",
              bg: "#FEF2F2",
              border: "#FECACA"
            }
          ].map((tile) => {
            const isSel = activePopup === tile.key;
            return (
              <button
                key={tile.key}
                type="button"
                onClick={() => setActivePopup(tile.key)}
                aria-pressed={isSel}
                className={`kh-card-clickable${isSel ? " is-selected" : ""}`}
                style={{
                  padding: "12px 14px",
                  borderRadius: 10,
                  background: tile.bg,
                  border: `1px solid ${isSel ? "var(--brand-primary)" : tile.border}`
                }}
              >
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 6 }}>
                  <div style={{ fontSize: 22, fontWeight: 800, color: tile.color }}>{tile.count}</div>
                  <span style={{ fontSize: 11, fontWeight: 600, color: tile.color }}>View ›</span>
                </div>
                <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 2 }}>{tile.label}</div>
              </button>
            );
          })}
        </div>
      </section>

      {/* Details Modal for Selected Dashboard Card */}
      {(() => {
        const popupMeta: Record<
          DashboardPopupTab,
          { title: string; subtitle: string; href: string; hrefLabel: string }
        > = {
          daily_sales: {
            title: "Daily Sales (Net Taxable) — Invoice Breakdown",
            subtitle: `${todayIso} • ${metrics.todaySalesList.length} invoice(s) • Net Taxable ${formatPaiseINR(dailySales)}`,
            href: "/sales",
            hrefLabel: "Open Sales & Returns ›"
          },
          daily_profit: {
            title: "Daily Net Profit & Cash Split",
            subtitle: `${todayIso} • Net Profit ${formatPaiseINR(dailyProfit)}`,
            href: "/reports",
            hrefLabel: "Open Daily Close & Reports ›"
          },
          receivables: {
            title: "Khatabook Receivables — Customer Dues",
            subtitle: `${metrics.creditCustomers.length} customer(s) owe ${formatPaiseINR(shownReceivables)}`,
            href: "/khatabook",
            hrefLabel: "Open Khatabook Ledgers ›"
          },
          alerts: {
            title: "Low Stock SKUs & Offline Sync Alerts",
            subtitle: `${shownLowStock} SKU(s) at/below reorder level • ${conflictsCount} open sync conflict(s)`,
            href: "/inventory",
            hrefLabel: "Open Inventory ›"
          },
          inv_total: {
            title: "Total Products — Active Catalog",
            subtitle: `${metrics.activeSkus.length} active SKUs in selected branch view`,
            href: "/inventory",
            hrefLabel: "Manage Inventory ›"
          },
          inv_in_stock: {
            title: "In-Stock Products",
            subtitle: `${metrics.inStockSkus.length} SKUs currently in stock`,
            href: "/inventory",
            hrefLabel: "Manage Inventory ›"
          },
          inv_low_stock: {
            title: "Low Stock & Reorder Alerts",
            subtitle: `${metrics.lowStockSkus.length} SKUs at or below reorder threshold`,
            href: "/inventory",
            hrefLabel: "Restock in Inventory ›"
          },
          inv_out_of_stock: {
            title: "Out of Stock Products",
            subtitle: `${metrics.outOfStockSkus.length} SKUs with zero stock`,
            href: "/inventory",
            hrefLabel: "Restock in Inventory ›"
          }
        };

        const current = activePopup ? popupMeta[activePopup] : null;
        return (
          <DetailPopupModal
            open={Boolean(activePopup)}
            title={current?.title || ""}
            subtitle={current?.subtitle}
            onClose={() => setActivePopup(null)}
            footerHref={current?.href}
            footerLabel={current?.hrefLabel}
          >
            {activePopup === "daily_sales" && (
              <>
                <SummaryStrip
                  tiles={[
                    { label: "Net Taxable", value: formatPaiseINR(dailySales), bg: "#EFF6FF" },
                    { label: "Cash + UPI Collected", value: formatPaiseINR(profit?.cash_collected_paise ?? 0), bg: "#F0FDF4", valueColor: "#15803D" },
                    { label: "Khata Credit Issued", value: formatPaiseINR(profit?.credit_issued_paise ?? 0), bg: "#FFFBEB", valueColor: "#B45309" },
                    { label: "Invoices Today", value: String(metrics.todaySalesList.length), bg: "#F5F3FF" }
                  ]}
                />
                <InvoicesDetailTable
                  invoices={metrics.todaySalesList}
                  branches={branches}
                  customerMap={customerMap}
                  emptyMessage="No finalized invoices recorded today."
                />
              </>
            )}

            {activePopup === "daily_profit" && (
              <>
                <SummaryStrip
                  tiles={[
                    { label: "Gross Profit", value: formatPaiseINR(profit?.summary.gross_profit_paise ?? 0), bg: "#F0FDF4", valueColor: "#15803D" },
                    { label: "COGS", value: formatPaiseINR(profit?.summary.cogs_paise ?? 0), bg: "#F8FAFC" },
                    { label: "Operating Expenses", value: formatPaiseINR(profit?.summary.operating_expense_paise ?? 0), bg: "#FEF2F2", valueColor: "#DC2626" },
                    { label: "Net Profit", value: formatPaiseINR(dailyProfit), bg: "#EFF6FF", valueColor: "var(--brand-primary)" }
                  ]}
                />
                {profit && profit.by_payment_mode.length > 0 ? (
                  <table className="kh-table">
                    <thead>
                      <tr>
                        <th>Payment Mode</th>
                        <th>Revenue</th>
                        <th>COGS</th>
                        <th>Gross Profit</th>
                        <th>Margin</th>
                      </tr>
                    </thead>
                    <tbody>
                      {profit.by_payment_mode.map((row) => (
                        <tr key={row.key}>
                          <td><strong>{row.label || row.key}</strong></td>
                          <td>{formatPaiseINR(row.revenue_paise)}</td>
                          <td>{formatPaiseINR(row.cogs_paise)}</td>
                          <td style={{ color: "#15803D", fontWeight: 700 }}>{formatPaiseINR(row.gross_profit_paise)}</td>
                          <td>{(row.margin_bps / 100).toFixed(1)}%</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                ) : (
                  <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
                    Open Daily Close &amp; Reports for itemized profit by category, SKU, and cashier.
                  </div>
                )}
              </>
            )}

            {activePopup === "receivables" && (
              <CustomersDetailTable
                customers={metrics.creditCustomers.length > 0 ? metrics.creditCustomers : customers}
                emptyMessage="No customer credit accounts found."
              />
            )}

            {activePopup === "alerts" && (
              <div style={{ display: "grid", gap: 12 }}>
                <div>
                  <strong style={{ fontSize: 13, display: "block", marginBottom: 6 }}>
                    Low / Out of Stock SKUs ({metrics.lowStockSkus.length})
                  </strong>
                  <InventorySkusDetailTable
                    items={metrics.lowStockSkus}
                    branches={branches}
                    emptyMessage="All SKUs are above reorder alert thresholds."
                  />
                </div>
                {metrics.openConflicts.length > 0 && (
                  <div>
                    <strong style={{ fontSize: 13, display: "block", marginBottom: 6 }}>
                      Open Offline Sync Conflicts ({metrics.openConflicts.length})
                    </strong>
                    <table className="kh-table">
                      <thead>
                        <tr>
                          <th>Receipt Ref / Txn</th>
                          <th>Reason</th>
                          <th>Status</th>
                        </tr>
                      </thead>
                      <tbody>
                        {metrics.openConflicts.map((c) => (
                          <tr key={c.conflict_id}>
                            <td><strong>{c.txn_id}</strong></td>
                            <td>{c.conflict_reason}</td>
                            <td><span className="kh-badge">{c.status}</span></td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </div>
            )}

            {activePopup === "inv_total" && (
              <InventorySkusDetailTable items={metrics.activeSkus} branches={branches} emptyMessage="No active SKUs found." />
            )}
            {activePopup === "inv_in_stock" && (
              <InventorySkusDetailTable items={metrics.inStockSkus} branches={branches} emptyMessage="No in-stock SKUs found." />
            )}
            {activePopup === "inv_low_stock" && (
              <InventorySkusDetailTable items={metrics.lowStockSkus} branches={branches} emptyMessage="No low-stock SKUs." />
            )}
            {activePopup === "inv_out_of_stock" && (
              <InventorySkusDetailTable items={metrics.outOfStockSkus} branches={branches} emptyMessage="No out-of-stock SKUs." />
            )}
          </DetailPopupModal>
        );
      })()}
    </ErpAppShell>
  );
}
