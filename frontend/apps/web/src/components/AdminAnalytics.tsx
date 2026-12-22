"use client";

import React, { useMemo, useState } from "react";
import Link from "next/link";
import {
  formatMilliQty,
  formatPaiseINR,
  type Customer,
  type InventoryItem,
  type OfflineConflict,
  type PurchaseBill,
  type SaleInvoice
} from "@khata/shared-types";

export type KpiIconKind =
  | "users"
  | "branches"
  | "plan"
  | "revenue"
  | "alert"
  | "orders"
  | "products"
  | "customers";

const ICON_STYLES: Record<KpiIconKind, { bg: string; stroke: string }> = {
  users: { bg: "#DCFCE7", stroke: "#16A34A" },
  branches: { bg: "#DBEAFE", stroke: "#2563EB" },
  plan: { bg: "#FEF3C7", stroke: "#D97706" },
  revenue: { bg: "#F3E8FF", stroke: "#9333EA" },
  alert: { bg: "#FEE2E2", stroke: "#DC2626" },
  orders: { bg: "#E0E7FF", stroke: "#4F46E5" },
  products: { bg: "#FFEDD5", stroke: "#EA580C" },
  customers: { bg: "#FCE7F3", stroke: "#DB2777" }
};

function KpiIcon({ kind }: { kind: KpiIconKind }) {
  const palette = ICON_STYLES[kind];
  const paths: Record<KpiIconKind, React.ReactNode> = {
    users: (
      <>
        <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
        <circle cx="9" cy="7" r="4" />
        <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
        <path d="M16 3.13a4 4 0 0 1 0 7.75" />
      </>
    ),
    branches: (
      <>
        <path d="M3 9l9-6 9 6v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
        <polyline points="9 22 9 12 15 12 15 22" />
      </>
    ),
    plan: (
      <>
        <path d="M21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z" />
        <polyline points="3.27 6.96 12 12.01 20.73 6.96" />
        <line x1="12" y1="22.08" x2="12" y2="12" />
      </>
    ),
    revenue: (
      <>
        <circle cx="12" cy="12" r="9" />
        <path d="M9 9h6M9 12h4a2 2 0 0 1 0 4H9l4 3" />
      </>
    ),
    alert: (
      <>
        <path d="M10.29 3.86L1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0z" />
        <line x1="12" y1="9" x2="12" y2="13" />
        <line x1="12" y1="17" x2="12.01" y2="17" />
      </>
    ),
    orders: (
      <>
        <line x1="18" y1="20" x2="18" y2="10" />
        <line x1="12" y1="20" x2="12" y2="4" />
        <line x1="6" y1="20" x2="6" y2="14" />
      </>
    ),
    products: (
      <>
        <path d="M6 2L3 6v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V6l-3-4z" />
        <line x1="3" y1="6" x2="21" y2="6" />
        <path d="M16 10a4 4 0 0 1-8 0" />
      </>
    ),
    customers: (
      <>
        <circle cx="12" cy="8" r="4" />
        <path d="M4 20c0-4 3.6-6 8-6s8 2 8 6" />
      </>
    )
  };

  return (
    <div
      style={{
        width: 42,
        height: 42,
        borderRadius: 10,
        background: palette.bg,
        display: "grid",
        placeItems: "center",
        flexShrink: 0
      }}
    >
      <svg
        width="20"
        height="20"
        viewBox="0 0 24 24"
        fill="none"
        stroke={palette.stroke}
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        {paths[kind]}
      </svg>
    </div>
  );
}

export interface KpiCardProps {
  title: string;
  value: string;
  subtitle: string;
  icon: KpiIconKind;
  valueColor?: string;
  subtitleColor?: string;
  selected?: boolean;
  onClick?: () => void;
}

