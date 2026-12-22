"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  type CustomerOrder,
  type SaleInvoice
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

export default function StoreOrdersPage() {
  const { api, session, branding } = useAuth();
  const [orders, setOrders] = useState<CustomerOrder[]>([]);
  const [filter, setFilter] = useState<"ALL" | "ACTIVE" | "READY" | "DONE">("ALL");
  const [extraDiscRs, setExtraDiscRs] = useState<Record<string, string>>({});
  const [discNote, setDiscNote] = useState<Record<string, string>>({});
  const [payModeByOrder, setPayModeByOrder] = useState<Record<string, "CASH" | "DIGITAL">>({});
  const [receiptModal, setReceiptModal] = useState<{ order: CustomerOrder; invoice?: SaleInvoice } | null>(null);
  const [busyId, setBusyId] = useState("");
  const [msg, setMsg] = useState("");

  const load = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const res = await api.listStoreOrders();
      setOrders(res.orders || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to load online orders");
    }
  }, [api, session]);

  useEffect(() => {
    void load();
  }, [load]);

  const filtered = useMemo(() => {
    return orders.filter((o) => {
      if (filter === "ACTIVE") return o.status === "PLACED" || o.status === "PACKING";
      if (filter === "READY") return o.status === "INVOICED" || o.status === "OUT_FOR_DELIVERY" || o.status === "READY_FOR_PICKUP";
      if (filter === "DONE") return o.status === "DELIVERED" || o.status === "PICKED_UP";
      return true;
    });
  }, [orders, filter]);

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
      setMsg(err instanceof Error ? err.message : "Failed to update order status");
    } finally {
      setBusyId("");
    }
  }

  async function generateInvoice(ord: CustomerOrder) {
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
          payment_mode: chosenMode
        },
        generateIdempotencyKey("oinv")
      );
      setMsg(`Generated invoice ${res.invoice.invoice_number} (${formatPaiseINR(res.invoice.grand_total_paise)}) for ${ord.order_number}.`);
      setReceiptModal({ order: res.order, invoice: res.invoice });
      window.dispatchEvent(new Event("khata:sales-updated"));
      void load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to generate invoice");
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
        <button type="button" className="kh-btn kh-btn-secondary" onClick={() => void load()}>
          Refresh Orders
        </button>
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

      {filtered.length === 0 ? (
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
                      <span className="kh-badge" style={{ background: ord.payment_status === "PAID_ONLINE" || ord.payment_status === "COLLECTED" ? "#DCFCE7" : "#FEE2E2", color: ord.payment_status === "PAID_ONLINE" || ord.payment_status === "COLLECTED" ? "#166534" : "#991B1B" }}>
                        {ord.payment_method === "PAY_ONLINE" ? "Paid Online" : ord.payment_status === "COLLECTED" ? "Payment Collected" : "Pay on Delivery / Pickup"}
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
                        <button type="button" className="kh-btn" disabled={isBusy} onClick={() => void generateInvoice(ord)}>
                          Apply Offer &amp; Generate GST Invoice
                        </button>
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
                          onClick={() => void changeStatus(ord, "CANCELLED")}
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
        <div
          className="kh-print-sheet"
          onClick={() => setReceiptModal(null)}
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.55)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 95
          }}
        >
          <div className="kh-card" onClick={(e) => e.stopPropagation()} style={{ width: "100%", maxWidth: 480, padding: 20 }}>
            <h3 style={{ marginTop: 0 }}>{branding.companyName} — Customer Order Invoice</h3>
            <div style={{ fontSize: 12, color: "var(--brand-muted)", marginBottom: 10 }}>
              Order: <strong>{receiptModal.order.order_number}</strong> • Invoice:{" "}
              <strong>{receiptModal.invoice?.invoice_number || receiptModal.order.invoice_number}</strong>
              <br />
              Customer: {receiptModal.order.customer_name} ({receiptModal.order.customer_phone})
              <br />
              {receiptModal.order.fulfillment_type === "PICKUP"
                ? "Fulfillment: Shop Counter Pickup"
                : `Doorstep Delivery: ${receiptModal.order.delivery_address}`}
            </div>
            <table className="kh-table" style={{ marginBottom: 10 }}>
              <thead>
                <tr>
                  <th>Item</th>
                  <th>Qty</th>
                  <th>Total</th>
                </tr>
              </thead>
              <tbody>
                {(receiptModal.invoice?.lines || receiptModal.order.lines).map((ln) => (
                  <tr key={ln.item_id}>
                    <td>{ln.name}</td>
                    <td>{formatMilliQty(ln.qty_milli)}</td>
                    <td>{formatPaiseINR(ln.line_total_paise)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {(receiptModal.order.extra_discount_paise || 0) > 0 && (
              <div style={{ fontSize: 12, color: "#15803D", marginBottom: 6 }}>
                Bill Offer Discount Applied: -{formatPaiseINR(receiptModal.order.extra_discount_paise || 0)}
              </div>
            )}
            <div style={{ fontSize: 18, fontWeight: 800, marginBottom: 12 }}>
              Grand Total: {formatPaiseINR(receiptModal.invoice?.grand_total_paise || receiptModal.order.final_total_paise)}
            </div>
            <div className="no-print" style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setReceiptModal(null)}>
                Close
              </button>
              <button type="button" className="kh-btn" onClick={() => window.print()}>
                Print Invoice
              </button>
            </div>
          </div>
        </div>
      )}
    </ErpAppShell>
  );
}
