"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  formatPaiseINR,
  generateIdempotencyKey,
  type OfflineConflict,
  type SaleInvoice
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

export default function SalesPage() {
  const { api, session } = useAuth();
  const [sales, setSales] = useState<SaleInvoice[]>([]);
  const [conflicts, setConflicts] = useState<OfflineConflict[]>([]);
  const [selectedInvoice, setSelectedInvoice] = useState<SaleInvoice | null>(null);
  const [returnType, setReturnType] = useState<"PARTIAL_RETURN" | "VOID">("PARTIAL_RETURN");
  const [reasonCode, setReasonCode] = useState("CUSTOMER_RETURN");
  const [approvedBy, setApprovedBy] = useState("");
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

  async function handleReturnOrVoid(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedInvoice) return;
    setStatusMsg("");
    try {
      await api.returnOrVoidSale(
        {
          original_invoice_id: selectedInvoice.invoice_id,
          return_type: returnType,
          reason_code: reasonCode,
          approved_by: approvedBy || undefined,
          lines: selectedInvoice.lines.map((l) => ({ item_id: l.item_id, qty_milli: l.qty_milli }))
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
        <h3 style={{ marginTop: 0 }}>Sales Invoices &amp; Returns</h3>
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
                <td>{inv.invoice_number}</td>
                <td>{inv.business_date}</td>
                <td>{formatPaiseINR(inv.grand_total_paise)}</td>
                <td>{formatPaiseINR(inv.gross_profit_paise)}</td>
                <td>
                  <span className="kh-badge">{inv.status}</span>
                </td>
                <td>
                  <button className="kh-btn kh-btn-secondary" onClick={() => setSelectedInvoice(inv)}>
                    Return / Void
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
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr", gap: 10, marginBottom: 10 }}>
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
              </tr>
            ))}
            {conflicts.length === 0 && (
              <tr>
                <td colSpan={4} style={{ color: "var(--brand-muted)" }}>
                  No quarantined offline conflicts.
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </ErpAppShell>
  );
}