/** Executive KPI card with semantic pastel icon badge and trend/quota subtitle. */
export function KpiCard({ title, value, subtitle, icon, valueColor, subtitleColor, selected, onClick }: KpiCardProps) {
  const inner = (
    <>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 10 }}>
        <div style={{ minWidth: 0, flex: 1 }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 6 }}>
            <span style={{ fontSize: 12, fontWeight: 600, color: "var(--brand-muted)" }}>{title}</span>
            {onClick && <span style={{ fontSize: 11, fontWeight: 600, color: "var(--brand-primary)", whiteSpace: "nowrap" }}>Details ›</span>}
          </div>
          <div style={{ fontSize: 24, fontWeight: 800, marginTop: 6, color: valueColor || "var(--brand-text)", wordBreak: "break-word" }}>
            {value}
          </div>
        </div>
        <KpiIcon kind={icon} />
      </div>
      <div style={{ fontSize: 12, color: subtitleColor || "var(--brand-muted)", fontWeight: 500 }}>{subtitle}</div>
    </>
  );

  if (onClick) {
    return (
      <button
        type="button"
        onClick={onClick}
        aria-pressed={selected}
        className={`kh-card kh-card-clickable${selected ? " is-selected" : ""}`}
        style={{ display: "flex", flexDirection: "column", justifyContent: "space-between", gap: 10 }}
      >
        {inner}
      </button>
    );
  }

  return (
    <div className="kh-card" style={{ display: "flex", flexDirection: "column", justifyContent: "space-between", gap: 10 }}>
      {inner}
    </div>
  );
}

interface DayPoint {
  date: string;
  label: string;
  revenuePaise: number;
  profitPaise: number;
  orders: number;
}

function buildSmoothPath(pts: { x: number; y: number }[]): string {
  if (pts.length === 0) return "";
  if (pts.length === 1) return `M ${pts[0].x} ${pts[0].y}`;
  let d = `M ${pts[0].x} ${pts[0].y}`;
  for (let i = 0; i < pts.length - 1; i++) {
    const p0 = pts[i];
    const p1 = pts[i + 1];
    const cx = (p0.x + p1.x) / 2;
    d += ` C ${cx} ${p0.y}, ${cx} ${p1.y}, ${p1.x} ${p1.y}`;
  }
  return d;
}

