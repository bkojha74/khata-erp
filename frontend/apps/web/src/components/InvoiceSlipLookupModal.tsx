"use client";

import React, { useEffect, useState } from "react";
import {
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  resolveBranchName,
  type Customer,
  type KhataEntry,
  type SaleInvoice
} from "@khata/shared-types";
import { useAuth } from "../context/AuthContext";
import { formatFriendlyError } from "../lib/errors";

interface InvoiceSlipLookupModalProps {
  open: boolean;
  onClose: () => void;
  onSettled?: (msg: string) => void;
}

export function InvoiceSlipLookupModal({ open, onClose, onSettled }: InvoiceSlipLookupModalProps) {
  const { api, session, branches } = useAuth();
  const [query, setQuery] = useState("");
  const [sales, setSales] = useState<SaleInvoice[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [selected, setSelected] = useState<SaleInvoice | null>(null);
  const [selectedEntries, setSelectedEntries] = useState<KhataEntry[]>([]);
  const [releasedIds, setReleasedIds] = useState<Record<string, boolean>>({});
  const [payMode, setPayMode] = useState<"CASH" | "UPI">("CASH");
  const [payAmountRs, setPayAmountRs] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, busy, onClose]);

  useEffect(() => {
    if (!open || !session?.access_token) return;
    setErr("");
    try {
      const saved = window.localStorage.getItem(`khata_released_slips_${session.tenant_id}`);
      if (saved) setReleasedIds(JSON.parse(saved) as Record<string, boolean>);
    } catch {
      // ignore storage errors
    }
    void Promise.allSettled([api.listSales(), api.listCustomers()]).then(([sRes, cRes]) => {
      if (sRes.status === "fulfilled") setSales(sRes.value.sales || []);
      if (cRes.status === "fulfilled") setCustomers(cRes.value.customers || []);
    });
  }, [open, session, api]);

  if (!open) return null;

  const customerMap = new Map(customers.map((c) => [c.customer_id, c]));
  const q = query.trim().toLowerCase();
  const matches = sales.filter((inv) => {
    if (!q) return true;
    const cust = inv.customer_id ? customerMap.get(inv.customer_id) : undefined;
    return (
      inv.invoice_number.toLowerCase().includes(q) ||
      (inv.offline_receipt_ref || "").toLowerCase().includes(q) ||
      inv.invoice_id.toLowerCase().includes(q) ||
      (cust?.name || "").toLowerCase().includes(q) ||
      (cust?.phone || "").toLowerCase().includes(q)
    );
  });

  function markReleasedLocal(invId: string) {
    const next = { ...releasedIds, [invId]: true };
    setReleasedIds(next);
    if (session?.tenant_id) {
      try {
        window.localStorage.setItem(`khata_released_slips_${session.tenant_id}`, JSON.stringify(next));
      } catch {
        // ignore
      }
    }
  }

  function isInvoiceKhataSettled(inv: SaleInvoice, cust?: Customer, ledgerEntries?: KhataEntry[]): boolean {
    const khataOnBill = inv.payments?.credit_to_khata_paise || 0;
    if (khataOnBill <= 0) return true;
    if (releasedIds[inv.invoice_id]) return true;
    if (cust && cust.current_balance_paise <= 0) return true;
    if (ledgerEntries?.some((e) => e.source_type === "PAYMENT_IN" && (e.notes || "").includes(inv.invoice_number))) {
      return true;
    }
    return false;
  }

  async function selectInvoice(inv: SaleInvoice) {
    setSelected(inv);
    setSelectedEntries([]);
    setErr("");
    const cust = inv.customer_id ? customerMap.get(inv.customer_id) : undefined;
    const khataOnBill = inv.payments?.credit_to_khata_paise || 0;
    let entries: KhataEntry[] = [];
    if (inv.customer_id && khataOnBill > 0) {
      try {
        const ledger = await api.getCustomerLedger(inv.customer_id);
        entries = ledger.entries || [];
        setSelectedEntries(entries);
      } catch {
        // keep summary state
      }
    }
    if (isInvoiceKhataSettled(inv, cust, entries)) {
      setPayAmountRs("");
      return;
    }
    const custDue = Math.max(0, cust?.current_balance_paise || 0);
    const suggested = custDue > 0 ? Math.min(khataOnBill, custDue) : khataOnBill;
    setPayAmountRs(suggested > 0 ? (suggested / 100).toFixed(2) : "");
  }

  async function handleCollectAndRelease(e: React.FormEvent) {
    e.preventDefault();
    if (!selected?.customer_id) return;
    const amountPaise = Math.round(Number(payAmountRs || 0) * 100);
    if (amountPaise <= 0) {
      setErr("Enter a positive payment amount.");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await api.postKhataEntry(
        {
          customer_id: selected.customer_id,
          direction: "CREDIT",
          source_type: "PAYMENT_IN",
          amount_paise: amountPaise,
          payment_mode: payMode,
          notes: `Counter slip payment & pickup for ${selected.invoice_number}`
        },
        generateIdempotencyKey("slip")
      );
      markReleasedLocal(selected.invoice_id);
      const refreshedCust = await api.listCustomers();
      setCustomers(refreshedCust.customers || []);
      onSettled?.(`Collected ${formatPaiseINR(amountPaise)} (${payMode}) for ${selected.invoice_number} — items released.`);
      onClose();
    } catch (error) {
      setErr(formatFriendlyError(error, "Failed to record slip payment"));
    } finally {
      setBusy(false);
    }
  }

  const selCust = selected?.customer_id ? customerMap.get(selected.customer_id) : undefined;
  const paidOnBill = (selected?.payments?.cash_paise || 0) + (selected?.payments?.digital_paise || 0);
  const khataOnBill = selected?.payments?.credit_to_khata_paise || 0;
  const selSettled = selected ? isInvoiceKhataSettled(selected, selCust, selectedEntries) : true;

  return (
    <div
      className="no-print"
      onClick={() => {
        if (!busy) onClose();
      }}
      style={{
        position: "fixed",
        inset: 0,
        background: "rgba(15, 23, 42, 0.55)",
        display: "grid",
        placeItems: "center",
        padding: 16,
        zIndex: 90
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Invoice Slip Lookup and Counter Pickup"
        onClick={(e) => e.stopPropagation()}
        className="kh-card"
        style={{ width: "100%", maxWidth: 680, maxHeight: "88vh", overflowY: "auto", padding: 20, boxShadow: "0 20px 44px rgba(0,0,0,0.28)" }}
      >
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
          <div>
            <h3 style={{ margin: 0 }}>Invoice / Slip Lookup &amp; Counter Pickup</h3>
            <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
              Verify an online or cross-branch invoice slip, accept pending payment, and hand over items.
            </div>
          </div>
          <button type="button" aria-label="Close modal" className="kh-btn kh-btn-secondary" onClick={onClose}>
            ×
          </button>
        </div>

        <input
          className="kh-input"
          autoFocus
          placeholder="Enter Invoice # (e.g. INV/26-27/000001), Offline Ref, Customer Name or Phone..."
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          style={{ marginBottom: 12 }}
        />

        {err && (
          <div style={{ padding: 8, borderRadius: 6, background: "#FEF2F2", color: "#B91C1C", fontSize: 12, marginBottom: 10 }}>
            {err}
          </div>
        )}

        <div style={{ display: "grid", gap: 8, maxHeight: 220, overflowY: "auto", marginBottom: 14 }}>
          {matches.slice(0, 12).map((inv) => {
            const c = inv.customer_id ? customerMap.get(inv.customer_id) : undefined;
            const active = selected?.invoice_id === inv.invoice_id;
            const settled = isInvoiceKhataSettled(inv, c);
            return (
              <button
                key={inv.invoice_id}
                type="button"
                onClick={() => void selectInvoice(inv)}
                style={{
                  textAlign: "left",
                  padding: "9px 12px",
                  borderRadius: 8,
                  border: `1px solid ${active ? "var(--brand-primary)" : "var(--brand-border)"}`,
                  background: active ? "#F0FDFA" : "var(--brand-surface)",
                  cursor: "pointer",
                  display: "flex",
                  justifyContent: "space-between",
                  alignItems: "center",
                  gap: 10
                }}
              >
                <div>
                  <div style={{ fontWeight: 700, fontSize: 13 }}>
                    {inv.invoice_number}{" "}
                    <span className="kh-badge" style={{ fontSize: 10 }}>
                      {resolveBranchName(inv.branch_id, branches)}
                    </span>
                  </div>
                  <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                    {inv.business_date} • {c ? `${c.name} (${c.phone})` : "Walk-in Customer"} • {inv.lines.length} item(s)
                  </div>
                </div>
                <div style={{ textAlign: "right" }}>
                  <div style={{ fontWeight: 700, fontSize: 13 }}>{formatPaiseINR(inv.grand_total_paise)}</div>
                  <span className="kh-badge" style={{ fontSize: 10, background: settled ? "#DCFCE7" : "#FEF3C7", color: settled ? "#15803D" : "#92400E" }}>
                    {settled ? (releasedIds[inv.invoice_id] ? "RELEASED" : "PAID") : "KHATA DUE"}
                  </span>
                </div>
              </button>
            );
          })}
          {matches.length === 0 && (
            <div style={{ fontSize: 12, color: "var(--brand-muted)", padding: 10 }}>No matching invoice or slip found.</div>
          )}
        </div>

        {selected && (
          <div style={{ borderTop: "1px solid var(--brand-border)", paddingTop: 12, display: "grid", gap: 10 }}>
            <div style={{ display: "flex", justifyContent: "space-between", flexWrap: "wrap", gap: 8, fontSize: 13 }}>
              <div>
                <strong>Slip:</strong> {selected.invoice_number} ({resolveBranchName(selected.branch_id, branches)})
              </div>
              <div>
                <strong>Customer:</strong>{" "}
                {selCust
                  ? `${selCust.name} (Khata Bal: ${formatPaiseINR(selCust.current_balance_paise)})`
                  : "Walk-in"}
              </div>
            </div>

            <table className="kh-table">
              <thead>
                <tr>
                  <th>Item to Deliver</th>
                  <th>Qty</th>
                  <th>Total</th>
                </tr>
              </thead>
              <tbody>
                {selected.lines.map((ln, idx) => (
                  <tr key={`${ln.item_id}-${idx}`}>
                    <td>{ln.name} ({ln.sku})</td>
                    <td>{formatMilliQty(ln.qty_milli)}</td>
                    <td>{formatPaiseINR(ln.line_total_paise)}</td>
                  </tr>
                ))}
              </tbody>
            </table>

            <div style={{ display: "flex", justifyContent: "space-between", fontSize: 12, background: "var(--brand-surface)", padding: 10, borderRadius: 8 }}>
              <span>Paid Cash/UPI: <strong>{formatPaiseINR(paidOnBill)}</strong></span>
              <span>On Khata: <strong>{formatPaiseINR(khataOnBill)}</strong></span>
              <span>Grand Total: <strong>{formatPaiseINR(selected.grand_total_paise)}</strong></span>
            </div>

            {selected.customer_id && !selSettled ? (
              <form onSubmit={handleCollectAndRelease} className="kh-form-row" style={{ alignItems: "flex-end" }}>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Collect Payment (INR) *</label>
                  <input
                    type="number"
                    step="0.01"
                    min="1"
                    className="kh-input"
                    value={payAmountRs}
                    onChange={(e) => setPayAmountRs(e.target.value)}
                    required
                  />
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Mode</label>
                  <select className="kh-select" value={payMode} onChange={(e) => setPayMode(e.target.value as "CASH" | "UPI")}>
                    <option value="CASH">Cash</option>
                    <option value="UPI">Digital / UPI</option>
                  </select>
                </div>
                <button type="submit" className="kh-btn" disabled={busy}>
                  {busy ? "Recording..." : "Collect Payment & Release Items"}
                </button>
              </form>
            ) : (
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                <span className="kh-badge" style={{ background: "#DCFCE7", color: "#15803D" }}>
                  ✓ {releasedIds[selected.invoice_id] ? "Payment Settled & Items Released" : "Paid / Settled — Ready to Release Items at Counter"}
                </span>
                <button
                  type="button"
                  className="kh-btn"
                  onClick={() => {
                    markReleasedLocal(selected.invoice_id);
                    onSettled?.(`Verified settled slip ${selected.invoice_number} — items released at counter.`);
                    onClose();
                  }}
                >
                  Confirm Handover &amp; Close
                </button>
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
