"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  type OfflineConflict,
  type SaleInvoice
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

export default function SalesPage() {
  const { api, session, branding } = useAuth();
  const [sales, setSales] = useState<SaleInvoice[]>([]);
  const [conflicts, setConflicts] = useState<OfflineConflict[]>([]);
  const [selectedInvoice, setSelectedInvoice] = useState<SaleInvoice | null>(null);
  const [receiptInvoice, setReceiptInvoice] = useState<SaleInvoice | null>(null);
  const [resolvingConflictId, setResolvingConflictId] = useState<string | null>(null);
  const [resolveNote, setResolveNote] = useState("Reconciled after stock/credit verification");
  const [returnType, setReturnType] = useState<"PARTIAL_RETURN" | "VOID">("PARTIAL_RETURN");
  const [reasonCode, setReasonCode] = useState("CUSTOMER_RETURN");
  const [approvedBy, setApprovedBy] = useState("");
  const [returnQtyByItem, setReturnQtyByItem] = useState<Record<string, string>>({});
  const [statusMsg, setStatusMsg] = useState("");

  const load = useCallback(async () => {
    if (!session?.access_token) {
      setStatusMsg("Sign in at /login to load sales invoices.");
      return;
    }
    try {
      const [sRes, cRes] = await Promise.allSettled([api.listSales(), api.listOfflineConflicts()]);
      if (sRes.status === "fulfilled") {
        setSales(sRes.value.sales || []);
      } else {
        setStatusMsg(sRes.reason instanceof Error ? sRes.reason.message : "Failed to load invoices");
      }
      if (cRes.status === "fulfilled") setConflicts(cRes.value.conflicts || []);
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Failed to load sales data");
    }
  }, [api, session]);

  useEffect(() => {
    void load();
  }, [load]);

  function openReturnPanel(inv: SaleInvoice) {
    setSelectedInvoice(inv);
    setReturnType("PARTIAL_RETURN");
    const init: Record<string, string> = {};
    for (const l of inv.lines) {
      init[l.item_id] = String(l.qty_milli / 1000);
    }
    setReturnQtyByItem(init);
  }

  async function handleReturnOrVoid(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedInvoice) return;
    setStatusMsg("");
    try {
      const lines = selectedInvoice.lines
        .map((l) => ({
          item_id: l.item_id,
          qty_milli: returnType === "VOID" ? l.qty_milli : Math.round(Number(returnQtyByItem[l.item_id] || 0) * 1000)
        }))
        .filter((l) => l.qty_milli > 0);
      await api.returnOrVoidSale(
        {
          original_invoice_id: selectedInvoice.invoice_id,
          return_type: returnType,
          reason_code: reasonCode,
          approved_by: approvedBy || undefined,
          lines
        },
        generateIdempotencyKey("ret")
      );
      setStatusMsg(`${returnType} processed for ${selectedInvoice.invoice_number}`);
      setSelectedInvoice(null);
      void load();
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Return/Void failed");
    }
  }

  return (
    <ErpAppShell>
      {statusMsg && <div className="kh-card" style={{ marginBottom: 14 }}>{statusMsg}</div>}

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
          <h3 style={{ margin: 0 }}>Sales Invoices &amp; Returns</h3>
          <button
            type="button"
            className="kh-btn kh-btn-secondary"
            onClick={() => {
              void load();
              setStatusMsg("Refreshed sales invoices.");
            }}
          >
            Refresh
          </button>
        </div>
        <table className="kh-table">
          <thead>
            <tr>
              <th>Invoice #</th>
              <th>Date</th>
              <th>Total</th>
              <th>Profit</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {sales.map((inv) => (
              <tr key={inv.invoice_id}>
                <td>
                  <div>{inv.invoice_number}</div>
                  {inv.offline_receipt_ref && (
                    <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                      Mobile Ref: {inv.offline_receipt_ref}
                    </div>
                  )}
                </td>
                <td>{inv.business_date}</td>
                <td>{formatPaiseINR(inv.grand_total_paise)}</td>
                <td>{formatPaiseINR(inv.gross_profit_paise)}</td>
                <td>
                  <span className="kh-badge">{inv.status}</span>
                </td>
                <td style={{ display: "flex", gap: 6 }}>
                  <button
                    className="kh-btn kh-btn-secondary"
                    onClick={() => setReceiptInvoice(inv)}
                  >
                    Print
                  </button>
                  <button
                    className="kh-btn kh-btn-secondary"
                    disabled={inv.status === "FULL_RETURN" || inv.status === "VOIDED"}
                    onClick={() => openReturnPanel(inv)}
                  >
                    {inv.status === "FULL_RETURN" || inv.status === "VOIDED" ? "Closed" : "Return / Void"}
                  </button>
                </td>
              </tr>
            ))}
            {sales.length === 0 && (
              <tr>
                <td colSpan={6} style={{ color: "var(--brand-muted)" }}>
                  No invoices found.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {selectedInvoice && (
        <form onSubmit={handleReturnOrVoid} className="kh-card" style={{ marginBottom: 16 }}>
          <h4 style={{ marginTop: 0 }}>Process Return / Void — {selectedInvoice.invoice_number}</h4>
          <div className="kh-form-row" style={{ gap: 10, marginBottom: 10 }}>
            <select className="kh-select" value={returnType} onChange={(e) => setReturnType(e.target.value as "PARTIAL_RETURN" | "VOID")}>
              <option value="PARTIAL_RETURN">PARTIAL_RETURN</option>
              <option value="VOID">VOID (Requires Supervisor)</option>
            </select>
            <input className="kh-input" value={reasonCode} onChange={(e) => setReasonCode(e.target.value)} placeholder="Reason code" />
            <input
              className="kh-input"
              value={approvedBy}
              onChange={(e) => setApprovedBy(e.target.value)}
              placeholder="Supervisor ID (required for VOID)"
            />
          </div>
          {returnType === "PARTIAL_RETURN" && (
            <table className="kh-table" style={{ marginBottom: 12 }}>
              <thead>
                <tr>
                  <th>Item</th>
                  <th>Sold Qty</th>
                  <th>Return Qty</th>
                </tr>
              </thead>
              <tbody>
                {selectedInvoice.lines.map((l) => (
                  <tr key={l.item_id}>
                    <td>{l.name} ({l.sku})</td>
                    <td>{formatMilliQty(l.qty_milli)}</td>
                    <td style={{ width: 140 }}>
                      <input
                        type="number"
                        step="0.001"
                        min="0"
                        max={l.qty_milli / 1000}
                        className="kh-input"
                        value={returnQtyByItem[l.item_id] ?? "0"}
                        onChange={(e) =>
                          setReturnQtyByItem((prev) => ({ ...prev, [l.item_id]: e.target.value }))
                        }
                      />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
          <div style={{ display: "flex", gap: 8 }}>
            <button type="submit" className="kh-btn kh-btn-danger">
              Confirm {returnType}
            </button>
            <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setSelectedInvoice(null)}>
              Cancel
            </button>
          </div>
        </form>
      )}

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Offline Sync Quarantine Queue ({conflicts.length})</h3>
        <table className="kh-table">
          <thead>
            <tr>
              <th>Idempotency Key</th>
              <th>Txn ID</th>
              <th>Reason</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {conflicts.map((c) => (
              <tr key={c.conflict_id}>
                <td>{c.idempotency_key || c.conflict_id}</td>
                <td>{c.txn_id}</td>
                <td>{c.conflict_reason}</td>
                <td>
                  <span className="kh-badge">{c.status}</span>
                </td>
                <td>
                  {c.status === "OPEN" ? (
                    resolvingConflictId === c.conflict_id ? (
                      <div style={{ display: "flex", gap: 6, alignItems: "center" }}>
                        <input
                          className="kh-input"
                          style={{ width: 200 }}
                          value={resolveNote}
                          onChange={(e) => setResolveNote(e.target.value)}
                          placeholder="Resolution note"
                        />
                        <button
                          className="kh-btn"
                          onClick={async () => {
                            try {
                              await api.resolveOfflineConflict(c.conflict_id, resolveNote.trim() || "Resolved by supervisor", generateIdempotencyKey("res"));
                              setResolvingConflictId(null);
                              setStatusMsg(`Resolved offline conflict ${c.conflict_id}`);
                              void load();
                            } catch (err) {
                              setStatusMsg(err instanceof Error ? err.message : "Failed to resolve conflict");
                            }
                          }}
                        >
                          Save
                        </button>
                        <button className="kh-btn kh-btn-secondary" onClick={() => setResolvingConflictId(null)}>
                          Cancel
                        </button>
                      </div>
                    ) : (
                      <button
                        className="kh-btn kh-btn-secondary"
                        onClick={() => {
                          setResolveNote("Reconciled after stock/credit verification");
                          setResolvingConflictId(c.conflict_id);
                        }}
                      >
                        Resolve
                      </button>
                    )
                  ) : (
                    <span style={{ fontSize: 12, color: "var(--brand-muted)" }}>Resolved</span>
                  )}
                </td>
              </tr>
            ))}
            {conflicts.length === 0 && (
              <tr>
                <td colSpan={5} style={{ color: "var(--brand-muted)" }}>
                  No quarantined offline conflicts.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {receiptInvoice && (
        <div
          className="kh-print-sheet"
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.45)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 60
          }}
        >
          <div className="kh-card kh-print-sheet" style={{ width: "100%", maxWidth: 460, padding: 20, background: "#fff" }}>
            <div style={{ textAlign: "center", borderBottom: "1px dashed #cbd5e1", paddingBottom: 10, marginBottom: 10 }}>
              <div style={{ fontWeight: 800, fontSize: 18 }}>{branding.companyName}</div>
              {branding.invoiceHeader && <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>{branding.invoiceHeader}</div>}
              <div style={{ fontSize: 12, marginTop: 4 }}>
                Tax Invoice: <strong>{receiptInvoice.invoice_number}</strong> • Date: {receiptInvoice.business_date}
              </div>
              {receiptInvoice.offline_receipt_ref && (
                <div style={{ fontSize: 11, color: "var(--brand-muted)", marginTop: 2 }}>
                  Mobile Ref: {receiptInvoice.offline_receipt_ref}
                </div>
              )}
            </div>
            <table className="kh-table" style={{ marginBottom: 10 }}>
              <thead>
                <tr>
                  <th>Item</th>
                  <th>Qty</th>
                  <th>Tax</th>
                  <th>Total</th>
                </tr>
              </thead>
              <tbody>
                {receiptInvoice.lines.map((l, i) => (
                  <tr key={`${l.item_id}-${i}`}>
                    <td>{l.name}</td>
                    <td>{formatMilliQty(l.qty_milli)}</td>
                    <td>{formatPaiseINR(l.cgst_paise + l.sgst_paise + l.igst_paise)}</td>
                    <td>{formatPaiseINR(l.line_total_paise)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <div style={{ fontSize: 13, lineHeight: 1.7, borderTop: "1px dashed #cbd5e1", paddingTop: 8 }}>
              <div>Taxable: {formatPaiseINR(receiptInvoice.taxable_total_paise)} | GST: {formatPaiseINR(receiptInvoice.tax_total_paise)}</div>
              <div style={{ fontWeight: 800, fontSize: 15 }}>Grand Total: {formatPaiseINR(receiptInvoice.grand_total_paise)}</div>
              <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
                Cash: {formatPaiseINR(receiptInvoice.payments.cash_paise)} | Digital: {formatPaiseINR(receiptInvoice.payments.digital_paise)} | Khata Credit:{" "}
                {formatPaiseINR(receiptInvoice.payments.credit_to_khata_paise)}
              </div>
              {branding.invoiceFooter && <div style={{ textAlign: "center", marginTop: 8, fontSize: 11 }}>{branding.invoiceFooter}</div>}
            </div>
            <div className="no-print" style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 14 }}>
              <button className="kh-btn kh-btn-secondary" onClick={() => setReceiptInvoice(null)}>
                Close
              </button>
              <button className="kh-btn" onClick={() => window.print()}>
                Print / Save PDF
              </button>
            </div>
          </div>
        </div>
      )}
    </ErpAppShell>
  );
}