/** Responsive SVG Revenue & Profit growth curve over the selected day window. */
export function RevenueGrowthChart({ sales }: { sales: SaleInvoice[] }) {
  const [days, setDays] = useState<7 | 14 | 30>(14);
  const [activeIdx, setActiveIdx] = useState<number | null>(null);

  const series = useMemo<DayPoint[]>(() => {
    const byDate = new Map<string, { rev: number; prof: number; count: number }>();
    for (const inv of sales) {
      if (inv.status === "VOIDED" || inv.status === "FULL_RETURN") continue;
      const d = (inv.business_date || inv.created_at || "").slice(0, 10);
      if (!d) continue;
      const prev = byDate.get(d) || { rev: 0, prof: 0, count: 0 };
      byDate.set(d, {
        rev: prev.rev + (inv.grand_total_paise || 0),
        prof: prev.prof + (inv.gross_profit_paise || 0),
        count: prev.count + 1
      });
    }
    const out: DayPoint[] = [];
    const now = new Date();
    for (let i = days - 1; i >= 0; i--) {
      const dt = new Date(now);
      dt.setDate(now.getDate() - i);
      const iso = dt.toISOString().slice(0, 10);
      const hit = byDate.get(iso);
      out.push({
        date: iso,
        label: iso.slice(5),
        revenuePaise: hit?.rev ?? 0,
        profitPaise: hit?.prof ?? 0,
        orders: hit?.count ?? 0
      });
    }
    return out;
  }, [sales, days]);

  const width = 760;
  const height = 220;
  const padL = 62;
  const padR = 18;
  const padT = 16;
  const padB = 30;
  const plotW = width - padL - padR;
  const plotH = height - padT - padB;

  const maxVal = Math.max(10000, ...series.map((d) => Math.max(d.revenuePaise, d.profitPaise)));
  const xAt = (idx: number) => (series.length <= 1 ? padL : padL + (idx / (series.length - 1)) * plotW);
  const yAt = (val: number) => padT + plotH - (Math.max(0, val) / maxVal) * plotH;

  const revPts = series.map((d, i) => ({ x: xAt(i), y: yAt(d.revenuePaise) }));
  const profPts = series.map((d, i) => ({ x: xAt(i), y: yAt(d.profitPaise) }));
  const revLine = buildSmoothPath(revPts);
  const profLine = buildSmoothPath(profPts);
  const revArea =
    revPts.length > 0
      ? `${revLine} L ${revPts[revPts.length - 1].x} ${padT + plotH} L ${revPts[0].x} ${padT + plotH} Z`
      : "";

  const totalWindowRev = series.reduce((s, d) => s + d.revenuePaise, 0);
  const totalWindowProf = series.reduce((s, d) => s + d.profitPaise, 0);
  const focused = activeIdx !== null ? series[activeIdx] : series[series.length - 1];

  return (
    <div className="kh-card" style={{ marginBottom: 16 }}>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, flexWrap: "wrap", marginBottom: 10 }}>
        <div>
          <h3 style={{ margin: 0 }}>Revenue &amp; Gross Profit Growth</h3>
          <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 2 }}>
            Window Total: <strong>{formatPaiseINR(totalWindowRev)}</strong> • Gross Profit:{" "}
            <strong style={{ color: "var(--brand-success)" }}>{formatPaiseINR(totalWindowProf)}</strong>
          </div>
        </div>
        <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
          {([7, 14, 30] as const).map((d) => (
            <button
              key={d}
              type="button"
              className={`kh-btn ${days === d ? "" : "kh-btn-secondary"}`}
              style={{ padding: "5px 10px", fontSize: 12 }}
              onClick={() => {
                setDays(d);
                setActiveIdx(null);
              }}
            >
              {d}D
            </button>
          ))}
        </div>
      </div>

      {focused && (
        <div
          style={{
            display: "flex",
            gap: 14,
            flexWrap: "wrap",
            fontSize: 12,
            background: "var(--brand-surface)",
            padding: "8px 12px",
            borderRadius: 8,
            marginBottom: 10,
            border: "1px solid var(--brand-border)"
          }}
        >
          <span>
            <strong>{focused.date}</strong>
          </span>
          <span style={{ color: "#7C3AED", fontWeight: 700 }}>Revenue: {formatPaiseINR(focused.revenuePaise)}</span>
          <span style={{ color: "#16A34A", fontWeight: 700 }}>Gross Profit: {formatPaiseINR(focused.profitPaise)}</span>
          <span style={{ color: "var(--brand-muted)" }}>Invoices: {focused.orders}</span>
        </div>
      )}

      <div style={{ width: "100%", overflowX: "auto" }}>
        <svg viewBox={`0 0 ${width} ${height}`} style={{ width: "100%", minWidth: 460, height: 220, display: "block" }}>
          <defs>
            <linearGradient id="khRevGrad" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#9333EA" stopOpacity="0.24" />
              <stop offset="100%" stopColor="#9333EA" stopOpacity="0.01" />
            </linearGradient>
          </defs>

          {[0, 0.25, 0.5, 0.75, 1].map((frac) => {
            const y = padT + plotH * (1 - frac);
            const val = Math.round(maxVal * frac);
            return (
              <g key={frac}>
                <line x1={padL} y1={y} x2={width - padR} y2={y} stroke="#E2E8F0" strokeDasharray="3 3" />
                <text x={padL - 8} y={y + 4} textAnchor="end" fontSize="10" fill="#64748B">
                  {`₹${Math.round(val / 100).toLocaleString("en-IN")}`}
                </text>
              </g>
            );
          })}

          {revArea && <path d={revArea} fill="url(#khRevGrad)" />}
          {revLine && <path d={revLine} fill="none" stroke="#9333EA" strokeWidth="2.5" />}
          {profLine && <path d={profLine} fill="none" stroke="#16A34A" strokeWidth="2" strokeDasharray="4 3" />}

          {series.map((d, i) => {
            const x = xAt(i);
            const showLabel = days === 7 || i === 0 || i === series.length - 1 || i % (days === 14 ? 2 : 5) === 0;
            const isActive = activeIdx === i;
            return (
              <g key={d.date} onMouseEnter={() => setActiveIdx(i)} onClick={() => setActiveIdx(i)} style={{ cursor: "pointer" }}>
                <rect x={x - 10} y={padT} width="20" height={plotH} fill="transparent" />
                {d.revenuePaise > 0 && (
                  <circle cx={x} cy={yAt(d.revenuePaise)} r={isActive ? 5 : 3.5} fill="#9333EA" stroke="#fff" strokeWidth="1.5" />
                )}
                {d.profitPaise > 0 && (
                  <circle cx={x} cy={yAt(d.profitPaise)} r={isActive ? 4.5 : 3} fill="#16A34A" stroke="#fff" strokeWidth="1.5" />
                )}
                {showLabel && (
                  <text x={x} y={height - 8} textAnchor="middle" fontSize="10" fill="#64748B">
                    {d.label}
                  </text>
                )}
              </g>
            );
          })}
        </svg>
      </div>
    </div>
  );
}

