"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  type DailyEODSnapshot,
  type Expense,
  type GSTRSummary,
  type InventoryEODLine,
  type InventoryItem,
  type MonthlyGSTReport,
  type ProfitBreakdownReport,
  type ProfitDimension
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { downloadBlob, useAuth } from "../../context/AuthContext";

function getLocalDateStr() {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export default function ReportsPage() {
  const { api, session } = useAuth();
  const [date, setDate] = useState(() => getLocalDateStr());
  const [month, setMonth] = useState(() => getLocalDateStr().slice(0, 7));
  const [expenses, setExpenses] = useState<Expense[]>([]);
  const [expensesNextCursor, setExpensesNextCursor] = useState<string | undefined>(undefined);
  const [gstr, setGstr] = useState<GSTRSummary | null>(null);
  const [monthlyGst, setMonthlyGst] = useState<MonthlyGSTReport | null>(null);
  const [profit, setProfit] = useState<ProfitBreakdownReport | null>(null);
  const [eodSnapshot, setEodSnapshot] = useState<DailyEODSnapshot | null>(null);
  const [items, setItems] = useState<InventoryItem[]>([]);
  const [closingQtyByItem, setClosingQtyByItem] = useState<Record<string, string>>({});
  const [damageWriteOffRs, setDamageWriteOffRs] = useState("0");
  const [showEodStock, setShowEodStock] = useState(false);
  const [profitTab, setProfitTab] = useState<"payment" | "item" | "category" | "cashier">("payment");
  const [cat, setCat] = useState("UTILITIES");
  const [desc, setDesc] = useState("");
  const [amountRs, setAmountRs] = useState("");
  const [expenseMode, setExpenseMode] = useState<"CASH_DRAWER" | "PETTY_CASH" | "BANK_UPI">("CASH_DRAWER");
  const [msg, setMsg] = useState("");

  const load = useCallback(async () => {
    if (!session?.access_token) return;
    const [eRes, gRes, mgRes, pRes, iRes, eodRes] = await Promise.allSettled([
      api.listExpenses({ business_date: date, limit: 100 }),
      api.getGstrSummary(date),
      api.getMonthlyGstReport(month),
      api.getProfitBreakdown(date),
      api.listAllItems(),
      api.getEodSnapshot(date)
    ]);
    if (eRes.status === "fulfilled") {
      setExpenses(eRes.value.expenses || []);
      setExpensesNextCursor(eRes.value.next_cursor);
    }
    if (gRes.status === "fulfilled") setGstr(gRes.value);
    if (mgRes.status === "fulfilled") setMonthlyGst(mgRes.value);
    if (pRes.status === "fulfilled") setProfit(pRes.value);
    if (eodRes.status === "fulfilled") setEodSnapshot(eodRes.value);
    else setEodSnapshot(null);
    if (iRes.status === "fulfilled") {
      const list = iRes.value.items || [];
      setItems(list);
      setClosingQtyByItem((prev) => {
        const next = { ...prev };
        for (const it of list) {
          if (next[it.item_id] === undefined) {
            next[it.item_id] = String(it.current_stock_milli / 1000);
          }
        }
        return next;
      });
    }
  }, [api, session, date, month]);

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

  async function sealDailyEod(downloadPdfAfter = false) {
    try {
      const inventory_snapshot: InventoryEODLine[] = items.map((it) => {
        const physicalMilli = Math.round(Number(closingQtyByItem[it.item_id] ?? it.current_stock_milli / 1000) * 1000);
        return {
          item_id: it.item_id,
          sku: it.sku,
          name: it.name,
          opening_milli: it.current_stock_milli,
          purchased_in_milli: 0,
          sold_out_milli: 0,
          adjusted_milli: physicalMilli - it.current_stock_milli,
          closing_milli: physicalMilli,
          closing_value_paise: Math.round((physicalMilli * it.wac_cost_paise) / 1000)
        };
      });
      await api.closeDayEod(
        {
          business_date: date,
          damage_write_off_paise: Math.round(Number(damageWriteOffRs || 0) * 100),
          inventory_snapshot
        },
        generateIdempotencyKey("eod")
      );
      setMsg(`Closed Day EOD for ${date} (${inventory_snapshot.length} SKUs snapshotted)`);
      setShowEodStock(false);
      await load();
      if (downloadPdfAfter) {
        await handleExport("pdf");
      }
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Close EOD failed");
    }
  }

  return (
    <ErpAppShell>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 16, flexWrap: "wrap", gap: 10 }}>
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          <input type="date" className="kh-input" style={{ width: 160 }} value={date} onChange={(e) => setDate(e.target.value)} />
          <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowEodStock((v) => !v)}>
            {showEodStock ? "Hide Physical Stock Count" : `Physical Stock Count (${items.length})`}
          </button>
          <button type="button" className="kh-btn" onClick={() => void sealDailyEod(false)}>
            Seal Daily EOD
          </button>
          {!eodSnapshot && (
            <button type="button" className="kh-btn" style={{ background: "#0369A1" }} onClick={() => void sealDailyEod(true)}>
              1-Click Seal &amp; PDF
            </button>
          )}
        </div>
        <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
          <button
            className="kh-btn kh-btn-secondary"
            disabled={!eodSnapshot}
            title={eodSnapshot ? "Export sealed EOD CSV" : "Seal Daily EOD first to unlock EOD CSV"}
            onClick={() => void handleExport("csv")}
          >
            EOD CSV
          </button>
          <button
            className="kh-btn kh-btn-secondary"
            disabled={!eodSnapshot}
            title={eodSnapshot ? "Export sealed EOD PDF" : "Seal Daily EOD first to unlock EOD PDF"}
            onClick={() => void handleExport("pdf")}
          >
            EOD PDF
          </button>
          <button
            className="kh-btn kh-btn-secondary"
            disabled={!eodSnapshot}
            title={eodSnapshot ? "Export sealed EOD XLSX" : "Seal Daily EOD first to unlock EOD XLSX"}
            onClick={() => void handleExport("xlsx")}
          >
            EOD XLSX
          </button>
          <button
            className="kh-btn kh-btn-secondary"
            onClick={async () => {
              try {
                const blob = await api.downloadBlob(`/api/v1/reports/gstr/export.csv?business_date=${encodeURIComponent(date)}`);
                downloadBlob(blob, `gstr-summary-${date}.csv`);
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "GSTR CSV export failed");
              }
            }}
          >
            GSTR CSV
          </button>
          <button
            className="kh-btn kh-btn-secondary"
            onClick={async () => {
              try {
                const blob = await api.downloadBlob(`/api/v1/reports/profit/export.csv?business_date=${encodeURIComponent(date)}`);
                downloadBlob(blob, `profit-breakdown-${date}.csv`);
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "Profit CSV export failed");
              }
            }}
          >
            Profit CSV
          </button>
        </div>
      </div>

      {msg && <div className="kh-card" style={{ marginBottom: 14 }}>{msg}</div>}

      {eodSnapshot && (
        <div className="kh-card" style={{ marginBottom: 16, borderColor: "#14B8A6", background: "#F0FDFA" }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap", marginBottom: 8 }}>
            <div>
              <h3 style={{ margin: 0 }}>Sealed EOD Snapshot — {eodSnapshot.business_date}</h3>
              <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
                Snapshot ID: {eodSnapshot.snapshot_id} • Branch: {eodSnapshot.branch_id} • Invoices: {eodSnapshot.sales_summary.invoice_count}
              </div>
            </div>
            <span className="kh-badge" style={{ background: "#DCFCE7", color: "#166534", fontWeight: 700 }}>SEALED</span>
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))", gap: 10, fontSize: 13 }}>
            <div>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Net Sales (Gross − Returns)</div>
              <strong>{formatPaiseINR(eodSnapshot.sales_summary.net_sales_paise)}</strong>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Returns: {formatPaiseINR(eodSnapshot.sales_summary.returns_paise)}</div>
            </div>
            <div>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Collection Mix</div>
              <strong>Cash {formatPaiseINR(eodSnapshot.sales_summary.cash_paise)}</strong>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                Digital {formatPaiseINR(eodSnapshot.sales_summary.digital_paise)} • Khata {formatPaiseINR(eodSnapshot.sales_summary.credit_to_khata_paise)}
              </div>
            </div>
            <div>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Net Profit (Sealed)</div>
              <strong>{formatPaiseINR(eodSnapshot.profit_summary.net_profit_paise)}</strong>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>OpEx: {formatPaiseINR(eodSnapshot.profit_summary.operating_expense_paise)}</div>
            </div>
            {eodSnapshot.cash_reconciliation && (
              <div>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Cash Reconciliation</div>
                <strong>Expected {formatPaiseINR(eodSnapshot.cash_reconciliation.expected_cash_paise || 0)}</strong>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                  Counted {formatPaiseINR(eodSnapshot.cash_reconciliation.counted_cash_paise || 0)} • Var {formatPaiseINR(eodSnapshot.cash_reconciliation.variance_paise || 0)}
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {showEodStock && (
        <div className="kh-card" style={{ marginBottom: 16 }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10, gap: 10, flexWrap: "wrap" }}>
            <h3 style={{ margin: 0 }}>EOD Physical Stock Verification</h3>
            <label style={{ fontSize: 12, display: "flex", gap: 8, alignItems: "center" }}>
              Damage Write-Off (Rs):
              <input
                type="number"
                step="0.01"
                className="kh-input"
                style={{ width: 110 }}
                value={damageWriteOffRs}
                onChange={(e) => setDamageWriteOffRs(e.target.value)}
              />
            </label>
          </div>
          <table className="kh-table">
            <thead>
              <tr>
                <th>SKU</th>
                <th>Item</th>
                <th>System Stock</th>
                <th>Physical Closing Qty</th>
              </tr>
            </thead>
            <tbody>
              {items.map((it) => (
                <tr key={it.item_id}>
                  <td>{it.sku}</td>
                  <td>{it.name}</td>
                  <td>{formatMilliQty(it.current_stock_milli, it.uom)}</td>
                  <td style={{ width: 140 }}>
                    <input
                      type="number"
                      step="0.001"
                      className="kh-input"
                      value={closingQtyByItem[it.item_id] ?? String(it.current_stock_milli / 1000)}
                      onChange={(e) => setClosingQtyByItem((prev) => ({ ...prev, [it.item_id]: e.target.value }))}
                    />
                  </td>
                </tr>
              ))}
              {items.length === 0 && (
                <tr>
                  <td colSpan={4} style={{ color: "var(--brand-muted)" }}>
                    No inventory items to count.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      )}

      <div className="kh-grid-2" style={{ marginBottom: 16 }}>
        <div className="kh-card">
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10, gap: 8, flexWrap: "wrap" }}>
            <h3 style={{ margin: 0 }}>Profit &amp; Cash Basis Breakdown</h3>
            <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
              {(
                [
                  ["payment", "By Mode"],
                  ["item", "By Item"],
                  ["category", "By Category"],
                  ["cashier", "By Cashier"]
                ] as const
              ).map(([k, lbl]) => (
                <button
                  key={k}
                  type="button"
                  className={`kh-btn ${profitTab === k ? "" : "kh-btn-secondary"}`}
                  style={{ padding: "4px 8px", fontSize: 11 }}
                  onClick={() => setProfitTab(k)}
                >
                  {lbl}
                </button>
              ))}
            </div>
          </div>
          {profit ? (
            <>
              <div style={{ fontSize: 13, marginBottom: 10 }}>
                Accrual Net Profit: <strong>{formatPaiseINR(profit.summary.net_profit_paise)}</strong> | Cash Collected:{" "}
                <strong>{formatPaiseINR(profit.cash_collected_paise)}</strong> | Khata Credit:{" "}
                <strong>{formatPaiseINR(profit.credit_issued_paise)}</strong>
              </div>
              {(() => {
                const rows: ProfitDimension[] =
                  profitTab === "item"
                    ? profit.by_item || []
                    : profitTab === "category"
                      ? profit.by_category || []
                      : profitTab === "cashier"
                        ? profit.by_cashier || []
                        : profit.by_payment_mode || [];
                return (
                  <table className="kh-table">
                    <thead>
                      <tr>
                        <th>Dimension</th>
                        <th>Revenue</th>
                        <th>COGS</th>
                        <th>Gross Profit</th>
                        <th>Margin</th>
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map((d) => (
                        <tr key={d.key || d.label}>
                          <td>{d.label || d.key}</td>
                          <td>{formatPaiseINR(d.revenue_paise)}</td>
                          <td>{formatPaiseINR(d.cogs_paise)}</td>
                          <td>{formatPaiseINR(d.gross_profit_paise)}</td>
                          <td>{(d.margin_bps / 100).toFixed(1)}%</td>
                        </tr>
                      ))}
                      {rows.length === 0 && (
                        <tr>
                          <td colSpan={5} style={{ color: "var(--brand-muted)" }}>
                            No breakdown rows for selected date.
                          </td>
                        </tr>
                      )}
                    </tbody>
                  </table>
                );
              })()}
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

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, flexWrap: "wrap", marginBottom: 12 }}>
          <div>
            <h3 style={{ margin: 0 }}>Monthly GST Return &amp; Tax Payable (GSTR-3B Summary)</h3>
            <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
              Output GST on Sales minus Input Tax Credit (ITC) from Purchase Bills for the selected filing month
            </div>
          </div>
          <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            <input
              type="month"
              className="kh-input"
              style={{ width: 170 }}
              value={month}
              onChange={(e) => setMonth(e.target.value)}
            />
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              onClick={async () => {
                try {
                  const blob = await api.downloadBlob(`/api/v1/reports/gstr/monthly/export.csv?month=${encodeURIComponent(month)}`);
                  downloadBlob(blob, `monthly-gst-${month}.csv`);
                } catch (err) {
                  setMsg(err instanceof Error ? err.message : "Monthly GST CSV export failed");
                }
              }}
            >
              Download Monthly GST CSV
            </button>
          </div>
        </div>

        {monthlyGst ? (
          <>
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 12, marginBottom: 14 }}>
              <div style={{ padding: 12, borderRadius: 8, background: "#F8FAFC", border: "1px solid var(--brand-border)" }}>
                <div style={{ fontSize: 11, fontWeight: 700, color: "var(--brand-muted)" }}>OUTPUT GST COLLECTED (SALES)</div>
                <div style={{ fontSize: 22, fontWeight: 800, marginTop: 4 }}>{formatPaiseINR(monthlyGst.output_tax.total_tax_paise)}</div>
                <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 4 }}>
                  Taxable: {formatPaiseINR(monthlyGst.output_tax.taxable_paise)} • Invoices: {monthlyGst.invoice_count} (B2B {monthlyGst.b2b_count} / B2C {monthlyGst.b2c_count})
                </div>
                <div style={{ fontSize: 11, color: "var(--brand-muted)", marginTop: 4 }}>
                  CGST {formatPaiseINR(monthlyGst.output_tax.cgst_paise)} • SGST {formatPaiseINR(monthlyGst.output_tax.sgst_paise)} • IGST {formatPaiseINR(monthlyGst.output_tax.igst_paise)}
                  {monthlyGst.output_tax.cess_paise > 0 ? ` • Cess ${formatPaiseINR(monthlyGst.output_tax.cess_paise)}` : ""}
                </div>
              </div>

              <div style={{ padding: 12, borderRadius: 8, background: "#F0FDF4", border: "1px solid #BBF7D0" }}>
                <div style={{ fontSize: 11, fontWeight: 700, color: "#166534" }}>INPUT TAX CREDIT — ITC (PURCHASES)</div>
                <div style={{ fontSize: 22, fontWeight: 800, color: "#15803D", marginTop: 4 }}>
                  - {formatPaiseINR(monthlyGst.input_tax_credit.total_tax_paise)}
                </div>
                <div style={{ fontSize: 12, color: "#166534", marginTop: 4 }}>
                  Purchase Taxable: {formatPaiseINR(monthlyGst.input_tax_credit.taxable_paise)} • Bills: {monthlyGst.purchase_bill_count}
                </div>
                <div style={{ fontSize: 11, color: "#166534", marginTop: 4 }}>
                  CGST {formatPaiseINR(monthlyGst.input_tax_credit.cgst_paise)} • SGST {formatPaiseINR(monthlyGst.input_tax_credit.sgst_paise)} • IGST {formatPaiseINR(monthlyGst.input_tax_credit.igst_paise)}
                  {monthlyGst.input_tax_credit.cess_paise > 0 ? ` • Cess ${formatPaiseINR(monthlyGst.input_tax_credit.cess_paise)}` : ""}
                </div>
              </div>

              <div
                style={{
                  padding: 12,
                  borderRadius: 8,
                  background: monthlyGst.status === "TAX_DUE" ? "#FEF2F2" : "#F0FDFA",
                  border: `1px solid ${monthlyGst.status === "TAX_DUE" ? "#FECACA" : "#99F6E4"}`
                }}
              >
                <div style={{ fontSize: 11, fontWeight: 700, color: monthlyGst.status === "TAX_DUE" ? "#991B1B" : "#0F766E" }}>
                  NET GST PAYABLE TO TAX DEPARTMENT
                </div>
                <div style={{ fontSize: 22, fontWeight: 800, color: monthlyGst.status === "TAX_DUE" ? "#B91C1C" : "#0F766E", marginTop: 4 }}>
                  {formatPaiseINR(monthlyGst.total_net_payable_paise)}
                </div>
                <div style={{ fontSize: 12, marginTop: 4, color: monthlyGst.status === "TAX_DUE" ? "#991B1B" : "#0F766E" }}>
                  {monthlyGst.status === "TAX_DUE"
                    ? "Net tax liability due for this month's GSTR-3B filing"
                    : monthlyGst.status === "ITC_SURPLUS"
                      ? `Excess ITC Carry-Forward: ${formatPaiseINR(monthlyGst.itc_carry_forward_paise)}`
                      : "Nil net GST liability for selected month"}
                </div>
                <div style={{ fontSize: 11, marginTop: 4, color: "var(--brand-muted)" }}>
                  CGST {formatPaiseINR(monthlyGst.net_tax_payable.cgst_paise)} • SGST {formatPaiseINR(monthlyGst.net_tax_payable.sgst_paise)} • IGST {formatPaiseINR(monthlyGst.net_tax_payable.igst_paise)}
                </div>
              </div>
            </div>

            <table className="kh-table">
              <thead>
                <tr>
                  <th>Monthly Slab Rate</th>
                  <th>Output Taxable</th>
                  <th>CGST</th>
                  <th>SGST</th>
                  <th>IGST</th>
                  <th>Cess</th>
                </tr>
              </thead>
              <tbody>
                {(monthlyGst.rate_breakdown || []).map((b) => (
                  <tr key={b.gst_rate_bps}>
                    <td>{(b.gst_rate_bps / 100).toFixed(0)}%</td>
                    <td>{formatPaiseINR(b.taxable_paise)}</td>
                    <td>{formatPaiseINR(b.cgst_paise)}</td>
                    <td>{formatPaiseINR(b.sgst_paise)}</td>
                    <td>{formatPaiseINR(b.igst_paise)}</td>
                    <td>{formatPaiseINR(b.cess_paise)}</td>
                  </tr>
                ))}
                {(monthlyGst.rate_breakdown || []).length === 0 && (
                  <tr>
                    <td colSpan={6} style={{ color: "var(--brand-muted)" }}>
                      No taxable sales recorded in {monthlyGst.month}.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </>
        ) : (
          <div style={{ color: "var(--brand-muted)", fontSize: 13 }}>Loading monthly GST calculation...</div>
        )}
      </div>

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Operating Expenses ({expenses.length})</h3>
        <form
          className="kh-form-row"
          style={{ marginBottom: 12 }}
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              await api.recordExpense(
                {
                  business_date: date,
                  category: cat,
                  description: desc,
                  amount_paise: Math.round(Number(amountRs) * 100),
                  payment_mode: expenseMode
                },
                generateIdempotencyKey("exp")
              );
              setDesc("");
              setAmountRs("");
              setMsg(`Recorded ${expenseMode} expense.`);
              void load();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Failed to record expense");
            }
          }}
        >
          <input className="kh-input" list="expense-cats" value={cat} onChange={(e) => setCat(e.target.value)} placeholder="Category" />
          <datalist id="expense-cats">
            <option value="UTILITIES" />
            <option value="RENT" />
            <option value="WAGES" />
            <option value="TRANSPORT" />
            <option value="PACKAGING" />
            <option value="TEA_SNACKS" />
            <option value="MISC" />
          </datalist>
          <input className="kh-input" value={desc} onChange={(e) => setDesc(e.target.value)} placeholder="Description" required />
          <input className="kh-input" type="number" step="0.01" min="0.01" value={amountRs} onChange={(e) => setAmountRs(e.target.value)} placeholder="Amount Rs" required />
          <select className="kh-select" value={expenseMode} onChange={(e) => setExpenseMode(e.target.value as "CASH_DRAWER" | "PETTY_CASH" | "BANK_UPI")}>
            <option value="CASH_DRAWER">Cash Drawer</option>
            <option value="PETTY_CASH">Petty Cash</option>
            <option value="BANK_UPI">Bank / UPI</option>
          </select>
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
        {expensesNextCursor && (
          <div style={{ marginTop: 10 }}>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              onClick={async () => {
                const more = await api.listExpenses({ business_date: date, limit: 100, cursor: expensesNextCursor });
                setExpenses((prev) => [...prev, ...(more.expenses || [])]);
                setExpensesNextCursor(more.next_cursor);
              }}
            >
              Load More Expenses
            </button>
          </div>
        )}
      </div>
    </ErpAppShell>
  );
}
