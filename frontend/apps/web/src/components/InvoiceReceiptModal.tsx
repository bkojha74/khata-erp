"use client";

import React, { useEffect } from "react";
import {
  formatMilliQty,
  formatPaiseINR,
  type CustomerOrder,
  type SaleInvoice,
  type TaxProfile,
  type TenantBranding
} from "@khata/shared-types";
import { readCounterPrefs } from "../lib/counterPrefs";
import { UpiQrCard } from "./UpiQrCard";

export function InvoiceReceiptModal({
  invoice,
  order,
  branding,
  taxProfile,
  customerPhone,
  onClose
}: {
  invoice?: SaleInvoice | null;
  order?: CustomerOrder | null;
  branding: TenantBranding;
  taxProfile?: TaxProfile | null;
  customerPhone?: string;
  onClose: () => void;
}) {
  const prefs = readCounterPrefs();
  const compact = prefs.compactReceipt;
  const hasContent = Boolean(invoice || order);

  useEffect(() => {
    if (!hasContent || typeof document === "undefined") return;
    document.body.classList.add("kh-has-print-modal");
    const printTimer = prefs.autoPrintReceipt ? window.setTimeout(() => window.print(), 250) : undefined;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => {
      if (printTimer !== undefined) window.clearTimeout(printTimer);
      document.body.classList.remove("kh-has-print-modal");
      window.removeEventListener("keydown", onKey);
    };
  }, [hasContent, onClose, prefs.autoPrintReceipt, invoice?.invoice_id]);

  if (!hasContent) return null;

  const lines = invoice?.lines || order?.lines || [];
  const invoiceNumber = invoice?.invoice_number || order?.invoice_number || order?.order_number || "-";
  const businessDate = invoice?.business_date || order?.created_at?.slice(0, 10) || "";
  const grandTotal = invoice?.grand_total_paise ?? order?.final_total_paise ?? 0;
  const taxableTotal = invoice?.taxable_total_paise ?? grandTotal;
  const taxTotal = invoice?.tax_total_paise ?? 0;
  const discountTotal = (invoice?.discount_total_paise ?? 0) + (order?.extra_discount_paise ?? 0);
  const roundOff = invoice?.round_off_paise ?? 0;

  return (
    <div
      className="kh-print-sheet"
      onClick={onClose}
      style={{
        position: "fixed",
        inset: 0,
        background: "rgba(15, 23, 42, 0.5)",
        display: "grid",
        placeItems: "center",
        padding: 16,
        zIndex: 95
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={`Invoice ${invoiceNumber}`}
        className="kh-card kh-print-sheet"
        onClick={(e) => e.stopPropagation()}
        style={{
          width: "100%",
          maxWidth: compact ? 340 : 500,
          maxHeight: "90vh",
          overflowY: "auto",
          padding: compact ? 14 : 20,
          background: "#fff",
          fontSize: compact ? 12 : 13
        }}
      >
        <div style={{ textAlign: "center", borderBottom: "1px dashed #cbd5e1", paddingBottom: 10, marginBottom: 10 }}>
          {branding.logoLightUrl && !compact && (
            <img
              src={branding.logoLightUrl}
              alt={branding.companyName}
              style={{ maxHeight: 40, objectFit: "contain", marginBottom: 6 }}
            />
          )}
          <div style={{ fontWeight: 800, fontSize: compact ? 16 : 18 }}>{branding.companyName}</div>
          {branding.invoiceHeader && (
            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{branding.invoiceHeader}</div>
          )}
          {(taxProfile?.gstin || taxProfile?.state_code) && (
            <div style={{ fontSize: 11, color: "var(--brand-muted)", marginTop: 2 }}>
              {taxProfile?.gstin ? `GSTIN: ${taxProfile.gstin}` : "Unregistered / Composition"}
              {taxProfile?.state_code ? ` • State Code: ${taxProfile.state_code}` : ""}
            </div>
          )}
          <div style={{ fontSize: 12, marginTop: 5 }}>
            <strong>GST Tax Invoice:</strong> {invoiceNumber} {businessDate ? `• ${businessDate}` : ""}
          </div>
          {invoice?.offline_receipt_ref && (
            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
              Mobile Ref: {invoice.offline_receipt_ref}
            </div>
          )}
          {invoice?.customer_gstin && (
            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
              Buyer GSTIN: {invoice.customer_gstin}
            </div>
          )}
          {order && (
            <div style={{ fontSize: 11, color: "var(--brand-muted)", marginTop: 3 }}>
              Order #{order.order_number} • {order.customer_name} ({order.customer_phone})
              <br />
              {order.fulfillment_type === "PICKUP"
                ? "Shop Counter Pickup"
                : `Delivery: ${order.delivery_address || "-"}`}
            </div>
          )}
        </div>

        <table className="kh-table" style={{ marginBottom: 10, fontSize: compact ? 11 : 12 }}>
          <thead>
            <tr>
              <th>Item{compact ? "" : " / HSN"}</th>
              <th>Qty</th>
              <th>GST</th>
              <th>Amt</th>
            </tr>
          </thead>
          <tbody>
            {lines.map((ln, idx) => {
              const cgst = "cgst_paise" in ln ? ln.cgst_paise : 0;
              const sgst = "sgst_paise" in ln ? ln.sgst_paise : 0;
              const igst = "igst_paise" in ln ? ln.igst_paise : 0;
              const cess = "cess_paise" in ln ? ln.cess_paise || 0 : 0;
              const hsn = ln.hsn_code;
              const taxAmt = cgst + sgst + igst + cess;
              return (
                <tr key={`${ln.item_id}-${idx}`}>
                  <td>
                    <div style={{ fontWeight: 600 }}>{ln.name}</div>
                    {!compact && hsn && (
                      <div style={{ fontSize: 10, color: "var(--brand-muted)" }}>
                        HSN {hsn}
                        {igst > 0
                          ? ` • IGST ${formatPaiseINR(igst)}`
                          : cgst + sgst > 0
                            ? ` • CGST ${formatPaiseINR(cgst)} + SGST ${formatPaiseINR(sgst)}`
                            : ""}
                      </div>
                    )}
                  </td>
                  <td>{formatMilliQty(ln.qty_milli)}</td>
                  <td>{formatPaiseINR(taxAmt)}</td>
                  <td>{formatPaiseINR(ln.line_total_paise)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>

        <div style={{ fontSize: compact ? 12 : 13, lineHeight: 1.7, borderTop: "1px dashed #cbd5e1", paddingTop: 8 }}>
          <div style={{ display: "flex", justifyContent: "space-between" }}>
            <span>Taxable Value:</span>
            <span>{formatPaiseINR(taxableTotal)}</span>
          </div>
          <div style={{ display: "flex", justifyContent: "space-between" }}>
            <span>Total GST:</span>
            <span>{formatPaiseINR(taxTotal)}</span>
          </div>
          {discountTotal > 0 && (
            <div style={{ display: "flex", justifyContent: "space-between", color: "#15803D" }}>
              <span>Discount Savings:</span>
              <span>-{formatPaiseINR(discountTotal)}</span>
            </div>
          )}
          {roundOff !== 0 && (
            <div style={{ display: "flex", justifyContent: "space-between", color: "var(--brand-muted)" }}>
              <span>Round-Off:</span>
              <span>{formatPaiseINR(roundOff)}</span>
            </div>
          )}
          <div style={{ display: "flex", justifyContent: "space-between", fontWeight: 800, fontSize: compact ? 14 : 16, marginTop: 4 }}>
            <span>Grand Total:</span>
            <span>{formatPaiseINR(grandTotal)}</span>
          </div>
          {invoice && (
            <div style={{ fontSize: 11, color: "var(--brand-muted)", marginTop: 4 }}>
              Cash: {formatPaiseINR(invoice.payments.cash_paise)} | Digital/UPI: {formatPaiseINR(invoice.payments.digital_paise)} | Khata:{" "}
              {formatPaiseINR(invoice.payments.credit_to_khata_paise)}
            </div>
          )}
          {branding.invoiceFooter && (
            <div style={{ textAlign: "center", marginTop: 8, fontSize: 11, color: "var(--brand-muted)" }}>
              {branding.invoiceFooter}
            </div>
          )}
        </div>

        {prefs.upiVpa && ((invoice?.payments.digital_paise ?? 0) > 0 || order?.payment_method === "PAY_ONLINE") && (
          <div style={{ marginTop: 10 }}>
            <UpiQrCard
              vpa={prefs.upiVpa}
              payeeName={branding.companyName}
              amountPaise={invoice?.payments.digital_paise || grandTotal}
              note={`Bill ${invoiceNumber}`}
            />
          </div>
        )}

        <div className="no-print" style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 14, flexWrap: "wrap" }}>
          <button
            type="button"
            className="kh-btn kh-btn-secondary"
            style={{ background: "#16A34A", color: "#FFFFFF", borderColor: "#16A34A" }}
            onClick={() => {
              const summaryLines = [
                `${branding.companyName} — GST Invoice ${invoiceNumber}`,
                ...lines.map((l) => `• ${l.name} x ${formatMilliQty(l.qty_milli)} = ${formatPaiseINR(l.line_total_paise)}`),
                `Taxable: ${formatPaiseINR(taxableTotal)} | GST: ${formatPaiseINR(taxTotal)}`,
                `Grand Total: ${formatPaiseINR(grandTotal)}`,
                branding.invoiceFooter || "Thank you for shopping with us!"
              ];
              const phoneRaw = customerPhone || order?.customer_phone || "";
              const digits = phoneRaw.replace(/\D/g, "");
              const target = digits.length >= 10 ? `91${digits.slice(-10)}` : "";
              const url = target
                ? `https://wa.me/${target}?text=${encodeURIComponent(summaryLines.join("\n"))}`
                : `https://wa.me/?text=${encodeURIComponent(summaryLines.join("\n"))}`;
              window.open(url, "_blank", "noopener,noreferrer");
            }}
          >
            Send on WhatsApp
          </button>
          <button type="button" className="kh-btn kh-btn-secondary" onClick={onClose}>
            Close
          </button>
          <button type="button" className="kh-btn" onClick={() => window.print()}>
            Print / Save PDF
          </button>
        </div>
      </div>
    </div>
  );
}
