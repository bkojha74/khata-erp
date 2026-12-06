"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  type InventoryItem,
  type PurchaseBill,
  type Supplier
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

export default function InventoryPage() {
  const { api, session } = useAuth();
  const [items, setItems] = useState<InventoryItem[]>([]);
  const [suppliers, setSuppliers] = useState<Supplier[]>([]);
  const [purchases, setPurchases] = useState<PurchaseBill[]>([]);
  const [q, setQ] = useState("");
  const [msg, setMsg] = useState("");

  // Add item form
  const [sku, setSku] = useState("");
  const [name, setName] = useState("");
  const [uom, setUom] = useState("PCS");
  const [hsnCode, setHsnCode] = useState("1006");
  const [priceRs, setPriceRs] = useState("100");
  const [openingStockQty, setOpeningStockQty] = useState("10");
  const [gstBps, setGstBps] = useState("500");

  // Stock adjustment
  const [adjItemId, setAdjItemId] = useState("");
  const [adjDelta, setAdjDelta] = useState("1000");
  const [adjType, setAdjType] = useState("ADJUSTMENT_POS");
  const [adjReason, setAdjReason] = useState("STOCK_COUNT");

  // Purchase bill
  const [supId, setSupId] = useState("");
  const [supInvNo, setSupInvNo] = useState("");
  const [purItemId, setPurItemId] = useState("");
  const [purQty, setPurQty] = useState("10000");
  const [purCostRs, setPurCostRs] = useState("80");

  const load = useCallback(async () => {
    if (!session?.access_token) {
      setMsg("Sign in at /login to load your workspace inventory.");
      return;
    }
    try {
      const [iRes, sRes, pRes] = await Promise.allSettled([
        api.listItems({ q }),
        api.listSuppliers(),
        api.listPurchases()
      ]);
      if (iRes.status === "fulfilled") {
        setItems(iRes.value.items || []);
      } else {
        setMsg(iRes.reason instanceof Error ? iRes.reason.message : "Failed to load inventory items");
      }
      if (sRes.status === "fulfilled") setSuppliers(sRes.value.suppliers || []);
      if (pRes.status === "fulfilled") setPurchases(pRes.value.purchases || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Inventory fetch failed");
    }
  }, [api, session, q]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <ErpAppShell>
      {msg && <div className="kh-card" style={{ marginBottom: 14 }}>{msg}</div>}

      <div className="kh-grid-2" style={{ marginBottom: 16 }}>
        <form
          className="kh-card"
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              const created = await api.createItem(
                {
                  sku,
                  name,
                  hsn_code: hsnCode || "1006",
                  uom: uom || "PCS",
                  tax_category: "TAXABLE",
                  gst_rate_bps: Number(gstBps),
                  opening_stock_milli: Math.round(Number(openingStockQty || 0) * 1000),
                  selling_price_paise: Math.round(Number(priceRs) * 100),
                  opening_cost_paise: Math.round(Number(priceRs) * 70),
                  reorder_level_milli: 5000,
                  tax_inclusive: false
                },
                generateIdempotencyKey("itm")
              );
              setSku("");
              setName("");
              setMsg(`Added SKU ${created.sku}`);
              void load();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Failed to add SKU");
            }
          }}
        >
          <h3 style={{ marginTop: 0 }}>Add Inventory SKU</h3>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8, marginBottom: 10 }}>
            <input className="kh-input" placeholder="SKU (e.g. RICE-5KG)" value={sku} onChange={(e) => setSku(e.target.value)} required />
            <input className="kh-input" placeholder="Item Name" value={name} onChange={(e) => setName(e.target.value)} required />
            <input className="kh-input" placeholder="Sale Price (INR)" value={priceRs} onChange={(e) => setPriceRs(e.target.value)} required />
            <input className="kh-input" placeholder="UOM (bag, PCS)" value={uom} onChange={(e) => setUom(e.target.value)} required />
            <input className="kh-input" placeholder="HSN Code" value={hsnCode} onChange={(e) => setHsnCode(e.target.value)} required />
            <input className="kh-input" placeholder="Opening Stock Qty" value={openingStockQty} onChange={(e) => setOpeningStockQty(e.target.value)} />
            <select className="kh-select" value={gstBps} onChange={(e) => setGstBps(e.target.value)}>
              <option value="0">0% GST</option>
              <option value="500">5% GST</option>
              <option value="1200">12% GST</option>
              <option value="1800">18% GST</option>
              <option value="2800">28% GST</option>
            </select>
          </div>
          <button className="kh-btn" type="submit">
            Create SKU
          </button>
        </form>

        <form
          className="kh-card"
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              await api.adjustStock(
                {
                  item_id: adjItemId,
                  qty_delta_milli: Number(adjDelta),
                  type: adjType,
                  reason_code: adjReason
                },
                generateIdempotencyKey("adj")
              );
              setMsg("Stock adjustment applied.");
              void load();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Adjustment failed");
            }
          }}
        >
          <h3 style={{ marginTop: 0 }}>Stock Adjustment / Damage</h3>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8, marginBottom: 10 }}>
            <select className="kh-select" value={adjItemId} onChange={(e) => setAdjItemId(e.target.value)} required>
              <option value="">Select Item</option>
              {items.map((it) => (
                <option key={it.item_id} value={it.item_id}>
                  {it.sku} - {it.name}
                </option>
              ))}
            </select>
            <select className="kh-select" value={adjType} onChange={(e) => setAdjType(e.target.value)}>
              <option value="ADJUSTMENT_POS">ADJUSTMENT_POS (+)</option>
              <option value="ADJUSTMENT_NEG">ADJUSTMENT_NEG (-)</option>
              <option value="DAMAGE">DAMAGE (-)</option>
            </select>
            <input className="kh-input" placeholder="Qty Milli (1000=1)" value={adjDelta} onChange={(e) => setAdjDelta(e.target.value)} required />
            <input className="kh-input" placeholder="Reason Code" value={adjReason} onChange={(e) => setAdjReason(e.target.value)} />
          </div>
          <button className="kh-btn" type="submit">
            Apply Adjustment
          </button>
        </form>
      </div>

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
          <h3 style={{ margin: 0 }}>SKU Catalog ({items.length})</h3>
          <input className="kh-input" style={{ width: 240 }} placeholder="Search SKU / barcode / name" value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <table className="kh-table">
          <thead>
            <tr>
              <th>SKU</th>
              <th>Name</th>
              <th>Sale Price</th>
              <th>WAC Cost</th>
              <th>Stock</th>
              <th>GST</th>
            </tr>
          </thead>
          <tbody>
            {items.map((it) => (
              <tr key={it.item_id}>
                <td>{it.sku}</td>
                <td>{it.name}</td>
                <td>{formatPaiseINR(it.selling_price_paise)}</td>
                <td>{formatPaiseINR(it.wac_cost_paise)}</td>
                <td>
                  <span className="kh-badge" style={{ background: it.current_stock_milli <= it.reorder_level_milli ? "#FEE2E2" : "#DCFCE7" }}>
                    {formatMilliQty(it.current_stock_milli, it.uom)}
                  </span>
                </td>
                <td>{(it.gst_rate_bps / 100).toFixed(0)}%</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Record Purchase Bill (WAC Recalculation)</h3>
        <form
          style={{ display: "grid", gridTemplateColumns: "1fr 1fr 1fr 100px 100px auto", gap: 8, marginBottom: 12 }}
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              const bill = await api.createPurchase(
                {
                  supplier_id: supId,
                  supplier_invoice_no: supInvNo,
                  business_date: new Date().toISOString().slice(0, 10),
                  buyer_state_code: "27",
                  payment_mode: "CREDIT_PAYABLE",
                  lines: [{ item_id: purItemId, qty_milli: Number(purQty), unit_cost_paise: Math.round(Number(purCostRs) * 100) }]
                },
                generateIdempotencyKey("pur")
              );
              setMsg(`Recorded Purchase ${bill.doc_number}`);
              void load();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Purchase failed");
            }
          }}
        >
          <select className="kh-select" value={supId} onChange={(e) => setSupId(e.target.value)} required>
            <option value="">Supplier</option>
            {suppliers.map((s) => (
              <option key={s.supplier_id} value={s.supplier_id}>
                {s.name}
              </option>
            ))}
          </select>
          <input className="kh-input" placeholder="Supplier Invoice #" value={supInvNo} onChange={(e) => setSupInvNo(e.target.value)} required />
          <select className="kh-select" value={purItemId} onChange={(e) => setPurItemId(e.target.value)} required>
            <option value="">Item</option>
            {items.map((it) => (
              <option key={it.item_id} value={it.item_id}>
                {it.name}
              </option>
            ))}
          </select>
          <input className="kh-input" placeholder="Qty Milli" value={purQty} onChange={(e) => setPurQty(e.target.value)} />
          <input className="kh-input" placeholder="Cost Rs" value={purCostRs} onChange={(e) => setPurCostRs(e.target.value)} />
          <button className="kh-btn" type="submit">
            Record Bill
          </button>
        </form>
        <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>Recent Purchase Bills: {purchases.length}</div>
      </div>
    </ErpAppShell>
  );
}