/** Payment collection mix stacked bar + top-selling SKUs breakdown. */
export function PaymentMixCard({ sales }: { sales: SaleInvoice[] }) {
  const { cash, digital, credit, total, topItems } = useMemo(() => {
    let cashSum = 0;
    let digSum = 0;
    let credSum = 0;
    const skuMap = new Map<string, { name: string; qtyMilli: number; revPaise: number }>();

    for (const inv of sales) {
      if (inv.status === "VOIDED" || inv.status === "FULL_RETURN") continue;
      cashSum += inv.payments?.cash_paise || 0;
      digSum += inv.payments?.digital_paise || 0;
      credSum += inv.payments?.credit_to_khata_paise || 0;
      for (const ln of inv.lines || []) {
        const key = ln.sku || ln.item_id;
        const prev = skuMap.get(key) || { name: ln.name, qtyMilli: 0, revPaise: 0 };
        skuMap.set(key, {
          name: prev.name || ln.name,
          qtyMilli: prev.qtyMilli + (ln.qty_milli || 0),
          revPaise: prev.revPaise + (ln.line_total_paise || 0)
        });
      }
    }
    const tot = cashSum + digSum + credSum;
    const top = Array.from(skuMap.values())
      .sort((a, b) => b.revPaise - a.revPaise)
      .slice(0, 4);
    return { cash: cashSum, digital: digSum, credit: credSum, total: tot, topItems: top };
  }, [sales]);

  const pct = (part: number) => (total > 0 ? Math.round((part / total) * 100) : 0);

  return (
    <div className="kh-card">
      <h3 style={{ marginTop: 0, marginBottom: 10 }}>Payment Mix &amp; Top Selling Items</h3>
      <div style={{ display: "flex", height: 12, borderRadius: 999, overflow: "hidden", background: "#E2E8F0", marginBottom: 8 }}>
        {total > 0 && (
          <>
            <div style={{ width: `${(cash / total) * 100}%`, background: "#16A34A" }} title={`Cash: ${formatPaiseINR(cash)}`} />
            <div style={{ width: `${(digital / total) * 100}%`, background: "#2563EB" }} title={`UPI/Card: ${formatPaiseINR(digital)}`} />
            <div style={{ width: `${(credit / total) * 100}%`, background: "#F59E0B" }} title={`Khata Credit: ${formatPaiseINR(credit)}`} />
          </>
        )}
      </div>
      <div style={{ display: "flex", gap: 14, flexWrap: "wrap", fontSize: 12, marginBottom: 14 }}>
        <span>
          <strong style={{ color: "#16A34A" }}>● Cash {pct(cash)}%:</strong> {formatPaiseINR(cash)}
        </span>
        <span>
          <strong style={{ color: "#2563EB" }}>● Digital/UPI {pct(digital)}%:</strong> {formatPaiseINR(digital)}
        </span>
        <span>
          <strong style={{ color: "#D97706" }}>● Khata {pct(credit)}%:</strong> {formatPaiseINR(credit)}
        </span>
      </div>

      <div style={{ fontSize: 12, fontWeight: 700, color: "var(--brand-muted)", marginBottom: 6 }}>TOP SELLING ITEMS</div>
      {topItems.length === 0 ? (
        <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>No finalized invoices recorded yet.</div>
      ) : (
        <table className="kh-table">
          <thead>
            <tr>
              <th>Item</th>
              <th>Sold Qty</th>
              <th>Revenue</th>
            </tr>
          </thead>
          <tbody>
            {topItems.map((it) => (
              <tr key={it.name}>
                <td style={{ fontWeight: 600 }}>{it.name}</td>
                <td>{formatMilliQty(it.qtyMilli)}</td>
                <td style={{ fontWeight: 600 }}>{formatPaiseINR(it.revPaise)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

/** Actionable inventory, Khata credit, supplier & offline sync health card. */
export function OperationalWatchlistCard({
  items,
  customers,
  purchases,
  conflicts
}: {
  items: InventoryItem[];
  customers: Customer[];
  purchases: PurchaseBill[];
  conflicts: OfflineConflict[];
}) {
  const lowStockItems = items.filter((it) => it.current_stock_milli <= it.reorder_level_milli);
  const overLimitCustomers = customers.filter(
    (c) => c.credit_limit_paise > 0 && c.current_balance_paise >= c.credit_limit_paise
  );
  const openConflicts = conflicts.filter((c) => c.status === "OPEN");
  const totalPurchasesPaise = purchases.reduce((s, p) => s + (p.grand_total_paise || 0), 0);

  return (
    <div className="kh-card">
      <h3 style={{ marginTop: 0, marginBottom: 12 }}>Store Health &amp; Action Alerts</h3>
      <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
        <div
          style={{
            display: "flex",
            justifyContent: "space-between",
            alignItems: "center",
            gap: 8,
            padding: 10,
            borderRadius: 8,
            background: lowStockItems.length > 0 ? "#FEF2F2" : "#F0FDF4",
            border: `1px solid ${lowStockItems.length > 0 ? "#FECACA" : "#BBF7D0"}`
          }}
        >
          <div style={{ fontSize: 13 }}>
            <strong>{lowStockItems.length} Low-Stock SKU(s)</strong>
            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
              {lowStockItems.length > 0
                ? lowStockItems.slice(0, 3).map((i) => `${i.name} (${formatMilliQty(i.current_stock_milli, i.uom)})`).join(", ")
                : "All items above reorder threshold"}
            </div>
          </div>
          <Link href="/inventory" className="kh-btn kh-btn-secondary" style={{ textDecoration: "none", fontSize: 12 }}>
            Inventory
          </Link>
        </div>

        <div
          style={{
            display: "flex",
            justifyContent: "space-between",
            alignItems: "center",
            gap: 8,
            padding: 10,
            borderRadius: 8,
            background: overLimitCustomers.length > 0 ? "#FFFBEB" : "#F8FAFC",
            border: `1px solid ${overLimitCustomers.length > 0 ? "#FDE68A" : "var(--brand-border)"}`
          }}
        >
          <div style={{ fontSize: 13 }}>
            <strong>{overLimitCustomers.length} Customer(s) At/Over Credit Limit</strong>
            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
              {overLimitCustomers.length > 0
                ? overLimitCustomers.slice(0, 3).map((c) => `${c.name} (${formatPaiseINR(c.current_balance_paise)})`).join(", ")
                : "All Khata customers within credit limits"}
            </div>
          </div>
          <Link href="/khatabook" className="kh-btn kh-btn-secondary" style={{ textDecoration: "none", fontSize: 12 }}>
            Khata
          </Link>
        </div>

        <div
          style={{
            display: "flex",
            justifyContent: "space-between",
            alignItems: "center",
            gap: 8,
            padding: 10,
            borderRadius: 8,
            background: openConflicts.length > 0 ? "#FEF2F2" : "#F8FAFC",
            border: `1px solid ${openConflicts.length > 0 ? "#FECACA" : "var(--brand-border)"}`
          }}
        >
          <div style={{ fontSize: 13 }}>
            <strong>{openConflicts.length} Open Offline Sync Conflict(s)</strong>
            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
              Purchase Bills Recorded: {purchases.length} ({formatPaiseINR(totalPurchasesPaise)})
            </div>
          </div>
          <Link href="/sales" className="kh-btn kh-btn-secondary" style={{ textDecoration: "none", fontSize: 12 }}>
            Sales Queue
          </Link>
        </div>
      </div>
    </div>
  );
}
