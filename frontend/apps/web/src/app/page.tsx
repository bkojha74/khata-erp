"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { formatPaiseINR, type InventoryItem, type Customer, type ProfitBreakdownReport } from "@khata/shared-types";
import { ErpAppShell } from "../components/ErpAppShell";
import { useAuth } from "../context/AuthContext";

export default function DashboardPage() {
  const { api, session } = useAuth();
  const [profit, setProfit] = useState<ProfitBreakdownReport | null>(null);
  const [receivablesPaise, setReceivablesPaise] = useState<number | null>(null);
  const [lowStockCount, setLowStockCount] = useState<number | null>(null);
  const [conflictsCount, setConflictsCount] = useState<number>(0);

  useEffect(() => {
    if (!session?.access_token) return;
    const today = new Date().toISOString().slice(0, 10);
    void (async () => {
      try {
        const [p, custRes, itemRes, confRes] = await Promise.allSettled([
          api.getProfitBreakdown(today),
          api.listCustomers(),
          api.listItems({ limit: 200 }),
          api.listOfflineConflicts()
        ]);
        if (p.status === "fulfilled") setProfit(p.value);
        if (custRes.status === "fulfilled") {
          const sum = (custRes.value.customers || []).reduce((acc: number, c: Customer) => acc + c.current_balance_paise, 0);
          setReceivablesPaise(sum);
        }
        if (itemRes.status === "fulfilled") {
          const low = (itemRes.value.items || []).filter(
            (i: InventoryItem) => i.current_stock_milli <= i.low_stock_threshold_milli
          ).length;
          setLowStockCount(low);
        }
        if (confRes.status === "fulfilled") {
          setConflictsCount((confRes.value.conflicts || []).filter((c) => c.status === "OPEN").length);
        }
      } catch {
        // fallback to defaults
      }
    })();
  }, [api, session]);

  const isSignedIn = Boolean(session?.access_token);
  const dailySales = isSignedIn ? (profit?.summary.net_taxable_revenue_paise ?? 0) : 1180000;
  const dailyProfit = isSignedIn ? (profit?.summary.net_profit_paise ?? 0) : 250000;
  const shownReceivables = isSignedIn ? (receivablesPaise ?? 0) : 4820000;
  const shownLowStock = isSignedIn ? (lowStockCount ?? 0) : 4;

  return (
    <ErpAppShell todayProfitPaise={dailyProfit}>
      <section className="kh-grid-4" style={{ marginBottom: 20 }}>
        <div className="kh-card">
          <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>Daily Sales (Net Taxable)</div>
          <div style={{ fontSize: 24, fontWeight: 700, marginTop: 6 }}>{formatPaiseINR(dailySales)}</div>
        </div>
        <div className="kh-card">
          <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>Daily Net Profit</div>
          <div style={{ fontSize: 24, fontWeight: 700, color: "var(--brand-primary)", marginTop: 6 }}>
            {formatPaiseINR(dailyProfit)}
          </div>
        </div>
        <div className="kh-card">
          <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>Khatabook Receivables</div>
          <div style={{ fontSize: 24, fontWeight: 700, marginTop: 6 }}>{formatPaiseINR(shownReceivables)}</div>
        </div>
        <div className="kh-card">
          <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>Low Stock SKUs / Sync Alerts</div>
          <div style={{ fontSize: 24, fontWeight: 700, marginTop: 6 }}>
            {shownLowStock} <span style={{ fontSize: 13, color: "var(--brand-muted)" }}>({conflictsCount} offline)</span>
          </div>
        </div>
      </section>

      <section className="kh-grid-2">
        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>Quick Actions</h3>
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

        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>Profit Split ({profit ? "Live" : "Sample Preview"})</h3>
          <div style={{ fontSize: 13, color: "var(--brand-muted)", lineHeight: 1.8 }}>
            <div>Accrual Gross Margin: {profit ? `${(profit.summary.gross_margin_bps / 100).toFixed(2)}%` : "21.18%"}</div>
            <div>Cash + Digital Collected: {formatPaiseINR(profit?.cash_collected_paise ?? 950000)}</div>
            <div>Credit Issued to Khata: {formatPaiseINR(profit?.credit_issued_paise ?? 230000)}</div>
          </div>
        </div>
      </section>
    </ErpAppShell>
  );
}
