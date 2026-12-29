"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import {
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  type CustomerOrder,
  type SaleInvoice
} from "@khata/shared-types";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErpAppShell } from "../../components/ErpAppShell";
import { InvoiceReceiptModal } from "../../components/InvoiceReceiptModal";
import { useAuth } from "../../context/AuthContext";
import { formatFriendlyError } from "../../lib/errors";

export default function StoreOrdersPage() {
  const { api, session, branding, taxProfile } = useAuth();
  const [orders, setOrders] = useState<CustomerOrder[]>([]);
  const [filter, setFilter] = useState<"ALL" | "ACTIVE" | "READY" | "DONE">("ALL");
  const [searchQ, setSearchQ] = useState("");
  const [dateFilter, setDateFilter] = useState("");
  const [fulfillmentFilter, setFulfillmentFilter] = useState<"ALL" | "DELIVERY" | "PICKUP">("ALL");
  const [extraDiscRs, setExtraDiscRs] = useState<Record<string, string>>({});
  const [discNote, setDiscNote] = useState<Record<string, string>>({});
  const [payModeByOrder, setPayModeByOrder] = useState<Record<string, "CASH" | "DIGITAL">>({});
  const [receiptModal, setReceiptModal] = useState<{ order: CustomerOrder; invoice?: SaleInvoice } | null>(null);
  const [confirmCancelOrder, setConfirmCancelOrder] = useState<CustomerOrder | null>(null);
  const [loadingOrders, setLoadingOrders] = useState(true);
  const [busyId, setBusyId] = useState("");
  const [msg, setMsg] = useState("");

  const load = useCallback(async () => {
    if (!session?.access_token) return;
    setLoadingOrders(true);
    try {
      const res = await api.listStoreOrders();
      setOrders(res.orders || []);
    } catch (err) {
      setMsg(formatFriendlyError(err, "Failed to load online orders"));
    } finally {
      setLoadingOrders(false);
    }
  }, [api, session]);

  useEffect(() => {
    void load();
  }, [load]);

  const filtered = useMemo(() => {
    const q = searchQ.trim().toLowerCase();
    return orders.filter((o) => {
      if (filter === "ACTIVE" && !(o.status === "PLACED" || o.status === "PACKING")) return false;
      if (filter === "READY" && !(o.status === "INVOICED" || o.status === "OUT_FOR_DELIVERY" || o.status === "READY_FOR_PICKUP")) return false;
      if (filter === "DONE" && !(o.status === "DELIVERED" || o.status === "PICKED_UP")) return false;
      if (fulfillmentFilter !== "ALL" && o.fulfillment_type !== fulfillmentFilter) return false;
      if (dateFilter && !(o.created_at || "").startsWith(dateFilter)) return false;
      if (q) {
        const hit =
          o.order_number.toLowerCase().includes(q) ||
          o.customer_name.toLowerCase().includes(q) ||
          o.customer_phone.toLowerCase().includes(q) ||
          (o.invoice_number || "").toLowerCase().includes(q);
        if (!hit) return false;
      }
      return true;
    });
  }, [orders, filter, fulfillmentFilter, dateFilter, searchQ]);

  async function changeStatus(ord: CustomerOrder, nextStatus: string, notes?: string) {
    setBusyId(ord.order_id);
    setMsg("");
    try {
      await api.updateStoreOrderStatus(
        ord.order_id,
        { status: nextStatus, delivery_notes: notes },
        generateIdempotencyKey("ost")
      );
      setMsg(`Order ${ord.order_number} marked ${nextStatus.replace(/_/g, " ")}.`);
      void load();
    } catch (err) {
      setMsg(formatFriendlyError(err, "Failed to update order status"));
    } finally {
      setBusyId("");
    }
  }

  async function generateInvoice(ord: CustomerOrder, markDelivered = false) {
    setBusyId(ord.order_id);
    setMsg("");
    try {
      const discPaise = Math.round(Math.max(0, Number(extraDiscRs[ord.order_id] || 0)) * 100);
      const chosenMode = payModeByOrder[ord.order_id] || (ord.payment_method === "PAY_ONLINE" ? "DIGITAL" : "CASH");
      const res = await api.invoiceStoreOrder(
        ord.order_id,
        {
          extra_discount_paise: discPaise,
          discount_notes: (discNote[ord.order_id] || "").trim() || undefined,
          payment_mode: chosenMode,
          mark_delivered: markDelivered
        },
        generateIdempotencyKey("oinv")
      );
      setMsg(
        markDelivered
          ? `Invoiced (${res.invoice.invoice_number}) & completed order ${ord.order_number} (${formatPaiseINR(res.invoice.grand_total_paise)}).`
          : `Generated invoice ${res.invoice.invoice_number} (${formatPaiseINR(res.invoice.grand_total_paise)}) for ${ord.order_number}.`
      );
      if (!markDelivered) {
        setReceiptModal({ order: res.order, invoice: res.invoice });
      }
      window.dispatchEvent(new Event("khata:sales-updated"));
      void load();
    } catch (err) {
      setMsg(formatFriendlyError(err, "Failed to generate invoice"));
    } finally {
      setBusyId("");
    }
  }

  return (
    <ErpAppShell>
      <div className="kh-card" style={{ marginBottom: 14, display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, flexWrap: "wrap" }}>
        <div>
          <h2 style={{ margin: 0, fontSize: 20 }}>Online Customer Orders &amp; Fulfillment</h2>
          <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
            Gather ordered items, apply item/amount offers, generate GST invoice, and complete doorstep delivery or shop counter pickup
          </div>
        </div>
        <div style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center" }}>
          <input
            className="kh-input"
            style={{ width: 200 }}
            placeholder="Search order # / customer / phone..."
            value={searchQ}
            onChange={(e) => setSearchQ(e.target.value)}
          />
          <input
            type="date"
            className="kh-input"
            style={{ width: 145 }}
            value={dateFilter}
            onChange={(e) => setDateFilter(e.target.value)}
          />
          <select
            className="kh-select"
            style={{ width: 150 }}
            value={fulfillmentFilter}
            onChange={(e) => setFulfillmentFilter(e.target.value as "ALL" | "DELIVERY" | "PICKUP")}
          >
            <option value="ALL">All Fulfillment</option>
            <option value="DELIVERY">Doorstep Delivery</option>
            <option value="PICKUP">Shop Pickup</option>
          </select>
          <button type="button" className="kh-btn kh-btn-secondary" onClick={() => void load()}>
            Refresh Orders
          </button>
        </div>
      </div>

      {msg && (
        <div className="kh-card" style={{ marginBottom: 14, borderLeft: "4px solid var(--brand-primary)", display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
          <span style={{ fontSize: 13, fontWeight: 600 }}>{msg}</span>
          <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setMsg("")}>
            Dismiss
          </button>
        </div>
      )}

      <div className="kh-tab-bar">
        {[
          { key: "ALL" as const, label: `All Orders (${orders.length})` },
          { key: "ACTIVE" as const, label: `New / Gathering (${orders.filter((o) => o.status === "PLACED" || o.status === "PACKING").length})` },
          {
            key: "READY" as const,
            label: `Invoiced / Out for Delivery / Pickup (${orders.filter((o) => o.status === "INVOICED" || o.status === "OUT_FOR_DELIVERY" || o.status === "READY_FOR_PICKUP").length})`
          },
          { key: "DONE" as const, label: `Completed (${orders.filter((o) => o.status === "DELIVERED" || o.status === "PICKED_UP").length})` }
        ].map((t) => (
          <button key={t.key} type="button" className={`kh-tab-btn ${filter === t.key ? "active" : ""}`} onClick={() => setFilter(t.key)}>
            {t.label}
          </button>
        ))}
      </div>

      {loadingOrders && orders.length === 0 ? (
        <div className="kh-card" style={{ display: "grid", gap: 10 }}>
          <div className="kh-skeleton" style={{ height: 22, width: "40%" }} />
          <div className="kh-skeleton" style={{ height: 72 }} />
          <div className="kh-skeleton" style={{ height: 72 }} />
        </div>
      ) : filtered.length === 0 ? (
        <div className="kh-card" style={{ color: "var(--brand-muted)", fontSize: 13 }}>
          No customer orders in this queue yet. Customers who register and select your shop in Nearby Shops will appear here.
        </div>
      ) : (
        <div style={{ display: "grid", gap: 14 }}>
          {filtered.map((ord) => {
            const isBusy = busyId === ord.order_id;
            const isPickup = ord.fulfillment_type === "PICKUP";
            const isDone = ord.status === "DELIVERED" || ord.status === "PICKED_UP" || ord.status === "CANCELLED";
            return (
              <div key={ord.order_id} className="kh-card" style={{ display: "grid", gap: 12 }}>
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 10, flexWrap: "wrap" }}>
                  <div>
                    <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                      <strong style={{ fontSize: 16 }}>{ord.order_number}</strong>
                      <span className="kh-badge" style={{ background: isPickup ? "#FEF3C7" : "#DBEAFE", color: isPickup ? "#92400E" : "#1D4ED8" }}>
                        {isPickup ? "🏪 Shop Counter Pickup" : "🚚 Doorstep Delivery"}
                      </span>
                      <span
                        className="kh-badge"
                        style={{
                          background:
                            ord.payment_status === "PAID_ONLINE" || ord.payment_status === "COLLECTED"
                              ? "#DCFCE7"
                              : ord.payment_status === "PENDING_ONLINE"
                                ? "#FEF3C7"
                                : "#FEE2E2",
                          color:
                            ord.payment_status === "PAID_ONLINE" || ord.payment_status === "COLLECTED"
                              ? "#166534"
                              : ord.payment_status === "PENDING_ONLINE"
                                ? "#92400E"
                                : "#991B1B"
                        }}
                      >
                        {ord.payment_status === "PAID_ONLINE"
                          ? "Paid Online"
                          : ord.payment_status === "PAYMENT_FAILED"
                            ? "Online Payment Failed"
                            : ord.payment_status === "PENDING_ONLINE"
                              ? "Online Payment Pending"
                              : ord.payment_status === "COLLECTED"
                                ? "Payment Collected"
                                : "Pay on Delivery / Pickup"}
                      </span>
                      {ord.invoice_number && (
                        <span className="kh-badge" style={{ background: "#F5F3FF", color: "#6D28D9" }}>
                          Invoice: {ord.invoice_number}
                        </span>
                      )}
                    </div>
                    <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 4 }}>
                      Customer: <strong>{ord.customer_name}</strong> ({ord.customer_phone})
                      {ord.customer_postal_code ? ` • PIN ${ord.customer_postal_code}` : ""}
                      {!isPickup && ord.delivery_address ? ` • Deliver to: ${ord.delivery_address}` : ""}
                    </div>
                  </div>
                  <div style={{ textAlign: "right" }}>
                    <span className="kh-badge" style={{ fontWeight: 700 }}>{ord.status.replace(/_/g, " ")}</span>
                    <div style={{ fontSize: 18, fontWeight: 800, marginTop: 4 }}>
                      {formatPaiseINR(ord.final_total_paise || ord.estimated_total_paise)}
                    </div>
                  </div>
                </div>

                <table className="kh-table">
                  <thead>
                    <tr>
                      <th>Ordered Item</th>
                      <th>Qty</th>
                      <th>Unit Price</th>
                      <th>Item Offer</th>
                      <th>Est. Total</th>
                    </tr>
                  </thead>
                  <tbody>
                    {ord.lines.map((ln) => (
                      <tr key={ln.item_id}>
                        <td>
                          <strong>{ln.name}</strong>
                          <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{ln.sku}</div>
                        </td>
                        <td>{formatMilliQty(ln.qty_milli, ln.uom)}</td>
                        <td>{formatPaiseINR(ln.unit_price_paise)}</td>
                        <td style={{ color: "#15803D" }}>
                          {ln.offer_discount_paise > 0 ? `-${formatPaiseINR(ln.offer_discount_paise)}` : "—"}
                        </td>
                        <td><strong>{formatPaiseINR(ln.line_total_paise)}</strong></td>
                      </tr>
                    ))}
                  </tbody>
                </table>

                {(ord.payment_status === "PAYMENT_FAILED" ||
                  ord.payment_failure_reason ||
                  (ord.payment_attempts && ord.payment_attempts.length > 0)) && (
                  <div
                    style={{
                      padding: 12,
                      borderRadius: 8,
                      background: ord.payment_status === "PAYMENT_FAILED" ? "#FEF2F2" : "var(--brand-surface)",
                      border: `1px solid ${ord.payment_status === "PAYMENT_FAILED" ? "#FECACA" : "var(--brand-border)"}`,
                      display: "grid",
                      gap: 8
                    }}
                  >
                    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                      <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                        <strong style={{ fontSize: 13, color: ord.payment_status === "PAYMENT_FAILED" ? "#991B1B" : "var(--brand-ink)" }}>
                          Payment Traceback ({ord.payment_provider || "gateway"})
                        </strong>
                        {ord.payment_failure_source && (
                          <span className="kh-badge" style={{ background: "#FEE2E2", color: "#991B1B" }}>
                            Source: {ord.payment_failure_source}
                          </span>
                        )}
                        {ord.payment_failure_code && (
                          <span className="kh-badge" style={{ fontFamily: "monospace" }}>
                            {ord.payment_failure_code}
                          </span>
                        )}
                        {ord.payment_failure_step && (
                          <span className="kh-badge">Step: {ord.payment_failure_step}</span>
                        )}
                      </div>
                      <Link
                        href={`/audit?entity_type=customer_order&txn_id=${encodeURIComponent(ord.order_number)}`}
                        className="kh-btn kh-btn-secondary"
                        style={{ fontSize: 11, padding: "4px 8px" }}
                      >
                        View Audit Trace
                      </Link>
                    </div>
                    {ord.payment_failure_reason && (
                      <div style={{ fontSize: 12, color: "#7F1D1D", fontWeight: 600 }}>
                        Failure Reason: {ord.payment_failure_reason}
                      </div>
                    )}
                    {ord.gateway_order_id && (
                      <div style={{ fontSize: 11, color: "var(--brand-muted)", fontFamily: "monospace" }}>
                        Gateway Order: {ord.gateway_order_id}
                        {ord.online_payment_ref ? ` • Payment ID: ${ord.online_payment_ref}` : ""}
                      </div>
                    )}
                    {ord.payment_attempts && ord.payment_attempts.length > 0 && (
                      <div style={{ display: "grid", gap: 4 }}>
                        <div style={{ fontSize: 11, fontWeight: 700, color: "var(--brand-muted)" }}>
                          Attempt History ({ord.payment_attempts.length})
                        </div>
                        {ord.payment_attempts.map((att) => (
                          <div
                            key={att.attempt_id}
                            style={{
                              fontSize: 11,
                              padding: "6px 8px",
                              borderRadius: 6,
                              background: "rgba(255,255,255,0.75)",
                              border: "1px solid var(--brand-border)"
                            }}
                          >
                            <strong>{att.status}</strong>
                            {att.method ? ` • ${att.method}` : ""}
                            {att.error_source ? ` • source: ${att.error_source}` : ""}
                            {att.error_reason ? ` • reason: ${att.error_reason}` : ""}
                            {att.error_description ? ` — ${att.error_description}` : ""}
                            {att.payment_id ? ` • pay_id: ${att.payment_id}` : ""}
                            {att.trace_id ? ` • trace: ${att.trace_id}` : ""}
                            {` (${new Date(att.recorded_at).toLocaleString()})`}
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}

                {/* Fulfillment & Discount / Invoice Actions */}
                {!isDone && (
                  <div style={{ display: "grid", gap: 10, padding: 12, borderRadius: 8, background: "var(--brand-surface)" }}>
                    {!ord.invoice_id && (
                      <div className="kh-form-row" style={{ alignItems: "flex-end" }}>
                        <div>
                          <label style={{ fontSize: 11, fontWeight: 600 }}>Extra Bill / Amount Offer Discount (INR)</label>
                          <input
                            type="number"
                            min="0"
                            step="1"
                            className="kh-input"
                            placeholder="0"
                            value={extraDiscRs[ord.order_id] ?? (ord.extra_discount_paise ? (ord.extra_discount_paise / 100).toFixed(0) : "0")}
                            onChange={(e) => setExtraDiscRs((prev) => ({ ...prev, [ord.order_id]: e.target.value }))}
                          />
                        </div>
                        <div>
                          <label style={{ fontSize: 11, fontWeight: 600 }}>Offer / Discount Note</label>
                          <input
                            className="kh-input"
                            placeholder="e.g. Festive amount discount"
                            value={discNote[ord.order_id] ?? (ord.discount_notes || "")}
                            onChange={(e) => setDiscNote((prev) => ({ ...prev, [ord.order_id]: e.target.value }))}
                          />
                        </div>
                        <div>
                          <label style={{ fontSize: 11, fontWeight: 600 }}>Invoice Settlement Mode</label>
                          <select
                            className="kh-select"
                            value={payModeByOrder[ord.order_id] || (ord.payment_method === "PAY_ONLINE" ? "DIGITAL" : "CASH")}
                            onChange={(e) =>
                              setPayModeByOrder((prev) => ({ ...prev, [ord.order_id]: e.target.value as "CASH" | "DIGITAL" }))
                            }
                          >
                            <option value="CASH">Cash (COD / Counter)</option>
                            <option value="DIGITAL">UPI / Online</option>
                          </select>
                        </div>
                      </div>
                    )}

                    <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
                      {ord.status === "PLACED" && (
                        <button type="button" className="kh-btn kh-btn-secondary" disabled={isBusy} onClick={() => void changeStatus(ord, "PACKING")}>
                          1. Gather Ordered Items
                        </button>
                      )}
                      {!ord.invoice_id && (
                        <>
                          <button
                            type="button"
                            className="kh-btn"
                            style={{ background: "#15803D" }}
                            disabled={isBusy}
                            onClick={() => void generateInvoice(ord, true)}
                          >
                            {isPickup ? "1-Click Invoice & Mark Picked Up" : "1-Click Invoice & Mark Delivered"}
                          </button>
                          <button type="button" className="kh-btn kh-btn-secondary" disabled={isBusy} onClick={() => void generateInvoice(ord, false)}>
                            Apply Offer &amp; Generate GST Invoice
                          </button>
                        </>
                      )}
                      {ord.invoice_id && ord.status === "INVOICED" && (
                        <button
                          type="button"
                          className="kh-btn"
                          style={{ background: "#2563EB" }}
                          disabled={isBusy}
                          onClick={() => void changeStatus(ord, isPickup ? "READY_FOR_PICKUP" : "OUT_FOR_DELIVERY")}
                        >
                          {isPickup ? "Mark Ready for Counter Pickup" : "Dispatch for Doorstep Delivery"}
                        </button>
                      )}
                      {ord.invoice_id && (
                        <button
                          type="button"
                          className="kh-btn"
                          style={{ background: "#15803D" }}
                          disabled={isBusy}
                          onClick={() => void changeStatus(ord, isPickup ? "PICKED_UP" : "DELIVERED")}
                        >
                          {isPickup ? "Customer Picked Up & Collect Payment" : "Delivered at Doorstep & Paid"}
                        </button>
                      )}
                      {!ord.invoice_id && (
                        <button
                          type="button"
                          className="kh-btn kh-btn-danger"
                          disabled={isBusy}
                          onClick={() => setConfirmCancelOrder(ord)}
                        >
                          Cancel Order
                        </button>
                      )}
                    </div>
                  </div>
                )}

                {ord.invoice_id && (
                  <div style={{ display: "flex", justifyContent: "flex-end" }}>
                    <button
                      type="button"
                      className="kh-btn kh-btn-secondary"
                      onClick={async () => {
                        try {
                          const inv = await api.getSale(ord.invoice_id!);
                          setReceiptModal({ order: ord, invoice: inv });
                        } catch {
                          setReceiptModal({ order: ord });
                        }
                      }}
                    >
                      Print / View Invoice ({ord.invoice_number})
                    </button>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}

      {receiptModal && (
        <InvoiceReceiptModal
          invoice={receiptModal.invoice}
          order={receiptModal.order}
          branding={branding}
          taxProfile={taxProfile}
          onClose={() => setReceiptModal(null)}
        />
      )}

      <ConfirmDialog
        open={Boolean(confirmCancelOrder)}
        title="Cancel Customer Order?"
        message={
          confirmCancelOrder
            ? `Are you sure you want to cancel order ${confirmCancelOrder.order_number} for ${confirmCancelOrder.customer_name}? This cannot be undone.`
            : ""
        }
        confirmLabel="Yes, Cancel Order"
        danger
        busy={Boolean(confirmCancelOrder && busyId === confirmCancelOrder.order_id)}
        onCancel={() => setConfirmCancelOrder(null)}
        onConfirm={async () => {
          if (!confirmCancelOrder) return;
          const target = confirmCancelOrder;
          setConfirmCancelOrder(null);
          await changeStatus(target, "CANCELLED");
        }}
      />
    </ErpAppShell>
  );
}
