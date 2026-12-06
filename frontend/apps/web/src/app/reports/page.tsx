"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  formatPaiseINR,
  generateIdempotencyKey,
  type Expense,
  type GSTRSummary,
  type ProfitBreakdownReport
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { downloadBlob, useAuth } from "../../context/AuthContext";

export default function ReportsPage() {
  const { api, session } = useAuth();
  const [date, setDate] = useState(() => new Date().toISOString().slice(0, 10));
  const [expenses, setExpenses] = useState<Expense[]>([]);
  const [gstr, setGstr] = useState<GSTRSummary | null>(null);
  const [profit, setProfit] = useState<ProfitBreakdownReport | null>(null);
  const [cat, setCat] = useState("UTILITIES");
  const [desc, setDesc] = useState("");
  const [amountRs, setAmountRs] = useState("");
  const [msg, setMsg] = useState("");

  const load = useCallback(async () => {
    if (!session?.access_token) return;
    const [eRes, gRes, pRes] = await Promise.allSettled([
      api.listExpenses(date),
      api.getGstrSummary(date),
      api.getProfitBreakdown(date)
    ]);
    if (eRes.status === "fulfilled") setExpenses(eRes.value.expenses || []);
    if (gRes.status === "fulfilled") setGstr(gRes.value);
    if (pRes.status === "fulfilled") setProfit(pRes.value);
  }, [api, session, date]);

  useEffect(() => {
    void load();
  }, [load]);

  async function handleExport(fmt: "csv" | "pdf" | "xlsx") {
    try {
      const blob = await api.downloadBlob(`/api/v1/reports/eod/export.${fmt}?business_date=${encodeURIComponent(date)}`);
      downloadBlob(blob, `eod-report-${date}.${fmt}`);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : `Export ${fmt} failed (ensure EOD is closed first)`);
    }
  }

  return (
    <ErpAppShell>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 16, flexWrap: "wrap", gap: 10 }}>
        <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
          <input type="date" className="kh-input" style={{ width: 160 }} value={date} onChange={(e) => setDate(e.target.value)} />
          <button
            className="kh-btn"
            onClick={async () => {
              try {
                await api.closeDayEod({ business_date: date }, generateIdempotencyKey("eod"));
                setMsg(`Closed Day EOD for ${date}`);
                void load();
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "Close EOD failed");
              }
            }}
          >
            Seal Daily EOD
          </button>
        </div>
        <div style={{ display: "flex", gap: 8 }}>
          <button className="kh-btn kh-btn-secondary" onClick={() => void handleExport("csv")}>
            Export CSV
          </button>
          <button className="kh-btn kh-btn-secondary" onClick={() => void handleExport("pdf")}>
            Export PDF
          </button>
          <button className="kh-btn kh-btn-secondary" onClick={() => void handleExport("xlsx")}>
            Export XLSX
          </button>
        </div>
      </div>

      {msg && <div className="kh-card" style={{ marginBottom: 14 }}>{msg}</div>}

      <div className="kh-grid-2" style={{ marginBottom: 16 }}>
        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>Profit &amp; Cash Basis Breakdown</h3>
          {profit ? (
            <>
              <div style={{ fontSize: 13, marginBottom: 10 }}>
                Accrual Net Profit: <strong>{formatPaiseINR(profit.summary.net_profit_paise)}</strong> | Cash Collected:{" "}
                <strong>{formatPaiseINR(profit.cash_collected_paise)}</strong> | Khata Credit:{" "}
                <strong>{formatPaiseINR(profit.credit_issued_paise)}</strong>
              </div>
              <table className="kh-table">
                <thead>
                  <tr>
                    <th>Payment Mode</th>
                    <th>Revenue</th>
                    <th>Invoices</th>
                  </tr>
                </thead>
                <tbody>
                  {profit.by_payment_mode.map((d) => (
                    <tr key={d.key}>
                      <td>{d.label}</td>
                      <td>{formatPaiseINR(d.revenue_paise)}</td>
                      <td>{d.invoice_count ?? 0}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </>
          ) : (
            <div style={{ color: "var(--brand-muted)", fontSize: 13 }}>Sign in and select a date to view live profit breakdown.</div>
          )}
        </div>

        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>GSTR-1 / 3B Rate Summary</h3>
          {gstr ? (
            <>
              <div style={{ fontSize: 13, marginBottom: 10 }}>
                B2B: <strong>{gstr.b2b_count}</strong> | B2C: <strong>{gstr.b2c_count}</strong> | Taxable:{" "}
                <strong>{formatPaiseINR(gstr.total_taxable_paise)}</strong> | Tax: <strong>{formatPaiseINR(gstr.total_tax_paise)}</strong>
              </div>
              <table className="kh-table">
                <thead>
                  <tr>
                    <th>Rate</th>
                    <th>Taxable</th>
                    <th>CGST</th>
                    <th>SGST</th>
                    <th>IGST</th>
                  </tr>
                </thead>
                <tbody>
                  {(gstr.rate_breakdown || []).map((b) => (
                    <tr key={b.gst_rate_bps}>
                      <td>{(b.gst_rate_bps / 100).toFixed(0)}%</td>
                      <td>{formatPaiseINR(b.taxable_paise)}</td>
                      <td>{formatPaiseINR(b.cgst_paise)}</td>
                      <td>{formatPaiseINR(b.sgst_paise)}</td>
                      <td>{formatPaiseINR(b.igst_paise)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </>
          ) : (
            <div style={{ color: "var(--brand-muted)", fontSize: 13 }}>No GST summary loaded.</div>
          )}
        </div>
      </div>

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Operating Expenses ({expenses.length})</h3>
        <form
          style={{ display: "grid", gridTemplateColumns: "150px 1fr 120px auto", gap: 8, marginBottom: 12 }}
          onSubmit={async (e) => {
            e.preventDefault();
            await api.recordExpense(
              {
                business_date: date,
                category: cat,
                description: desc,
                amount_paise: Math.round(Number(amountRs) * 100),
                payment_mode: "CASH_DRAWER"
              },
              generateIdempotencyKey("exp")
            );
            setDesc("");
            setAmountRs("");
            void load();
          }}
        >
          <input className="kh-input" value={cat} onChange={(e) => setCat(e.target.value)} placeholder="Category" />
          <input className="kh-input" value={desc} onChange={(e) => setDesc(e.target.value)} placeholder="Description" required />
          <input className="kh-input" value={amountRs} onChange={(e) => setAmountRs(e.target.value)} placeholder="Amount Rs" required />
          <button className="kh-btn" type="submit">
            Record Expense
          </button>
        </form>
        <table className="kh-table">
          <thead>
            <tr>
              <th>Category</th>
              <th>Description</th>
              <th>Amount</th>
              <th>Mode</th>
            </tr>
          </thead>
          <tbody>
            {expenses.map((ex) => (
              <tr key={ex.expense_id}>
                <td>{ex.category}</td>
                <td>{ex.description}</td>
                <td>{formatPaiseINR(ex.amount_paise)}</td>
                <td>{ex.payment_mode}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </ErpAppShell>
  );
}
