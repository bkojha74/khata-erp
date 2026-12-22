"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  computeCartTotalsPaise,
  computeItemOfferDiscountPaise,
  computeLinePreviewPaise,
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  type CashShift,
  type Customer,
  type InventoryItem,
  type SaleInvoice
} from "@khata/shared-types";
import { ErpAppShell } from "../../../components/ErpAppShell";
import { InvoiceSlipLookupModal } from "../../../components/InvoiceSlipLookupModal";
import { PosCatalogShelf } from "../../../components/PosCatalogShelf";
import { useAuth } from "../../../context/AuthContext";

interface CartLine {
  item: InventoryItem;
  qtyMilli: number;
  discountPaise: number;
}

export default function PosPage() {
  const { api, session, branding, taxProfile, branches, activeBranchId } = useAuth();
  const searchRef = useRef<HTMLInputElement>(null);

  const [query, setQuery] = useState("");
  const [items, setItems] = useState<InventoryItem[]>([]);
  const [showSlipLookup, setShowSlipLookup] = useState(false);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [shifts, setShifts] = useState<CashShift[]>([]);
  const [cart, setCart] = useState<CartLine[]>([]);
  const [parkedCart, setParkedCart] = useState<CartLine[] | null>(null);
  const [customerId, setCustomerId] = useState("");
  const [customerGstin, setCustomerGstin] = useState("");
  const [cashPaise, setCashPaise] = useState(0);
  const [digitalPaise, setDigitalPaise] = useState(0);
  const [creditPaise, setCreditPaise] = useState(0);
  const [billDiscountRs, setBillDiscountRs] = useState("0");
  const [enforceCredit, setEnforceCredit] = useState(true);
  const [openingFloat, setOpeningFloat] = useState("1000");
  const [countedCash, setCountedCash] = useState("0");
  const [notice, setNotice] = useState("");
  const [lastReceipt, setLastReceipt] = useState<SaleInvoice | null>(null);
  const [showReceipt, setShowReceipt] = useState(false);

  // Quick New Customer modal state
  const [showAddCustomer, setShowAddCustomer] = useState(false);
  const [custName, setCustName] = useState("");
  const [custPhone, setCustPhone] = useState("");
  const [custLimitRs, setCustLimitRs] = useState("5000");
  const [custGstin, setCustGstin] = useState("");
  const [custStateCode, setCustStateCode] = useState("27");
  const [custBusy, setCustBusy] = useState(false);
  const [custErr, setCustErr] = useState("");

  // Quick New Item modal state
  const [showAddItem, setShowAddItem] = useState(false);
  const [itemSku, setItemSku] = useState("");
  const [itemName, setItemName] = useState("");
  const [itemCategory, setItemCategory] = useState("General");
  const [itemUom, setItemUom] = useState("pcs");
  const [itemCustomUom, setItemCustomUom] = useState("");
  const [itemPriceRs, setItemPriceRs] = useState("100");
  const [itemCostRs, setItemCostRs] = useState("70");
  const [itemStockQty, setItemStockQty] = useState("10");
  const [itemHsn, setItemHsn] = useState("1006");
  const [itemGstBps, setItemGstBps] = useState("500");
  const [itemTaxCat, setItemTaxCat] = useState("TAXABLE");
  const [itemTaxInc, setItemTaxInc] = useState(false);
  const [itemBusy, setItemBusy] = useState(false);
  const [itemErr, setItemErr] = useState("");

  const loadData = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const [itRes, cuRes, shRes] = await Promise.allSettled([
        api.listItems({ limit: 200, all_branches: true }),
        api.listCustomers(),
        api.listShifts()
      ]);
      if (itRes.status === "fulfilled") setItems(itRes.value.items || []);
      if (cuRes.status === "fulfilled") setCustomers(cuRes.value.customers || []);
      if (shRes.status === "fulfilled") setShifts(shRes.value.shifts || []);
    } catch {
      // ignore offline
    }
  }, [api, session]);

  useEffect(() => {
    setCart([]);
    setItems([]);
    void loadData();
  }, [loadData, activeBranchId]);

  const billDiscountPaise = Math.round(Math.max(0, Number(billDiscountRs || 0)) * 100);

  const totals = useMemo(
    () =>
      computeCartTotalsPaise({
        lines: cart.map((ln) => ({
          qtyMilli: ln.qtyMilli,
          unitPricePaise: ln.item.selling_price_paise,
          discountPaise: ln.discountPaise,
          gstRateBps: ln.item.gst_rate_bps,
          cessBps: ln.item.cess_bps,
          taxInclusive: ln.item.tax_inclusive,
          taxCategory: ln.item.tax_category
        })),
        billDiscountPaise,
        gstRegime: taxProfile?.gst_regime,
        enableRoundOff: taxProfile?.enable_round_off
      }),
    [cart, billDiscountPaise, taxProfile]
  );

  useEffect(() => {
    setCashPaise(totals.grand);
    setDigitalPaise(0);
    setCreditPaise(0);
  }, [totals.grand]);

  const addItemToCart = useCallback((item: InventoryItem) => {
    setCart((prev) => {
      const idx = prev.findIndex((c) => c.item.item_id === item.item_id);
      if (idx >= 0) {
        const copy = [...prev];
        const nextQty = copy[idx].qtyMilli + 1000;
        copy[idx] = {
          ...copy[idx],
          qtyMilli: nextQty,
          discountPaise: computeItemOfferDiscountPaise(item, nextQty)
        };
        return copy;
      }
      return [
        ...prev,
        { item, qtyMilli: 1000, discountPaise: computeItemOfferDiscountPaise(item, 1000) }
      ];
    });
  }, []);

  const handleCheckout = useCallback(async () => {
    if (cart.length === 0) return;
    setNotice("");
    const activeShift = shifts.find((s) => s.status === "OPEN");
    try {
      const inv = await api.createSale(
        {
          customer_id: customerId || undefined,
          customer_gstin: customerGstin || undefined,
          seller_state_code: taxProfile?.state_code || "27",
          gst_regime: taxProfile?.gst_regime,
          enable_round_off: taxProfile?.enable_round_off,
          shift_id: activeShift?.shift_id,
          bill_discount_paise: billDiscountPaise,
          enforce_credit_limit: enforceCredit,
          lines: cart.map((c) => ({
            item_id: c.item.item_id,
            sku: c.item.sku,
            name: c.item.name,
            hsn_code: c.item.hsn_code || "1006",
            qty_milli: c.qtyMilli,
            unit_price_paise: c.item.selling_price_paise,
            discount_paise: c.discountPaise,
            gst_rate_bps: c.item.gst_rate_bps,
            tax_inclusive: c.item.tax_inclusive
          })),
          payments: {
            cash_paise: cashPaise,
            digital_paise: digitalPaise,
            credit_to_khata_paise: creditPaise
          }
        },
        generateIdempotencyKey("pos")
      );
      setCart([]);
      setBillDiscountRs("0");
      setLastReceipt(inv);
      setShowReceipt(true);
      setNotice(`Invoice finalized: ${inv.invoice_number} (${formatPaiseINR(inv.grand_total_paise)})`);
      window.dispatchEvent(new Event("khata:sales-updated"));
      void loadData();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Checkout failed");
    }
  }, [api, cart, billDiscountPaise, cashPaise, digitalPaise, creditPaise, customerId, customerGstin, enforceCredit, shifts, loadData]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "F2") {
        e.preventDefault();
        searchRef.current?.focus();
      } else if (e.key === "F9") {
        e.preventDefault();
        void handleCheckout();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [handleCheckout]);

  const filteredItems = items.filter((i) => {
    const q = query.trim().toLowerCase();
    if (!q) return true;
    return i.name.toLowerCase().includes(q) || i.sku.toLowerCase().includes(q) || (i.barcode || "").includes(q);
  });

  async function handleQuickCreateCustomer(e: React.FormEvent) {
    e.preventDefault();
    setCustBusy(true);
    setCustErr("");
    try {
      const created = await api.createCustomer(
        {
          name: custName.trim(),
          phone: custPhone.trim(),
          gstin: custGstin.trim() || undefined,
          state_code: custStateCode.trim() || "27",
          credit_limit_paise: Math.round(Number(custLimitRs || 0) * 100)
        },
        generateIdempotencyKey("qcust")
      );
      setCustomers((prev) => [created, ...prev]);
      setCustomerId(created.customer_id);
      if (created.gstin) setCustomerGstin(created.gstin);
      setShowAddCustomer(false);
      setCustName("");
      setCustPhone("");
      setCustGstin("");
      setCustLimitRs("5000");
      setNotice(`Customer "${created.name}" created and selected for this bill.`);
    } catch (err) {
      setCustErr(err instanceof Error ? err.message : "Failed to create customer");
    } finally {
      setCustBusy(false);
    }
  }

  async function handleQuickCreateItem(e: React.FormEvent) {
    e.preventDefault();
    setItemBusy(true);
    setItemErr("");
    try {
      const resolvedUom = itemUom === "custom" ? itemCustomUom.trim() || "pcs" : itemUom;
      const created = await api.createItem(
        {
          sku: itemSku.trim(),
          name: itemName.trim(),
          category: itemCategory.trim() || "General",
          uom: resolvedUom,
          hsn_code: itemHsn.trim() || "1006",
          tax_category: itemTaxCat,
          gst_rate_bps: Number(itemGstBps),
          opening_stock_milli: Math.round(Number(itemStockQty || 0) * 1000),
          reorder_level_milli: 5000,
          opening_cost_paise: Math.round(Number(itemCostRs || 0) * 100),
          selling_price_paise: Math.round(Number(itemPriceRs || 0) * 100),
          tax_inclusive: itemTaxInc
        },
        generateIdempotencyKey("qitm")
      );
      setItems((prev) => [created, ...prev]);
      addItemToCart(created);
      setShowAddItem(false);
      setItemSku("");
      setItemName("");
      setNotice(`Added "${created.name}" (${created.sku}) to catalog and active bill.`);
    } catch (err) {
      setItemErr(err instanceof Error ? err.message : "Failed to create item");
    } finally {
      setItemBusy(false);
    }
  }

  const openShift = shifts.find((s) => s.status === "OPEN");

  return (
    <ErpAppShell>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 14, flexWrap: "wrap", gap: 10 }}>
        <div style={{ display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
          <strong>POS Counter Terminal</strong>{" "}
          <span className="kh-badge">F2: Search SKU</span> <span className="kh-badge">F9: Checkout</span>
        </div>
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          {openShift ? (
            <>
              <span className="kh-badge">Shift Open: Expected {formatPaiseINR(openShift.expected_cash_paise)}</span>
              <input
                className="kh-input"
                style={{ width: 110 }}
                value={countedCash}
                onChange={(e) => setCountedCash(e.target.value)}
                placeholder="Counted Rs"
              />
              <button
                className="kh-btn kh-btn-secondary"
                onClick={async () => {
                  const closed = await api.closeShift(openShift.shift_id, Math.round(Number(countedCash) * 100), generateIdempotencyKey("shc"));
                  setShifts((prev) => prev.map((s) => (s.shift_id === closed.shift_id ? closed : s)));
                  setNotice(`Shift closed. Expected ${formatPaiseINR(closed.expected_cash_paise)}, Variance ${formatPaiseINR(closed.variance_paise)}`);
                }}
              >
                Close Shift
              </button>
            </>
          ) : (
            <>
              <input
                className="kh-input"
                style={{ width: 110 }}
                value={openingFloat}
                onChange={(e) => setOpeningFloat(e.target.value)}
                placeholder="Float Rs"
              />
              <button
                className="kh-btn kh-btn-secondary"
                onClick={async () => {
                  const opened = await api.openShift(Math.round(Number(openingFloat) * 100), generateIdempotencyKey("sho"));
                  setShifts([opened]);
                  setNotice(`Opened shift ${opened.shift_id}`);
                }}
              >
                Open Cash Shift
              </button>
            </>
          )}
        </div>
      </div>

      {notice && (
        <div className="kh-card no-print" style={{ marginBottom: 14, borderColor: "var(--brand-primary)", fontSize: 13, display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10 }}>
          <span>{notice}</span>
          {lastReceipt && (
            <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowReceipt(true)}>
              Print Receipt ({lastReceipt.invoice_number})
            </button>
          )}
        </div>
      )}

      <div className="kh-grid-2">
        <div className="kh-card">
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
            <h3 style={{ margin: 0 }}>Catalog Search (F2)</h3>
            <div style={{ display: "flex", gap: 6 }}>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                title="Lookup online or cross-branch invoice slip for payment & handover"
                onClick={() => setShowSlipLookup(true)}
              >
                Invoice / Slip Pickup
              </button>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                title="Refresh latest stock & customers"
                onClick={() => {
                  void loadData();
                  setNotice("Refreshed stock & catalog across all branches.");
                }}
              >
                Refresh Stock
              </button>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                title="Add new SKU without leaving POS"
                onClick={() => {
                  setItemErr("");
                  if (query.trim() && !itemName) setItemName(query.trim());
                  setShowAddItem(true);
                }}
              >
                + New Item
              </button>
            </div>
          </div>
          <input
            ref={searchRef}
            className="kh-input"
            placeholder="Scan barcode or type SKU / name..."
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            style={{ marginBottom: 12 }}
          />
          <PosCatalogShelf
            items={filteredItems}
            branches={branches}
            onSelectItem={addItemToCart}
            maxHeight={420}
            emptyMessage="No matching SKUs loaded."
          />
        </div>

        <div className="kh-card">
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
            <h3 style={{ margin: 0 }}>Current Bill ({cart.length})</h3>
            <div style={{ display: "flex", gap: 6 }}>
              <button
                className="kh-btn kh-btn-secondary"
                disabled={cart.length === 0}
                onClick={() => {
                  setParkedCart(cart);
                  setCart([]);
                }}
              >
                Hold Cart
              </button>
              {parkedCart && (
                <button
                  className="kh-btn kh-btn-secondary"
                  onClick={() => {
                    setCart(parkedCart);
                    setParkedCart(null);
                  }}
                >
                  Resume Parked
                </button>
              )}
            </div>
          </div>

          <div className="kh-form-row" style={{ marginBottom: 12 }}>
            <select
              className="kh-select"
              value={customerId}
              onChange={(e) => {
                const nextId = e.target.value;
                setCustomerId(nextId);
                const found = customers.find((c) => c.customer_id === nextId);
                if (found?.gstin) setCustomerGstin(found.gstin);
              }}
            >
              <option value="">Walk-in Customer (Cash/UPI)</option>
              {customers.map((c) => (
                <option key={c.customer_id} value={c.customer_id}>
                  {c.name} (Bal: {formatPaiseINR(c.current_balance_paise)})
                </option>
              ))}
            </select>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              title="Add new customer without leaving POS"
              onClick={() => {
                setCustErr("");
                setShowAddCustomer(true);
              }}
            >
              + New
            </button>
            <input
              className="kh-input"
              placeholder="Customer GSTIN (optional B2B)"
              value={customerGstin}
              onChange={(e) => setCustomerGstin(e.target.value)}
            />
          </div>

          <table className="kh-table" style={{ marginBottom: 12 }}>
            <thead>
              <tr>
                <th>Item</th>
                <th>Qty (x1)</th>
                <th>Total</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {cart.map((c, idx) => {
                const line = computeLinePreviewPaise({
                  qtyMilli: c.qtyMilli,
                  unitPricePaise: c.item.selling_price_paise,
                  discountPaise: c.discountPaise,
                  gstRateBps: c.item.gst_rate_bps,
                  taxInclusive: c.item.tax_inclusive
                });
                return (
                  <tr key={c.item.item_id}>
                    <td>
                      <div>{c.item.name}</div>
                      {c.discountPaise > 0 && (
                        <div style={{ fontSize: 11, color: "#15803D", fontWeight: 600 }}>
                          Offer applied: -{formatPaiseINR(c.discountPaise)}
                        </div>
                      )}
                    </td>
                    <td>
                      <button
                        className="kh-btn kh-btn-secondary"
                        onClick={() =>
                          setCart((prev) =>
                            prev.map((row, i) => {
                              if (i !== idx) return row;
                              const nextQty = Math.max(1000, row.qtyMilli - 1000);
                              return {
                                ...row,
                                qtyMilli: nextQty,
                                discountPaise: computeItemOfferDiscountPaise(row.item, nextQty)
                              };
                            })
                          )
                        }
                      >
                        -
                      </button>{" "}
                      {formatMilliQty(c.qtyMilli)}{" "}
                      <button
                        className="kh-btn kh-btn-secondary"
                        onClick={() =>
                          setCart((prev) =>
                            prev.map((row, i) => {
                              if (i !== idx) return row;
                              const nextQty = row.qtyMilli + 1000;
                              return {
                                ...row,
                                qtyMilli: nextQty,
                                discountPaise: computeItemOfferDiscountPaise(row.item, nextQty)
                              };
                            })
                          )
                        }
                      >
                        +
                      </button>
                    </td>
                    <td>{formatPaiseINR(line.totalPaise)}</td>
                    <td>
                      <button
                        className="kh-btn kh-btn-danger"
                        onClick={() => setCart((prev) => prev.filter((_, i) => i !== idx))}
                      >
                        ×
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>

          <div style={{ borderTop: "1px solid var(--brand-border)", paddingTop: 10, fontSize: 13 }}>
            <div style={{ display: "flex", justifyContent: "space-between" }}>
              <span>Taxable + GST:</span>
              <span>
                {formatPaiseINR(totals.taxable)} + {formatPaiseINR(totals.tax)}
              </span>
            </div>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, marginTop: 4 }}>
              <span>Extra Bill Discount (INR):</span>
              <input
                type="number"
                min="0"
                step="1"
                className="kh-input"
                style={{ width: 110, padding: "4px 8px" }}
                value={billDiscountRs}
                onChange={(e) => setBillDiscountRs(e.target.value)}
              />
            </div>
            {(totals.lineSavings > 0 || billDiscountPaise > 0) && (
              <div style={{ display: "flex", justifyContent: "space-between", color: "#15803D", marginTop: 4 }}>
                <span>Total Offer / Discount Savings:</span>
                <span>-{formatPaiseINR(totals.lineSavings + billDiscountPaise)}</span>
              </div>
            )}
            <div style={{ display: "flex", justifyContent: "space-between", fontSize: 18, fontWeight: 700, margin: "6px 0 12px" }}>
              <span>Grand Total:</span>
              <span>{formatPaiseINR(totals.grand)}</span>
            </div>

            <div style={{ display: "flex", gap: 6, marginBottom: 10 }}>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => {
                  setCashPaise(totals.grand);
                  setDigitalPaise(0);
                  setCreditPaise(0);
                }}
              >
                Full Cash
              </button>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => {
                  setCashPaise(0);
                  setDigitalPaise(totals.grand);
                  setCreditPaise(0);
                }}
              >
                Full UPI
              </button>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                disabled={!customerId}
                title={customerId ? "Post full amount to customer Khata" : "Select a customer above for Khata credit"}
                onClick={() => {
                  setCashPaise(0);
                  setDigitalPaise(0);
                  setCreditPaise(totals.grand);
                }}
              >
                Full Khata Credit
              </button>
            </div>
            {!customerId && (
              <div style={{ fontSize: 11, color: "#B45309", marginBottom: 8 }}>
                Select or + New customer above to enable <strong>Full Khata Credit</strong>.
              </div>
            )}

            <div className="kh-form-row" style={{ marginBottom: 10 }}>
              <div>
                <label style={{ fontSize: 11 }}>Cash (paise)</label>
                <input type="number" className="kh-input" value={cashPaise} onChange={(e) => setCashPaise(Number(e.target.value))} />
              </div>
              <div>
                <label style={{ fontSize: 11 }}>Digital / UPI (paise)</label>
                <input type="number" className="kh-input" value={digitalPaise} onChange={(e) => setDigitalPaise(Number(e.target.value))} />
              </div>
              <div>
                <label style={{ fontSize: 11 }}>Khata Credit (paise)</label>
                <input type="number" className="kh-input" value={creditPaise} onChange={(e) => setCreditPaise(Number(e.target.value))} />
              </div>
            </div>

            <label style={{ display: "flex", gap: 6, alignItems: "center", fontSize: 12, marginBottom: 10 }}>
              <input type="checkbox" checked={enforceCredit} onChange={(e) => setEnforceCredit(e.target.checked)} />
              Enforce customer credit limit
            </label>

            <button className="kh-btn" style={{ width: "100%" }} disabled={cart.length === 0} onClick={() => void handleCheckout()}>
              Finalize &amp; Issue GST Invoice (F9)
            </button>
          </div>
        </div>
      </div>

      {showAddCustomer && (
        <div
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.45)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 50
          }}
        >
          <form
            onSubmit={handleQuickCreateCustomer}
            className="kh-card"
            style={{ width: "100%", maxWidth: 420, padding: 20, boxShadow: "0 20px 40px rgba(0,0,0,0.2)" }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <h3 style={{ margin: 0 }}>Quick Add Customer</h3>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowAddCustomer(false)}>
                ×
              </button>
            </div>

            <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
              <div>
                <label style={{ fontSize: 12, fontWeight: 600 }}>Customer Name *</label>
                <input
                  className="kh-input"
                  placeholder="e.g. Suresh Kirana"
                  value={custName}
                  onChange={(e) => setCustName(e.target.value)}
                  autoFocus
                  required
                />
              </div>
              <div className="kh-form-2">
                <div>
                  <label style={{ fontSize: 12, fontWeight: 600 }}>Phone *</label>
                  <input
                    className="kh-input"
                    placeholder="9876543210"
                    value={custPhone}
                    onChange={(e) => setCustPhone(e.target.value)}
                    required
                  />
                </div>
                <div>
                  <label style={{ fontSize: 12, fontWeight: 600 }}>Credit Limit (Rs)</label>
                  <input
                    type="number"
                    className="kh-input"
                    value={custLimitRs}
                    onChange={(e) => setCustLimitRs(e.target.value)}
                  />
                </div>
              </div>
              <div className="kh-form-2">
                <div>
                  <label style={{ fontSize: 12, fontWeight: 600 }}>GSTIN (optional)</label>
                  <input
                    className="kh-input"
                    placeholder="27AABCU9603R1ZM"
                    value={custGstin}
                    onChange={(e) => setCustGstin(e.target.value)}
                  />
                </div>
                <div>
                  <label style={{ fontSize: 12, fontWeight: 600 }}>State Code</label>
                  <input
                    className="kh-input"
                    value={custStateCode}
                    onChange={(e) => setCustStateCode(e.target.value)}
                  />
                </div>
              </div>

              {custErr && (
                <div style={{ fontSize: 12, color: "var(--brand-danger)", background: "#FEF2F2", padding: 8, borderRadius: 6 }}>
                  {custErr}
                </div>
              )}

              <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 6 }}>
                <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowAddCustomer(false)}>
                  Cancel
                </button>
                <button type="submit" className="kh-btn" disabled={custBusy}>
                  {custBusy ? "Saving..." : "Save & Select Customer"}
                </button>
              </div>
            </div>
          </form>
        </div>
      )}

      {showAddItem && (
        <div
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.45)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 50
          }}
        >
          <form
            onSubmit={handleQuickCreateItem}
            className="kh-card"
            style={{ width: "100%", maxWidth: 480, padding: 20, boxShadow: "0 20px 40px rgba(0,0,0,0.2)" }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <h3 style={{ margin: 0 }}>Quick Add Item &amp; Add to Bill</h3>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowAddItem(false)}>
                ×
              </button>
            </div>

            <div className="kh-form-2" style={{ gap: 10 }}>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>SKU *</label>
                <input
                  className="kh-input"
                  placeholder="e.g. ATTA-5KG"
                  value={itemSku}
                  onChange={(e) => setItemSku(e.target.value)}
                  autoFocus
                  required
                />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Item Name *</label>
                <input
                  className="kh-input"
                  placeholder="e.g. Wheat Flour 5kg"
                  value={itemName}
                  onChange={(e) => setItemName(e.target.value)}
                  required
                />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Stock Type / Unit (UOM) *</label>
                <select className="kh-select" value={itemUom} onChange={(e) => setItemUom(e.target.value)}>
                  <option value="pcs">PCS (Pieces)</option>
                  <option value="bag">BAG (Bags)</option>
                  <option value="kg">KG (Kilograms)</option>
                  <option value="gm">GM (Grams)</option>
                  <option value="ltr">LTR (Liters)</option>
                  <option value="ml">ML (Milliliters)</option>
                  <option value="box">BOX (Boxes)</option>
                  <option value="pack">PACK (Packs)</option>
                  <option value="dozen">DOZEN</option>
                  <option value="meter">METER</option>
                  <option value="custom">Custom Unit...</option>
                </select>
              </div>
              {itemUom === "custom" ? (
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Custom UOM *</label>
                  <input className="kh-input" value={itemCustomUom} onChange={(e) => setItemCustomUom(e.target.value)} required />
                </div>
              ) : (
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Category</label>
                  <input className="kh-input" value={itemCategory} onChange={(e) => setItemCategory(e.target.value)} />
                </div>
              )}
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Sale Price (INR) *</label>
                <input type="number" step="0.01" className="kh-input" value={itemPriceRs} onChange={(e) => setItemPriceRs(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Cost Price (INR)</label>
                <input type="number" step="0.01" className="kh-input" value={itemCostRs} onChange={(e) => setItemCostRs(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Opening Stock</label>
                <input type="number" step="0.001" className="kh-input" value={itemStockQty} onChange={(e) => setItemStockQty(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>HSN Code</label>
                <input className="kh-input" value={itemHsn} onChange={(e) => setItemHsn(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>GST Slab</label>
                <select className="kh-select" value={itemGstBps} onChange={(e) => setItemGstBps(e.target.value)}>
                  <option value="0">0% GST</option>
                  <option value="500">5% GST</option>
                  <option value="1200">12% GST</option>
                  <option value="1800">18% GST</option>
                  <option value="2800">28% GST</option>
                </select>
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Tax Category</label>
                <select className="kh-select" value={itemTaxCat} onChange={(e) => setItemTaxCat(e.target.value)}>
                  <option value="TAXABLE">TAXABLE</option>
                  <option value="EXEMPT">EXEMPT</option>
                  <option value="NIL_RATED">NIL_RATED</option>
                  <option value="NON_GST">NON_GST</option>
                </select>
              </div>
              <div style={{ display: "flex", alignItems: "center", gridColumn: "1 / -1", fontSize: 12 }}>
                <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  <input type="checkbox" checked={itemTaxInc} onChange={(e) => setItemTaxInc(e.target.checked)} />
                  Tax-Inclusive Price
                </label>
              </div>
            </div>

            {itemErr && (
              <div style={{ fontSize: 12, color: "var(--brand-danger)", background: "#FEF2F2", padding: 8, borderRadius: 6, marginTop: 10 }}>
                {itemErr}
              </div>
            )}

            <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 12 }}>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowAddItem(false)}>
                Cancel
              </button>
              <button type="submit" className="kh-btn" disabled={itemBusy}>
                {itemBusy ? "Saving..." : "Save & Add to Bill"}
              </button>
            </div>
          </form>
        </div>
      )}

      {showReceipt && lastReceipt && (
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
          <div className="kh-card kh-print-sheet" style={{ width: "100%", maxWidth: 420, padding: 20, background: "#fff" }}>
            <div style={{ textAlign: "center", borderBottom: "1px dashed #cbd5e1", paddingBottom: 10, marginBottom: 10 }}>
              <div style={{ fontWeight: 800, fontSize: 18 }}>{branding.companyName}</div>
              {branding.invoiceHeader && <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>{branding.invoiceHeader}</div>}
              <div style={{ fontSize: 12, marginTop: 4 }}>
                Invoice: <strong>{lastReceipt.invoice_number}</strong> • {lastReceipt.business_date}
              </div>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Txn ID: {lastReceipt.txn_id}</div>
            </div>
            <table className="kh-table" style={{ marginBottom: 10 }}>
              <thead>
                <tr>
                  <th>Item</th>
                  <th>Qty</th>
                  <th>GST</th>
                  <th>Amt</th>
                </tr>
              </thead>
              <tbody>
                {lastReceipt.lines.map((l, idx) => (
                  <tr key={`${l.item_id}-${idx}`}>
                    <td>{l.name}</td>
                    <td>{formatMilliQty(l.qty_milli)}</td>
                    <td>{formatPaiseINR(l.cgst_paise + l.sgst_paise + l.igst_paise)}</td>
                    <td>{formatPaiseINR(l.line_total_paise)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <div style={{ fontSize: 13, lineHeight: 1.7, borderTop: "1px dashed #cbd5e1", paddingTop: 8 }}>
              <div>Taxable: {formatPaiseINR(lastReceipt.taxable_total_paise)} | GST: {formatPaiseINR(lastReceipt.tax_total_paise)}</div>
              <div style={{ fontWeight: 800, fontSize: 15 }}>Total Paid / Billed: {formatPaiseINR(lastReceipt.grand_total_paise)}</div>
              <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
                Cash: {formatPaiseINR(lastReceipt.payments.cash_paise)} | UPI/Digital: {formatPaiseINR(lastReceipt.payments.digital_paise)} | Khata:{" "}
                {formatPaiseINR(lastReceipt.payments.credit_to_khata_paise)}
              </div>
              {branding.invoiceFooter && <div style={{ textAlign: "center", marginTop: 8, fontSize: 11 }}>{branding.invoiceFooter}</div>}
            </div>
            <div className="no-print" style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 14 }}>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowReceipt(false)}>
                Close
              </button>
              <button type="button" className="kh-btn" onClick={() => window.print()}>
                Print / Save PDF
              </button>
            </div>
          </div>
        </div>
      )}
      <InvoiceSlipLookupModal
        open={showSlipLookup}
        onClose={() => setShowSlipLookup(false)}
        onSettled={(m) => {
          setNotice(m);
          void loadData();
        }}
      />
    </ErpAppShell>
  );
}
