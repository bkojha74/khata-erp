"use client";

import React, { useEffect } from "react";
import Link from "next/link";
import {
  formatMilliQty,
  formatPaiseINR,
  resolveBranchName,
  type Branch,
  type Customer,
  type InventoryItem,
  type SaleInvoice
} from "@khata/shared-types";

export interface PopupMetricTile {
  label: string;
  value: string;
  bg: string;
  valueColor?: string;
}

export function SummaryStrip({ tiles }: { tiles: PopupMetricTile[] }) {
  return (
    <div className="kh-grid-4">
      {tiles.map((t) => (
        <div key={t.label} style={{ padding: 10, borderRadius: 8, background: t.bg }}>
          <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{t.label}</div>
          <strong style={{ fontSize: 16, color: t.valueColor || "var(--brand-text)" }}>{t.value}</strong>
        </div>
      ))}
    </div>
  );
}

export function InvoicesDetailTable({
  invoices,
  branches,
  customerMap,
  emptyMessage
}: {
  invoices: SaleInvoice[];
  branches: Branch[];
  customerMap: Map<string, Customer>;
  emptyMessage: string;
}) {
  if (invoices.length === 0) {
    return (
      <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
        {emptyMessage}
      </div>
    );
  }
  return (
    <table className="kh-table">
      <thead>
        <tr>
          <th>Invoice #</th>
          <th>Branch / Date</th>
          <th>Customer</th>
          <th>Payment Split</th>
          <th>Total</th>
        </tr>
      </thead>
      <tbody>
        {invoices.slice(0, 25).map((inv) => {
          const cust = inv.customer_id ? customerMap.get(inv.customer_id) : undefined;
          return (
            <tr key={inv.invoice_id}>
              <td>
                <strong>{inv.invoice_number}</strong>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                  {inv.lines?.length || 0} item(s) • {inv.status}
                </div>
              </td>
              <td>
                <div>{resolveBranchName(inv.branch_id, branches)}</div>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                  {inv.business_date || inv.created_at?.slice(0, 10)}
                </div>
              </td>
              <td>{cust ? cust.name : "Walk-in Customer"}</td>
              <td style={{ fontSize: 11 }}>
                {inv.payments?.cash_paise > 0 && <div>Cash: {formatPaiseINR(inv.payments.cash_paise)}</div>}
                {inv.payments?.digital_paise > 0 && <div>UPI: {formatPaiseINR(inv.payments.digital_paise)}</div>}
                {inv.payments?.credit_to_khata_paise > 0 && (
                  <div style={{ color: "#B45309" }}>Khata: {formatPaiseINR(inv.payments.credit_to_khata_paise)}</div>
                )}
              </td>
              <td>
                <strong>{formatPaiseINR(inv.grand_total_paise)}</strong>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

export function InventorySkusDetailTable({
  items,
  branches,
  emptyMessage,
  actionLabel,
  onItemAction
}: {
  items: InventoryItem[];
  branches: Branch[];
  emptyMessage: string;
  actionLabel?: string;
  onItemAction?: (item: InventoryItem) => void;
}) {
  if (items.length === 0) {
    return (
      <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
        {emptyMessage}
      </div>
    );
  }
  return (
    <table className="kh-table">
      <thead>
        <tr>
          <th>Product</th>
          <th>Branch</th>
          <th>Stock / Alert</th>
          <th>Sale Price</th>
          <th>WAC Cost</th>
          {onItemAction && <th />}
        </tr>
      </thead>
      <tbody>
        {items.slice(0, 40).map((it) => {
          const out = it.current_stock_milli <= 0;
          const low = !out && it.current_stock_milli <= it.reorder_level_milli;
          return (
            <tr key={it.item_id}>
              <td>
                <div style={{ fontWeight: 700 }}>{it.name}</div>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{it.sku}</div>
              </td>
              <td>
                <span className="kh-badge" style={{ background: "#E0F2FE", color: "#0369A1", fontSize: 11 }}>
                  {resolveBranchName(it.branch_id, branches)}
                </span>
              </td>
              <td>
                <span style={{ fontWeight: 700, color: out ? "#DC2626" : low ? "#D97706" : "#15803D" }}>
                  {formatMilliQty(it.current_stock_milli, it.uom)}
                </span>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                  Alert ≤ {formatMilliQty(it.reorder_level_milli, it.uom)}
                </div>
              </td>
              <td>
                <strong>{formatPaiseINR(it.selling_price_paise)}</strong>
              </td>
              <td>{formatPaiseINR(it.wac_cost_paise)}</td>
              {onItemAction && (
                <td style={{ textAlign: "right" }}>
                  <button type="button" className="kh-btn kh-btn-secondary" disabled={out} onClick={() => onItemAction(it)}>
                    {actionLabel || "Open"}
                  </button>
                </td>
              )}
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

export function CustomersDetailTable({
  customers,
  emptyMessage
}: {
  customers: Customer[];
  emptyMessage: string;
}) {
  if (customers.length === 0) {
    return (
      <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
        {emptyMessage}
      </div>
    );
  }
  return (
    <table className="kh-table">
      <thead>
        <tr>
          <th>Customer</th>
          <th>Phone</th>
          <th>Current Due</th>
          <th>Credit Limit</th>
          <th>GSTIN</th>
        </tr>
      </thead>
      <tbody>
        {customers.slice(0, 40).map((c) => (
          <tr key={c.customer_id}>
            <td>
              <strong>{c.name}</strong>
            </td>
            <td>{c.phone}</td>
            <td style={{ fontWeight: 700, color: c.current_balance_paise > 0 ? "#B45309" : "#15803D" }}>
              {formatPaiseINR(c.current_balance_paise)}
            </td>
            <td>{formatPaiseINR(c.credit_limit_paise)}</td>
            <td style={{ fontSize: 11, color: "var(--brand-muted)" }}>{c.gstin || "—"}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function DetailPopupModal({
  open,
  title,
  subtitle,
  onClose,
  footerHref,
  footerLabel,
  footerButtonLabel,
  onFooterButtonClick,
  children
}: {
  open: boolean;
  title: string;
  subtitle?: string;
  onClose: () => void;
  footerHref?: string;
  footerLabel?: string;
  footerButtonLabel?: string;
  onFooterButtonClick?: () => void;
  children: React.ReactNode;
}) {
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onClose]);

  if (!open) return null;

  return (
    <div
      className="no-print"
      onClick={onClose}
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
        aria-label={title}
        className="kh-card"
        onClick={(e) => e.stopPropagation()}
        style={{
          width: "100%",
          maxWidth: 800,
          maxHeight: "86vh",
          overflowY: "auto",
          padding: 20,
          boxShadow: "0 20px 48px rgba(0,0,0,0.28)",
          display: "grid",
          gap: 14
        }}
      >
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 12 }}>
          <div>
            <h3 style={{ margin: 0, fontSize: 18 }}>{title}</h3>
            {subtitle && <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 2 }}>{subtitle}</div>}
          </div>
          <button type="button" aria-label="Close modal" className="kh-btn kh-btn-secondary" onClick={onClose}>
            ×
          </button>
        </div>

        {children}

        <div
          style={{
            display: "flex",
            justifyContent: "space-between",
            alignItems: "center",
            gap: 8,
            flexWrap: "wrap",
            paddingTop: 8,
            borderTop: "1px solid var(--brand-border)"
          }}
        >
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            {footerHref && footerLabel && (
              <Link href={footerHref} className="kh-btn kh-btn-secondary" style={{ textDecoration: "none" }} onClick={onClose}>
                {footerLabel}
              </Link>
            )}
            {footerButtonLabel && onFooterButtonClick && (
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => {
                  onFooterButtonClick();
                  onClose();
                }}
              >
                {footerButtonLabel}
              </button>
            )}
          </div>
          <button type="button" className="kh-btn" onClick={onClose}>
            Close
          </button>
        </div>
      </div>
    </div>
  );
}
