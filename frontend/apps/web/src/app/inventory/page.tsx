"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  formatItemOfferLabel,
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  resolveBranchName,
  sanitizeMediaUrl,
  type InventoryItem,
  type PurchaseBill,
  type StockMovement,
  type StockTransfer,
  type Supplier
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { ImageUploadField } from "../../components/ImageUploadField";
import { useAuth } from "../../context/AuthContext";
import { importItemsBatch, parseSkuCsv, SAMPLE_STORE_ITEMS, SKU_CSV_TEMPLATE } from "../../lib/catalogImport";

const UOM_OPTIONS = ["pcs", "bag", "kg", "gm", "ltr", "ml", "box", "pack", "dozen", "meter"];

export default function InventoryPage() {
  const { api, session, activeBranchId, branches } = useAuth();
  const [items, setItems] = useState<InventoryItem[]>([]);
  const [itemsNextCursor, setItemsNextCursor] = useState<string | undefined>(undefined);
  const [suppliers, setSuppliers] = useState<Supplier[]>([]);
  const [purchases, setPurchases] = useState<PurchaseBill[]>([]);
  const [purchasesNextCursor, setPurchasesNextCursor] = useState<string | undefined>(undefined);
  const [transfers, setTransfers] = useState<StockTransfer[]>([]);
  const [trToBranchId, setTrToBranchId] = useState("");
  const [trNotes, setTrNotes] = useState("");
  const [trLines, setTrLines] = useState<{ item_id: string; qty: string }[]>([{ item_id: "", qty: "1" }]);
  const [trBusy, setTrBusy] = useState(false);
  const [q, setQ] = useState("");
  const [bulkBusy, setBulkBusy] = useState(false);
  const [msg, setMsg] = useState("");

  // Add item form
  const [sku, setSku] = useState("");
  const [name, setName] = useState("");
  const [barcode, setBarcode] = useState("");
  const [category, setCategory] = useState("General");
  const [uom, setUom] = useState("pcs");
  const [customUom, setCustomUom] = useState("");
  const [hsnCode, setHsnCode] = useState("1006");
  const [taxCategory, setTaxCategory] = useState("TAXABLE");
  const [priceRs, setPriceRs] = useState("100");
  const [costRs, setCostRs] = useState("70");
  const [openingStockQty, setOpeningStockQty] = useState("10");
  const [reorderQty, setReorderQty] = useState("5");
  const [gstBps, setGstBps] = useState("500");
  const [cessBps, setCessBps] = useState("0");
  const [taxInclusive, setTaxInclusive] = useState(false);
  const [offerLabel, setOfferLabel] = useState("");
  const [offerDiscountPct, setOfferDiscountPct] = useState("0");
  const [offerFlatRs, setOfferFlatRs] = useState("0");
  const [imageUrl, setImageUrl] = useState("");

  // View item modal (full image + SKU details)
  const [viewingItem, setViewingItem] = useState<InventoryItem | null>(null);

  // Edit item modal
  const [editing, setEditing] = useState<InventoryItem | null>(null);
  const [editName, setEditName] = useState("");
  const [editBarcode, setEditBarcode] = useState("");
  const [editCategory, setEditCategory] = useState("");
  const [editUom, setEditUom] = useState("pcs");
  const [editCustomUom, setEditCustomUom] = useState("");
  const [editHsn, setEditHsn] = useState("");
  const [editTaxCat, setEditTaxCat] = useState("TAXABLE");
  const [editGstBps, setEditGstBps] = useState("500");
  const [editCessBps, setEditCessBps] = useState("0");
  const [editPriceRs, setEditPriceRs] = useState("0");
  const [editCostRs, setEditCostRs] = useState("0");
  const [editReorderQty, setEditReorderQty] = useState("0");
  const [editOfferLabel, setEditOfferLabel] = useState("");
  const [editOfferDiscountPct, setEditOfferDiscountPct] = useState("0");
  const [editOfferFlatRs, setEditOfferFlatRs] = useState("0");
  const [editImageUrl, setEditImageUrl] = useState("");
  const [editTaxInc, setEditTaxInc] = useState(false);
  const [editActive, setEditActive] = useState(true);
  const [editBusy, setEditBusy] = useState(false);

  // Stock adjustment
  const [adjItemId, setAdjItemId] = useState("");
  const [adjDelta, setAdjDelta] = useState("1");

  // Add supplier
  const [supName, setSupName] = useState("");
  const [supPhone, setSupPhone] = useState("");
  const [supGstin, setSupGstin] = useState("");
  const [supStateCode, setSupStateCode] = useState("27");
  const [adjType, setAdjType] = useState("ADJUSTMENT_POS");
  const [adjReason, setAdjReason] = useState("STOCK_COUNT");

  // Purchase bill (multi-line) & supplier payment settlement
  const [supId, setSupId] = useState("");
  const [supInvNo, setSupInvNo] = useState("");
  const [purPaymentMode, setPurPaymentMode] = useState<"CREDIT_PAYABLE" | "CASH" | "BANK_UPI">("CREDIT_PAYABLE");
  const [purLines, setPurLines] = useState<{ item_id: string; qty: string; unitCostRs: string }[]>([
    { item_id: "", qty: "1", unitCostRs: "" }
  ]);
  const [payingSup, setPayingSup] = useState<Supplier | null>(null);
  const [payAmtRs, setPayAmtRs] = useState("");
  const [payMode, setPayMode] = useState<"BANK_UPI" | "CASH">("BANK_UPI");
  const [payRefNo, setPayRefNo] = useState("");
  const [payNotes, setPayNotes] = useState("");

  // Stock Movement History modal
  const [movementModalItem, setMovementModalItem] = useState<InventoryItem | "ALL" | null>(null);
  const [movements, setMovements] = useState<StockMovement[]>([]);
  const [movementsLoading, setMovementsLoading] = useState(false);

  const load = useCallback(async () => {
    if (!session?.access_token) {
      setMsg("Sign in at /login to load your workspace inventory.");
      return;
    }
    try {
      const [iRes, sRes, pRes, tRes] = await Promise.allSettled([
        api.listItems({ q, limit: 100 }),
        api.listSuppliers(),
        api.listPurchases({ limit: 100 }),
        api.listTransfers({ all_branches: true, limit: 50 })
      ]);
      if (iRes.status === "fulfilled") {
        setItems(iRes.value.items || []);
        setItemsNextCursor(iRes.value.next_cursor);
      } else {
        setMsg(iRes.reason instanceof Error ? iRes.reason.message : "Failed to load inventory items");
      }
      if (sRes.status === "fulfilled") setSuppliers(sRes.value.suppliers || []);
      if (pRes.status === "fulfilled") {
        setPurchases(pRes.value.purchases || []);
        setPurchasesNextCursor(pRes.value.next_cursor);
      }
      if (tRes.status === "fulfilled") {
        setTransfers(tRes.value.transfers || []);
      }
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Inventory fetch failed");
    }
  }, [api, session, q]);

  useEffect(() => {
    if (typeof window !== "undefined") {
      const sp = new URLSearchParams(window.location.search);
      const qParam = sp.get("q");
      if (qParam) setQ(qParam);
    }
  }, []);

  useEffect(() => {
    setItems([]);
    setPurchases([]);
    setAdjItemId("");
    setPurLines([{ item_id: "", qty: "1", unitCostRs: "" }]);
    setTrLines([{ item_id: "", qty: "1" }]);
    const sibling = branches.find((b) => b.branch_id !== activeBranchId);
    setTrToBranchId(sibling?.branch_id || "");
    void load();
  }, [load, activeBranchId, branches]);

  async function openMovements(target: InventoryItem | "ALL") {
    setMovementModalItem(target);
    setMovementsLoading(true);
    try {
      const res = await api.listMovements({
        item_id: target === "ALL" ? undefined : target.item_id,
        limit: 100
      });
      setMovements(res.movements || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to load stock movements");
      setMovements([]);
    } finally {
      setMovementsLoading(false);
    }
  }

  const activeBranch = branches.find((b) => b.branch_id === activeBranchId);

  function openEditModal(it: InventoryItem) {
    const rawUom = (it.uom || "pcs").toLowerCase();
    const isStd = UOM_OPTIONS.includes(rawUom);
    setEditing(it);
    setEditName(it.name);
    setEditBarcode(it.barcode || "");
    setEditCategory(it.category || "");
    setEditUom(isStd ? rawUom : "custom");
    setEditCustomUom(isStd ? "" : it.uom || "");
    setEditHsn(it.hsn_code || "");
    setEditTaxCat(it.tax_category || "TAXABLE");
    setEditGstBps(String(it.gst_rate_bps ?? 500));
    setEditCessBps(String(it.cess_bps ?? 0));
    setEditPriceRs(String((it.selling_price_paise || 0) / 100));
    setEditCostRs(String((it.wac_cost_paise || 0) / 100));
    setEditReorderQty(String((it.reorder_level_milli || 0) / 1000));
    setEditOfferLabel(it.offer_label || "");
    setEditOfferDiscountPct(String((it.offer_discount_bps || 0) / 100));
    setEditOfferFlatRs(String((it.offer_discount_paise || 0) / 100));
    setEditImageUrl(it.image_url || "");
    setEditTaxInc(Boolean(it.tax_inclusive));
    setEditActive(it.active ?? true);
  }

  async function handleSaveEdit(e: React.FormEvent) {
    e.preventDefault();
    if (!editing) return;
    setEditBusy(true);
    try {
      const resolvedUom = editUom === "custom" ? editCustomUom.trim() || "pcs" : editUom;
      const updated = await api.updateItem(
        editing.item_id,
        {
          name: editName.trim(),
          barcode: editBarcode.trim(),
          category: editCategory.trim(),
          uom: resolvedUom,
          hsn_code: editHsn.trim(),
          tax_category: editTaxCat,
          gst_rate_bps: Number(editGstBps),
          cess_bps: Math.max(0, Number(editCessBps || 0)),
          tax_inclusive: editTaxInc,
          selling_price_paise: Math.round(Number(editPriceRs || 0) * 100),
          wac_cost_paise: Math.round(Number(editCostRs || 0) * 100),
          reorder_level_milli: Math.round(Number(editReorderQty || 0) * 1000),
          offer_label: editOfferLabel.trim(),
          offer_discount_bps: Math.round(Math.max(0, Number(editOfferDiscountPct || 0)) * 100),
          offer_discount_paise: Math.round(Math.max(0, Number(editOfferFlatRs || 0)) * 100),
          image_url: editImageUrl.trim(),
          active: editActive
        },
        generateIdempotencyKey("edtitm")
      );
      setItems((prev) => prev.map((it) => (it.item_id === updated.item_id ? updated : it)));
      if (updated.uom !== resolvedUom) {
        setMsg(`Saved ${updated.sku}, but backend kept UOM "${updated.uom}" (rebuild/restart inventory-service to enable UOM updates).`);
      } else {
        setMsg(`Updated ${updated.sku} (${updated.name}, ${updated.uom}).`);
      }
      setEditing(null);
      void load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to update item");
    } finally {
      setEditBusy(false);
    }
  }

  const supplierById = new Map(suppliers.map((s) => [s.supplier_id, s]));
  const itemById = new Map(items.map((it) => [it.item_id, it]));
  const selectedAdjItem = itemById.get(adjItemId);
  const activeUomLabel = uom === "custom" ? customUom || "unit" : uom;
  const editUomLabel = editUom === "custom" ? editCustomUom || "unit" : editUom;

  return (
    <ErpAppShell>
      <div
        className="kh-card"
        style={{
          marginBottom: 14,
          display: "flex",
          justifyContent: "space-between",
          alignItems: "center",
          gap: 10,
          flexWrap: "wrap",
          background: "#F0FDFA",
          borderColor: "#99F6E4"
        }}
      >
        <div style={{ fontSize: 13 }}>
          <strong>Active Branch Inventory:</strong>{" "}
          {activeBranch ? `${activeBranch.name} (State ${activeBranch.state_code})` : activeBranchId}
        </div>
        <div style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center" }}>
          <button
            type="button"
            className="kh-btn kh-btn-secondary"
            disabled={bulkBusy}
            onClick={() => {
              const blob = new Blob([SKU_CSV_TEMPLATE], { type: "text/csv;charset=utf-8;" });
              const url = URL.createObjectURL(blob);
              const a = document.createElement("a");
              a.href = url;
              a.download = "khata-erp-sku-template.csv";
              a.click();
              URL.revokeObjectURL(url);
            }}
          >
            CSV Template
          </button>
          <label className="kh-btn kh-btn-secondary" style={{ cursor: bulkBusy ? "wait" : "pointer", display: "inline-flex", alignItems: "center" }}>
            {bulkBusy ? "Importing..." : "Bulk Import CSV"}
            <input
              type="file"
              accept=".csv,text/csv"
              disabled={bulkBusy}
              style={{ display: "none" }}
              onChange={async (e) => {
                const file = e.target.files?.[0];
                e.target.value = "";
                if (!file) return;
                setBulkBusy(true);
                try {
                  const text = await file.text();
                  const { items: parsed, skipped } = parseSkuCsv(text);
                  if (parsed.length === 0) {
                    setMsg(skipped[0] || "No valid SKU rows found in CSV.");
                    return;
                  }
                  const res = await importItemsBatch(api, parsed);
                  setMsg(
                    `Imported ${res.created} SKU(s) from CSV${res.failed ? ` (${res.failed} duplicate/failed)` : ""}${skipped.length ? ` • ${skipped.length} invalid row(s) skipped` : ""}.`
                  );
                  void load();
                } finally {
                  setBulkBusy(false);
                }
              }}
            />
          </label>
          <button
            type="button"
            className="kh-btn"
            disabled={bulkBusy}
            onClick={async () => {
              setBulkBusy(true);
              try {
                const res = await importItemsBatch(api, SAMPLE_STORE_ITEMS);
                setMsg(
                  `Loaded ${res.created} sample retail SKU(s)${res.failed ? ` (${res.failed} already existed)` : ""}. Ready for POS billing!`
                );
                void load();
              } finally {
                setBulkBusy(false);
              }
            }}
          >
            {bulkBusy ? "Loading..." : "Load 8 Sample Store Items"}
          </button>
        </div>
      </div>
      {msg && <div className="kh-card" style={{ marginBottom: 14 }}>{msg}</div>}

      <div className="kh-grid-2" style={{ marginBottom: 16 }}>
        <form
          className="kh-card"
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              const resolvedUom = uom === "custom" ? customUom.trim() || "pcs" : uom;
              const created = await api.createItem(
                {
                  sku: sku.trim(),
                  barcode: barcode.trim() || undefined,
                  name: name.trim(),
                  category: category.trim() || "General",
                  hsn_code: hsnCode.trim() || "1006",
                  uom: resolvedUom,
                  tax_category: taxCategory,
                  gst_rate_bps: Number(gstBps),
                  cess_bps: Math.max(0, Number(cessBps || 0)),
                  opening_stock_milli: Math.round(Number(openingStockQty || 0) * 1000),
                  selling_price_paise: Math.round(Number(priceRs || 0) * 100),
                  opening_cost_paise: Math.round(Number(costRs || 0) * 100),
                  reorder_level_milli: Math.round(Number(reorderQty || 0) * 1000),
                  offer_label: offerLabel.trim() || undefined,
                  offer_discount_bps: Math.round(Math.max(0, Number(offerDiscountPct || 0)) * 100),
                  offer_discount_paise: Math.round(Math.max(0, Number(offerFlatRs || 0)) * 100),
                  image_url: imageUrl.trim() || undefined,
                  tax_inclusive: taxInclusive
                },
                generateIdempotencyKey("itm")
              );
              setSku("");
              setName("");
              setBarcode("");
              setOfferLabel("");
              setOfferDiscountPct("0");
              setOfferFlatRs("0");
              setImageUrl("");
              setMsg(`Added SKU ${created.sku} (${created.uom})`);
              void load();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Failed to add SKU");
            }
          }}
        >
          <h3 style={{ marginTop: 0 }}>Add Inventory SKU</h3>
          <div className="kh-form-2" style={{ marginBottom: 10 }}>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>SKU *</label>
              <input className="kh-input" placeholder="e.g. RICE-5KG" value={sku} onChange={(e) => setSku(e.target.value)} required />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Item Name *</label>
              <input className="kh-input" placeholder="e.g. Basmati Rice 5kg" value={name} onChange={(e) => setName(e.target.value)} required />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Barcode / EAN</label>
              <input className="kh-input" placeholder="e.g. 8901234567890" value={barcode} onChange={(e) => setBarcode(e.target.value)} />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Stock Type / Unit (UOM) *</label>
              <select className="kh-select" value={uom} onChange={(e) => setUom(e.target.value)}>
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
            {uom === "custom" && (
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Custom UOM *</label>
                <input className="kh-input" placeholder="e.g. quintal, carton" value={customUom} onChange={(e) => setCustomUom(e.target.value)} required />
              </div>
            )}
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Category</label>
              <input className="kh-input" placeholder="e.g. Grains, FMCG" value={category} onChange={(e) => setCategory(e.target.value)} />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Sale Price (INR) *</label>
              <input type="number" step="0.01" className="kh-input" value={priceRs} onChange={(e) => setPriceRs(e.target.value)} required />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Cost / WAC (INR)</label>
              <input type="number" step="0.01" className="kh-input" value={costRs} onChange={(e) => setCostRs(e.target.value)} />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Opening Stock ({activeUomLabel})</label>
              <input type="number" step="0.001" className="kh-input" value={openingStockQty} onChange={(e) => setOpeningStockQty(e.target.value)} />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Low Stock Alert Level ({activeUomLabel})</label>
              <input type="number" step="0.001" className="kh-input" value={reorderQty} onChange={(e) => setReorderQty(e.target.value)} />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>HSN Code</label>
              <input className="kh-input" value={hsnCode} onChange={(e) => setHsnCode(e.target.value)} required />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>GST Slab</label>
              <select className="kh-select" value={gstBps} onChange={(e) => setGstBps(e.target.value)}>
                <option value="0">0% GST</option>
                <option value="500">5% GST</option>
                <option value="1200">12% GST</option>
                <option value="1800">18% GST</option>
                <option value="2800">28% GST</option>
              </select>
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Cess (bps, optional)</label>
              <input type="number" min="0" step="100" className="kh-input" placeholder="e.g. 500 = 5%" value={cessBps} onChange={(e) => setCessBps(e.target.value)} />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Tax Category</label>
              <select className="kh-select" value={taxCategory} onChange={(e) => setTaxCategory(e.target.value)}>
                <option value="TAXABLE">TAXABLE</option>
                <option value="EXEMPT">EXEMPT</option>
                <option value="NIL_RATED">NIL_RATED</option>
                <option value="NON_GST">NON_GST</option>
              </select>
            </div>
            <div style={{ display: "flex", alignItems: "flex-end", paddingBottom: 6 }}>
              <label style={{ display: "flex", gap: 6, alignItems: "center", fontSize: 12 }}>
                <input type="checkbox" checked={taxInclusive} onChange={(e) => setTaxInclusive(e.target.checked)} />
                Tax-Inclusive Price
              </label>
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Offer Label (optional)</label>
              <input className="kh-input" placeholder="e.g. Festive Deal, Combo" value={offerLabel} onChange={(e) => setOfferLabel(e.target.value)} />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Offer Discount %</label>
              <input type="number" step="0.5" min="0" max="100" className="kh-input" value={offerDiscountPct} onChange={(e) => setOfferDiscountPct(e.target.value)} />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Flat Offer Discount (INR / unit)</label>
              <input type="number" step="1" min="0" className="kh-input" value={offerFlatRs} onChange={(e) => setOfferFlatRs(e.target.value)} />
            </div>
            <div style={{ gridColumn: "1 / -1" }}>
              <ImageUploadField
                label="Item Image (optional — uploaded to CDN)"
                value={imageUrl}
                onChange={setImageUrl}
                onUpload={(blob) => api.uploadMedia(blob, "items")}
              />
            </div>
          </div>
          <button className="kh-btn" type="submit">
            Create SKU
          </button>
        </form>

        <form
          className="kh-card"
          onSubmit={async (e) => {
            e.preventDefault();
            const absMilli = Math.round(Math.abs(Number(adjDelta || 0)) * 1000);
            if (absMilli <= 0) {
              setMsg("Adjustment quantity must be greater than 0.");
              return;
            }
            const signedDeltaMilli = adjType === "ADJUSTMENT_POS" ? absMilli : -absMilli;
            try {
              await api.adjustStock(
                {
                  item_id: adjItemId,
                  qty_delta_milli: signedDeltaMilli,
                  type: adjType,
                  reason_code: adjReason.trim() || adjType
                },
                generateIdempotencyKey("adj")
              );
              const qtyLabel = formatMilliQty(signedDeltaMilli, selectedAdjItem?.uom || "unit");
              setMsg(`Stock adjustment applied (${signedDeltaMilli > 0 ? `+${qtyLabel}` : qtyLabel}, ${adjType}).`);
              void load();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Adjustment failed");
            }
          }}
        >
          <h3 style={{ marginTop: 0 }}>Stock Adjustment / Damage</h3>
          <div className="kh-form-2" style={{ marginBottom: 10 }}>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Item *</label>
              <select className="kh-select" value={adjItemId} onChange={(e) => setAdjItemId(e.target.value)} required>
                <option value="">Select Item</option>
                {items.map((it) => (
                  <option key={it.item_id} value={it.item_id}>
                    {it.sku} - {it.name} ({it.uom || "pcs"})
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Adjustment Type *</label>
              <select
                className="kh-select"
                value={adjType}
                onChange={(e) => {
                  const next = e.target.value;
                  setAdjType(next);
                  if (adjReason === "STOCK_COUNT" && next === "DAMAGE") setAdjReason("DAMAGED_GOODS");
                  else if (adjReason === "DAMAGED_GOODS" && next !== "DAMAGE") setAdjReason("STOCK_COUNT");
                }}
              >
                <option value="ADJUSTMENT_POS">ADJUSTMENT_POS (+)</option>
                <option value="ADJUSTMENT_NEG">ADJUSTMENT_NEG (-)</option>
                <option value="DAMAGE">DAMAGE (-)</option>
              </select>
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>
                Qty ({selectedAdjItem?.uom || "unit"}) *
              </label>
              <input
                type="number"
                step="0.001"
                min="0.001"
                className="kh-input"
                placeholder="e.g. 1"
                value={adjDelta}
                onChange={(e) => setAdjDelta(e.target.value)}
                required
              />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Reason Code</label>
              <input
                className="kh-input"
                placeholder="e.g. STOCK_COUNT, DAMAGED_GOODS"
                value={adjReason}
                onChange={(e) => setAdjReason(e.target.value)}
              />
            </div>
          </div>
          <button className="kh-btn" type="submit">
            Apply Adjustment
          </button>
        </form>
      </div>

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10, gap: 8, flexWrap: "wrap" }}>
          <h3 style={{ margin: 0 }}>SKU Catalog ({items.length})</h3>
          <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
            <button type="button" className="kh-btn kh-btn-secondary" onClick={() => void openMovements("ALL")}>
              Stock Movements Log
            </button>
            <input className="kh-input" style={{ width: "100%", maxWidth: 260 }} placeholder="Search SKU / barcode / name" value={q} onChange={(e) => setQ(e.target.value)} />
          </div>
        </div>
        <table className="kh-table">
          <thead>
            <tr>
              <th>SKU</th>
              <th>Name &amp; Category</th>
              <th>Sale Price</th>
              <th>WAC Cost</th>
              <th>Stock</th>
              <th>GST</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {items.map((it) => (
              <tr key={it.item_id}>
                <td>{it.sku}</td>
                <td>
                  <div style={{ display: "flex", gap: 10, alignItems: "center" }}>
                    <button
                      type="button"
                      onClick={() => setViewingItem(it)}
                      title="View full image & SKU details"
                      style={{
                        padding: 0,
                        border: "none",
                        background: "transparent",
                        cursor: "pointer",
                        flexShrink: 0,
                        display: "block"
                      }}
                    >
                      {sanitizeMediaUrl(it.image_url) ? (
                        <img
                          src={sanitizeMediaUrl(it.image_url)}
                          alt={it.name}
                          style={{ width: 38, height: 38, borderRadius: 6, objectFit: "cover", border: "1px solid var(--brand-border)", display: "block" }}
                        />
                      ) : (
                        <div style={{ width: 38, height: 38, borderRadius: 6, background: "#F1F5F9", display: "grid", placeItems: "center", fontSize: 14, color: "var(--brand-muted)" }}>
                          📦
                        </div>
                      )}
                    </button>
                    <div>
                      <div style={{ fontWeight: 600, display: "flex", gap: 6, alignItems: "center", flexWrap: "wrap" }}>
                        <span>{it.name}</span>
                        {formatItemOfferLabel(it) && (
                          <span className="kh-badge" style={{ background: "#FEF3C7", color: "#92400E" }}>
                            {formatItemOfferLabel(it)}
                          </span>
                        )}
                      </div>
                      <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                        {it.category || "General"} • HSN {it.hsn_code || "-"}{it.barcode ? ` • EAN ${it.barcode}` : ""}
                      </div>
                    </div>
                  </div>
                </td>
                <td>{formatPaiseINR(it.selling_price_paise)}</td>
                <td>{formatPaiseINR(it.wac_cost_paise)}</td>
                <td>
                  <span className="kh-badge" style={{ background: it.current_stock_milli <= it.reorder_level_milli ? "#FEE2E2" : "#DCFCE7" }}>
                    {formatMilliQty(it.current_stock_milli, it.uom)}
                  </span>
                </td>
                <td>
                  {(it.gst_rate_bps / 100).toFixed(0)}%
                  {(it.cess_bps ?? 0) > 0 ? ` + ${((it.cess_bps ?? 0) / 100).toFixed(0)}% cess` : ""}
                </td>
                <td>
                  <span className="kh-badge">{it.active === false ? "INACTIVE" : "ACTIVE"}</span>
                </td>
                <td style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                  <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setViewingItem(it)}>
                    View
                  </button>
                  <button type="button" className="kh-btn kh-btn-secondary" onClick={() => void openMovements(it)}>
                    History
                  </button>
                  <button type="button" className="kh-btn kh-btn-secondary" onClick={() => openEditModal(it)}>
                    Edit
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        {itemsNextCursor && (
          <div style={{ marginTop: 10 }}>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              onClick={async () => {
                const more = await api.listItems({ q, limit: 100, cursor: itemsNextCursor });
                setItems((prev) => [...prev, ...(more.items || [])]);
                setItemsNextCursor(more.next_cursor);
              }}
            >
              Load More SKUs
            </button>
          </div>
        )}
      </div>

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <h3 style={{ marginTop: 0 }}>Suppliers ({suppliers.length})</h3>
        <form
          className="kh-form-row"
          style={{ marginBottom: 10 }}
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              const created = await api.createSupplier(
                {
                  name: supName.trim(),
                  phone: supPhone.trim(),
                  gstin: supGstin.trim() || undefined,
                  state_code: supStateCode.trim() || "27"
                },
                generateIdempotencyKey("sup")
              );
              setSuppliers((prev) => [created, ...prev]);
              setSupId(created.supplier_id);
              setSupName("");
              setSupPhone("");
              setSupGstin("");
              setMsg(`Added supplier ${created.name}`);
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Failed to create supplier");
            }
          }}
        >
          <div>
            <label style={{ fontSize: 11, fontWeight: 600 }}>Supplier Name *</label>
            <input className="kh-input" placeholder="e.g. DMart Wholesale" value={supName} onChange={(e) => setSupName(e.target.value)} required />
          </div>
          <div>
            <label style={{ fontSize: 11, fontWeight: 600 }}>Phone *</label>
            <input className="kh-input" placeholder="10-digit phone" value={supPhone} onChange={(e) => setSupPhone(e.target.value)} required />
          </div>
          <div>
            <label style={{ fontSize: 11, fontWeight: 600 }}>GSTIN (optional)</label>
            <input className="kh-input" placeholder="27ABCDE1234F1Z5" value={supGstin} onChange={(e) => setSupGstin(e.target.value)} />
          </div>
          <div>
            <label style={{ fontSize: 11, fontWeight: 600 }}>State Code *</label>
            <input className="kh-input" placeholder="27" value={supStateCode} onChange={(e) => setSupStateCode(e.target.value)} required />
          </div>
          <button className="kh-btn" type="submit">
            + Add Supplier
          </button>
        </form>
        {suppliers.length > 0 && (
          <table className="kh-table" style={{ marginTop: 10 }}>
            <thead>
              <tr>
                <th>Supplier</th>
                <th>Phone</th>
                <th>GSTIN</th>
                <th>State</th>
                <th>Payable Balance</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {suppliers.map((s) => (
                <tr key={s.supplier_id}>
                  <td><strong>{s.name}</strong></td>
                  <td>{s.phone || "—"}</td>
                  <td>{s.gstin || "—"}</td>
                  <td>{s.state_code || "—"}</td>
                  <td style={{ fontWeight: 600, color: (s.payable_balance_paise || 0) > 0 ? "#B91C1C" : undefined }}>
                    {formatPaiseINR(s.payable_balance_paise || 0)}
                  </td>
                  <td>
                    {(s.payable_balance_paise || 0) > 0 ? (
                      <button
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        onClick={() => {
                          setPayingSup(s);
                          setPayAmtRs(String((s.payable_balance_paise || 0) / 100));
                          setPayMode("BANK_UPI");
                          setPayRefNo("");
                          setPayNotes("");
                        }}
                      >
                        Settle Payable
                      </button>
                    ) : (
                      <span style={{ fontSize: 12, color: "var(--brand-muted)" }}>Settled</span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}

        {payingSup && (
          <form
            style={{
              marginTop: 12,
              padding: 12,
              borderRadius: 8,
              background: "var(--brand-surface)",
              border: "1px solid var(--brand-border)"
            }}
            onSubmit={async (e) => {
              e.preventDefault();
              try {
                const amountPaise = Math.round(Number(payAmtRs || 0) * 100);
                if (!Number.isFinite(amountPaise) || amountPaise <= 0) {
                  setMsg("Payment amount must be positive.");
                  return;
                }
                const res = await api.recordSupplierPayment(
                  payingSup.supplier_id,
                  {
                    amount_paise: amountPaise,
                    payment_mode: payMode,
                    reference_no: payRefNo.trim() || undefined,
                    notes: payNotes.trim() || undefined
                  },
                  generateIdempotencyKey("suppay")
                );
                setSuppliers((prev) => prev.map((x) => (x.supplier_id === res.supplier.supplier_id ? res.supplier : x)));
                setPayingSup(null);
                setMsg(`Settled ${formatPaiseINR(amountPaise)} for ${res.supplier.name}.`);
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "Supplier payment failed");
              }
            }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
              <strong style={{ fontSize: 13 }}>
                Pay Supplier: {payingSup.name} (Due {formatPaiseINR(payingSup.payable_balance_paise || 0)})
              </strong>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setPayingSup(null)}>
                ×
              </button>
            </div>
            <div className="kh-form-row">
              <input
                type="number"
                step="0.01"
                min="0.01"
                className="kh-input"
                placeholder="Amount INR"
                value={payAmtRs}
                onChange={(e) => setPayAmtRs(e.target.value)}
                required
              />
              <select className="kh-select" value={payMode} onChange={(e) => setPayMode(e.target.value as "BANK_UPI" | "CASH")}>
                <option value="BANK_UPI">Bank / UPI</option>
                <option value="CASH">Cash</option>
              </select>
              <input className="kh-input" placeholder="UTR / Ref # (optional)" value={payRefNo} onChange={(e) => setPayRefNo(e.target.value)} />
              <input className="kh-input" placeholder="Notes (optional)" value={payNotes} onChange={(e) => setPayNotes(e.target.value)} />
              <button className="kh-btn" type="submit">
                Confirm Payment
              </button>
            </div>
          </form>
        )}
      </div>

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Record Multi-Line Purchase Bill (WAC Recalculation)</h3>
        <form
          style={{ marginBottom: 14, display: "grid", gap: 10 }}
          onSubmit={async (e) => {
            e.preventDefault();
            const parsedLines = purLines
              .map((ln) => ({
                item_id: ln.item_id,
                qty_milli: Math.round(Number(ln.qty || 0) * 1000),
                unit_cost_paise: Math.round(Number(ln.unitCostRs || 0) * 100)
              }))
              .filter((ln) => ln.item_id && ln.qty_milli > 0);
            if (parsedLines.length === 0) {
              setMsg("Add at least one purchase item line with qty > 0.");
              return;
            }
            try {
              const nowD = new Date();
              const localDate = `${nowD.getFullYear()}-${String(nowD.getMonth() + 1).padStart(2, "0")}-${String(nowD.getDate()).padStart(2, "0")}`;
              const bill = await api.createPurchase(
                {
                  supplier_id: supId,
                  supplier_invoice_no: supInvNo.trim(),
                  business_date: localDate,
                  buyer_state_code: activeBranch?.state_code || "27",
                  payment_mode: purPaymentMode,
                  lines: parsedLines
                },
                generateIdempotencyKey("pur")
              );
              setSupInvNo("");
              setPurLines([{ item_id: "", qty: "1", unitCostRs: "" }]);
              setMsg(`Recorded Purchase Bill ${bill.doc_number} (${parsedLines.length} lines)`);
              void load();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Purchase failed");
            }
          }}
        >
          <div className="kh-form-row">
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Supplier *</label>
              <select className="kh-select" value={supId} onChange={(e) => setSupId(e.target.value)} required>
                <option value="">Select Supplier</option>
                {suppliers.map((s) => (
                  <option key={s.supplier_id} value={s.supplier_id}>
                    {s.name}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Supplier Invoice # (optional)</label>
              <input
                className="kh-input"
                placeholder="Auto Bill # if blank"
                value={supInvNo}
                onChange={(e) => setSupInvNo(e.target.value)}
              />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Payment Mode</label>
              <select className="kh-select" value={purPaymentMode} onChange={(e) => setPurPaymentMode(e.target.value as "CREDIT_PAYABLE" | "CASH" | "BANK_UPI")}>
                <option value="CREDIT_PAYABLE">Credit Payable</option>
                <option value="CASH">Cash Paid</option>
                <option value="BANK_UPI">Bank / UPI Paid</option>
              </select>
            </div>
          </div>

          <div style={{ display: "grid", gap: 8 }}>
            {purLines.map((ln, idx) => {
              const rowItem = itemById.get(ln.item_id);
              return (
                <div key={idx} className="kh-form-row" style={{ alignItems: "flex-end" }}>
                  <div>
                    <label style={{ fontSize: 11, fontWeight: 600 }}>Item #{idx + 1} *</label>
                    <select
                      className="kh-select"
                      value={ln.item_id}
                      onChange={(e) => {
                        const nextItemId = e.target.value;
                        const picked = itemById.get(nextItemId);
                        const defaultCost =
                          picked && picked.wac_cost_paise > 0 ? (picked.wac_cost_paise / 100).toFixed(2) : "";
                        setPurLines((prev) =>
                          prev.map((row, i) =>
                            i === idx ? { ...row, item_id: nextItemId, unitCostRs: defaultCost } : row
                          )
                        );
                      }}
                      required
                    >
                      <option value="">Select Item</option>
                      {items.map((it) => (
                        <option key={it.item_id} value={it.item_id}>
                          {it.name} ({it.uom || "pcs"})
                        </option>
                      ))}
                    </select>
                  </div>
                  <div>
                    <label style={{ fontSize: 11, fontWeight: 600 }}>Qty ({rowItem?.uom || "unit"}) *</label>
                    <input
                      type="number"
                      step="0.001"
                      min="0.001"
                      className="kh-input"
                      value={ln.qty}
                      onChange={(e) =>
                        setPurLines((prev) => prev.map((row, i) => (i === idx ? { ...row, qty: e.target.value } : row)))
                      }
                      required
                    />
                  </div>
                  <div>
                    <label style={{ fontSize: 11, fontWeight: 600 }}>Unit Cost (INR) *</label>
                    <input
                      type="number"
                      step="0.01"
                      min="0"
                      className="kh-input"
                      value={ln.unitCostRs}
                      onChange={(e) =>
                        setPurLines((prev) => prev.map((row, i) => (i === idx ? { ...row, unitCostRs: e.target.value } : row)))
                      }
                      required
                    />
                  </div>
                  {purLines.length > 1 && (
                    <button
                      type="button"
                      className="kh-btn kh-btn-secondary"
                      onClick={() => setPurLines((prev) => prev.filter((_, i) => i !== idx))}
                    >
                      Remove
                    </button>
                  )}
                </div>
              );
            })}
          </div>

          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              onClick={() => setPurLines((prev) => [...prev, { item_id: "", qty: "1", unitCostRs: "0" }])}
            >
              + Add Line Item
            </button>
            <button className="kh-btn" type="submit">
              Record Purchase Bill
            </button>
          </div>
        </form>

              <div style={{ fontSize: 12, fontWeight: 600, marginBottom: 8 }}>
                Recent Purchase Bills ({purchases.length})
              </div>
              {purchases.length === 0 ? (
                <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
                  No purchase bills recorded yet.
                </div>
              ) : (
                <table className="kh-table">
                  <thead>
                    <tr>
                      <th>Bill # (Auto)</th>
                      <th>Supplier</th>
                      <th>Supplier Inv #</th>
                      <th>Date</th>
                      <th>Items &amp; Qty</th>
                      <th>Grand Total</th>
                    </tr>
                  </thead>
                  <tbody>
                    {purchases.map((bill) => {
                      const sup = supplierById.get(bill.supplier_id);
                      const lineText = (bill.lines || [])
                        .map((ln) => {
                          const it = itemById.get(ln.item_id);
                          const label = it ? it.name : ln.item_id;
                          const uomLabel = it?.uom || "unit";
                          return `${label}: ${formatMilliQty(ln.qty_milli, uomLabel)} @ ${formatPaiseINR(ln.unit_cost_paise)}`;
                        })
                        .join(" • ");
                      return (
                        <tr key={bill.purchase_id}>
                          <td style={{ fontWeight: 600 }}>{bill.doc_number}</td>
                          <td>{sup ? sup.name : bill.supplier_id}</td>
                          <td>{bill.supplier_invoice_no || "—"}</td>
                          <td>{bill.business_date || bill.created_at.slice(0, 10)}</td>
                          <td style={{ fontSize: 12 }}>{lineText || "—"}</td>
                          <td style={{ fontWeight: 600 }}>{formatPaiseINR(bill.grand_total_paise)}</td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              )}
              {purchasesNextCursor && (
                <div style={{ marginTop: 10 }}>
                  <button
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    onClick={async () => {
                      const more = await api.listPurchases({ limit: 100, cursor: purchasesNextCursor });
                      setPurchases((prev) => [...prev, ...(more.purchases || [])]);
                      setPurchasesNextCursor(more.next_cursor);
                    }}
                  >
                    Load More Purchase Bills
                  </button>
                </div>
              )}
      </div>

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap", marginBottom: 8 }}>
          <div>
            <h3 style={{ margin: 0 }}>Inter-Branch Stock Transfers ({transfers.length})</h3>
            <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
              Move stock from {activeBranch?.name || "Current Branch"} to another branch with in-transit tracking and WAC preservation.
            </div>
          </div>
        </div>

        {branches.length < 2 ? (
          <div style={{ fontSize: 12, color: "var(--brand-muted)", padding: "8px 0" }}>
            Create a second branch in Admin → Branches to dispatch and receive inter-branch stock transfers.
          </div>
        ) : (
          <form
            onSubmit={async (e) => {
              e.preventDefault();
              if (!trToBranchId) {
                setMsg("Select a destination branch.");
                return;
              }
              const parsedLines = trLines
                .filter((ln) => ln.item_id && Number(ln.qty) > 0)
                .map((ln) => ({
                  item_id: ln.item_id,
                  qty_milli: Math.round(Number(ln.qty) * 1000)
                }));
              if (parsedLines.length === 0) {
                setMsg("Select at least one SKU and positive quantity to transfer.");
                return;
              }
              setTrBusy(true);
              try {
                const created = await api.createTransfer(
                  {
                    from_branch_id: activeBranchId || undefined,
                    to_branch_id: trToBranchId,
                    notes: trNotes.trim() || undefined,
                    lines: parsedLines
                  },
                  generateIdempotencyKey("trf")
                );
                setTrNotes("");
                setTrLines([{ item_id: "", qty: "1" }]);
                setMsg(`Dispatched transfer ${created.doc_number} to ${resolveBranchName(created.to_branch_id, branches)}.`);
                await load();
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "Transfer dispatch failed");
              } finally {
                setTrBusy(false);
              }
            }}
            style={{ display: "grid", gap: 10, marginBottom: 14 }}
          >
            <div className="kh-form-row">
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>From Branch</label>
                <input className="kh-input" value={activeBranch?.name || activeBranchId || "Main Branch"} readOnly />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Destination Branch *</label>
                <select className="kh-select" value={trToBranchId} onChange={(e) => setTrToBranchId(e.target.value)} required>
                  <option value="">Select Destination Branch</option>
                  {branches
                    .filter((b) => b.branch_id !== activeBranchId)
                    .map((b) => (
                      <option key={b.branch_id} value={b.branch_id}>
                        {b.name} ({b.code})
                      </option>
                    ))}
                </select>
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Notes / Chalan Ref (optional)</label>
                <input className="kh-input" placeholder="e.g. Evening replenishment" value={trNotes} onChange={(e) => setTrNotes(e.target.value)} />
              </div>
            </div>

            <div style={{ display: "grid", gap: 8 }}>
              {trLines.map((ln, idx) => {
                const picked = itemById.get(ln.item_id);
                return (
                  <div key={idx} className="kh-form-row" style={{ alignItems: "flex-end" }}>
                    <div>
                      <label style={{ fontSize: 11, fontWeight: 600 }}>SKU #{idx + 1} (Available in {activeBranch?.name || "branch"}) *</label>
                      <select
                        className="kh-select"
                        value={ln.item_id}
                        onChange={(e) =>
                          setTrLines((prev) => prev.map((r, i) => (i === idx ? { ...r, item_id: e.target.value } : r)))
                        }
                        required
                      >
                        <option value="">Select Item</option>
                        {items
                          .filter((it) => it.current_stock_milli > 0)
                          .map((it) => (
                            <option key={it.item_id} value={it.item_id}>
                              {it.name} ({it.sku}) — Avail: {formatMilliQty(it.current_stock_milli, it.uom)}
                            </option>
                          ))}
                      </select>
                    </div>
                    <div>
                      <label style={{ fontSize: 11, fontWeight: 600 }}>Transfer Qty ({picked?.uom || "unit"}) *</label>
                      <input
                        type="number"
                        step="0.001"
                        min="0.001"
                        className="kh-input"
                        value={ln.qty}
                        onChange={(e) =>
                          setTrLines((prev) => prev.map((r, i) => (i === idx ? { ...r, qty: e.target.value } : r)))
                        }
                        required
                      />
                    </div>
                    {trLines.length > 1 && (
                      <button
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        onClick={() => setTrLines((prev) => prev.filter((_, i) => i !== idx))}
                      >
                        Remove
                      </button>
                    )}
                  </div>
                );
              })}
            </div>

            <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => setTrLines((prev) => [...prev, { item_id: "", qty: "1" }])}
              >
                + Add SKU Line
              </button>
              <button className="kh-btn" type="submit" disabled={trBusy}>
                {trBusy ? "Dispatching..." : "Dispatch Stock Transfer"}
              </button>
            </div>
          </form>
        )}

        {transfers.length > 0 && (
          <table className="kh-table">
            <thead>
              <tr>
                <th>Transfer #</th>
                <th>From → To</th>
                <th>Items &amp; Qty</th>
                <th>Value (WAC)</th>
                <th>Status</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {transfers.map((tr) => {
                const canReceive = tr.status === "IN_TRANSIT" && (tr.to_branch_id === activeBranchId || activeBranchId === "default");
                return (
                  <tr key={tr.transfer_id}>
                    <td>
                      <strong>{tr.doc_number}</strong>
                      <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{tr.created_at.slice(0, 10)}</div>
                    </td>
                    <td style={{ fontSize: 12 }}>
                      {resolveBranchName(tr.from_branch_id, branches)} → <strong>{resolveBranchName(tr.to_branch_id, branches)}</strong>
                      {tr.notes && <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{tr.notes}</div>}
                    </td>
                    <td style={{ fontSize: 12 }}>
                      {(tr.lines || [])
                        .map((ln) => `${ln.name} (${ln.sku}): ${formatMilliQty(ln.qty_milli, ln.uom)}`)
                        .join(" • ")}
                    </td>
                    <td style={{ fontWeight: 600 }}>{formatPaiseINR(tr.total_value_paise)}</td>
                    <td>
                      <span
                        className="kh-badge"
                        style={{
                          background: tr.status === "RECEIVED" ? "#DCFCE7" : tr.status === "CANCELLED" ? "#FEE2E2" : "#FEF3C7",
                          color: tr.status === "RECEIVED" ? "#166534" : tr.status === "CANCELLED" ? "#991B1B" : "#92400E"
                        }}
                      >
                        {tr.status}
                      </span>
                    </td>
                    <td>
                      {tr.status === "IN_TRANSIT" ? (
                        <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                          {canReceive && (
                            <button
                              type="button"
                              className="kh-btn"
                              style={{ padding: "5px 10px", fontSize: 12 }}
                              onClick={async () => {
                                try {
                                  const rec = await api.receiveTransfer(tr.transfer_id, generateIdempotencyKey("trf_rec"));
                                  setMsg(`Received transfer ${rec.doc_number} at ${resolveBranchName(rec.to_branch_id, branches)}.`);
                                  await load();
                                } catch (err) {
                                  setMsg(err instanceof Error ? err.message : "Receive failed");
                                }
                              }}
                            >
                              Receive Stock
                            </button>
                          )}
                          <button
                            type="button"
                            className="kh-btn kh-btn-secondary"
                            style={{ padding: "5px 10px", fontSize: 12 }}
                            onClick={async () => {
                              try {
                                const can = await api.cancelTransfer(tr.transfer_id, "Cancelled from inventory", generateIdempotencyKey("trf_can"));
                                setMsg(`Cancelled ${can.doc_number}; stock restored to source branch.`);
                                await load();
                              } catch (err) {
                                setMsg(err instanceof Error ? err.message : "Cancel failed");
                              }
                            }}
                          >
                            Cancel
                          </button>
                        </div>
                      ) : (
                        <span style={{ fontSize: 11, color: "var(--brand-muted)" }}>Completed</span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>

      {editing && (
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
            onSubmit={handleSaveEdit}
            className="kh-card"
            style={{ width: "100%", maxWidth: 520, padding: 20, boxShadow: "0 20px 40px rgba(0,0,0,0.2)" }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <h3 style={{ margin: 0 }}>Modify Item — {editing.sku}</h3>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setEditing(null)}>
                ×
              </button>
            </div>

            <div className="kh-form-2" style={{ gap: 10 }}>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Item Name *</label>
                <input className="kh-input" value={editName} onChange={(e) => setEditName(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Barcode</label>
                <input className="kh-input" value={editBarcode} onChange={(e) => setEditBarcode(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Category</label>
                <input className="kh-input" value={editCategory} onChange={(e) => setEditCategory(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Stock Type / Unit (UOM)</label>
                <select className="kh-select" value={editUom} onChange={(e) => setEditUom(e.target.value)}>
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
              {editUom === "custom" && (
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Custom UOM *</label>
                  <input className="kh-input" value={editCustomUom} onChange={(e) => setEditCustomUom(e.target.value)} required />
                </div>
              )}
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Sale Price (INR)</label>
                <input type="number" step="0.01" className="kh-input" value={editPriceRs} onChange={(e) => setEditPriceRs(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>WAC Cost (INR)</label>
                <input type="number" step="0.01" className="kh-input" value={editCostRs} onChange={(e) => setEditCostRs(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Low Stock Alert Level ({editUomLabel})</label>
                <input type="number" step="0.001" className="kh-input" value={editReorderQty} onChange={(e) => setEditReorderQty(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>HSN Code</label>
                <input className="kh-input" value={editHsn} onChange={(e) => setEditHsn(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>GST Slab</label>
                <select className="kh-select" value={editGstBps} onChange={(e) => setEditGstBps(e.target.value)}>
                  <option value="0">0% GST</option>
                  <option value="500">5% GST</option>
                  <option value="1200">12% GST</option>
                  <option value="1800">18% GST</option>
                  <option value="2800">28% GST</option>
                </select>
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Cess (bps)</label>
                <input type="number" min="0" step="100" className="kh-input" value={editCessBps} onChange={(e) => setEditCessBps(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Tax Category</label>
                <select className="kh-select" value={editTaxCat} onChange={(e) => setEditTaxCat(e.target.value)}>
                  <option value="TAXABLE">TAXABLE</option>
                  <option value="EXEMPT">EXEMPT</option>
                  <option value="NIL_RATED">NIL_RATED</option>
                  <option value="NON_GST">NON_GST</option>
                </select>
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Offer Label</label>
                <input className="kh-input" placeholder="e.g. Weekend 10% Off" value={editOfferLabel} onChange={(e) => setEditOfferLabel(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Offer Discount %</label>
                <input type="number" step="0.5" min="0" max="100" className="kh-input" value={editOfferDiscountPct} onChange={(e) => setEditOfferDiscountPct(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Flat Offer Discount (INR)</label>
                <input type="number" step="1" min="0" className="kh-input" value={editOfferFlatRs} onChange={(e) => setEditOfferFlatRs(e.target.value)} />
              </div>
              <div style={{ gridColumn: "1 / -1" }}>
                <ImageUploadField
                  label="Item Image"
                  value={editImageUrl}
                  onChange={setEditImageUrl}
                  onUpload={(blob) => api.uploadMedia(blob, "items")}
                />
              </div>
              <div style={{ display: "flex", gap: 14, alignItems: "center", gridColumn: "1 / -1", fontSize: 12 }}>
                <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  <input type="checkbox" checked={editTaxInc} onChange={(e) => setEditTaxInc(e.target.checked)} />
                  Tax-Inclusive Price
                </label>
                <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  <input type="checkbox" checked={editActive} onChange={(e) => setEditActive(e.target.checked)} />
                  Active SKU
                </label>
              </div>
            </div>

            <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 14 }}>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setEditing(null)}>
                Cancel
              </button>
              <button type="submit" className="kh-btn" disabled={editBusy}>
                {editBusy ? "Saving..." : "Save Changes"}
              </button>
            </div>
          </form>
        </div>
      )}

      {viewingItem && (
        <div
          onClick={() => setViewingItem(null)}
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.58)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 60
          }}
        >
          <div
            className="kh-card"
            onClick={(e) => e.stopPropagation()}
            style={{ width: "100%", maxWidth: 680, maxHeight: "90vh", overflow: "auto", padding: 20, boxShadow: "0 20px 44px rgba(0,0,0,0.28)" }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 12, marginBottom: 12 }}>
              <div>
                <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                  <h3 style={{ margin: 0 }}>{viewingItem.name}</h3>
                  <span className="kh-badge">{viewingItem.sku}</span>
                  <span className="kh-badge">{viewingItem.active === false ? "INACTIVE" : "ACTIVE"}</span>
                  {formatItemOfferLabel(viewingItem) && (
                    <span className="kh-badge" style={{ background: "#FEF3C7", color: "#92400E" }}>
                      {formatItemOfferLabel(viewingItem)}
                    </span>
                  )}
                </div>
                <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 4 }}>
                  {viewingItem.category || "General"} • HSN {viewingItem.hsn_code || "-"}
                  {viewingItem.barcode ? ` • EAN ${viewingItem.barcode}` : ""}
                </div>
              </div>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setViewingItem(null)} aria-label="Close">
                ×
              </button>
            </div>

            <div
              style={{
                width: "100%",
                minHeight: 220,
                maxHeight: "55vh",
                borderRadius: 10,
                border: "1px solid var(--brand-border)",
                background: "#F8FAFC",
                display: "grid",
                placeItems: "center",
                overflow: "hidden",
                marginBottom: 14,
                padding: 8
              }}
            >
              {sanitizeMediaUrl(viewingItem.image_url) ? (
                <img
                  src={sanitizeMediaUrl(viewingItem.image_url)}
                  alt={viewingItem.name}
                  style={{ maxWidth: "100%", maxHeight: "52vh", width: "auto", height: "auto", objectFit: "contain", borderRadius: 6 }}
                />
              ) : (
                <div style={{ textAlign: "center", color: "var(--brand-muted)", padding: 24 }}>
                  <div style={{ fontSize: 38, marginBottom: 6 }}>📦</div>
                  <div style={{ fontSize: 13 }}>No item image uploaded yet. Use Edit to upload a photo.</div>
                </div>
              )}
            </div>

            <div className="kh-grid" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))", gap: 10, marginBottom: 14 }}>
              <div style={{ padding: 10, borderRadius: 8, background: "#F8FAFC", border: "1px solid var(--brand-border)" }}>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Sale Price</div>
                <div style={{ fontWeight: 700, fontSize: 15 }}>{formatPaiseINR(viewingItem.selling_price_paise)}</div>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{viewingItem.tax_inclusive ? "Tax-inclusive" : "Tax-exclusive"}</div>
              </div>
              <div style={{ padding: 10, borderRadius: 8, background: "#F8FAFC", border: "1px solid var(--brand-border)" }}>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>WAC Cost</div>
                <div style={{ fontWeight: 700, fontSize: 15 }}>{formatPaiseINR(viewingItem.wac_cost_paise)}</div>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Unit: {viewingItem.uom || "pcs"}</div>
              </div>
              <div style={{ padding: 10, borderRadius: 8, background: "#F8FAFC", border: "1px solid var(--brand-border)" }}>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Available Stock</div>
                <div style={{ fontWeight: 700, fontSize: 15 }}>{formatMilliQty(viewingItem.current_stock_milli, viewingItem.uom)}</div>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                  Alert at {formatMilliQty(viewingItem.reorder_level_milli, viewingItem.uom)}
                </div>
              </div>
              <div style={{ padding: 10, borderRadius: 8, background: "#F8FAFC", border: "1px solid var(--brand-border)" }}>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>GST &amp; Tax</div>
                <div style={{ fontWeight: 700, fontSize: 15 }}>
                  {(viewingItem.gst_rate_bps / 100).toFixed(0)}% GST
                  {(viewingItem.cess_bps ?? 0) > 0 ? ` + ${((viewingItem.cess_bps ?? 0) / 100).toFixed(0)}% cess` : ""}
                </div>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{viewingItem.tax_category || "TAXABLE"}</div>
              </div>
            </div>

            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
              <div>
                {viewingItem.image_url && /^(\/(?!\/|\\)|https?:\/\/)/i.test(viewingItem.image_url.trim()) && (
                  <a
                    href={viewingItem.image_url.trim()}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="kh-btn kh-btn-secondary"
                    style={{ textDecoration: "none" }}
                  >
                    Open Original Image ↗
                  </a>
                )}
              </div>
              <div style={{ display: "flex", gap: 8 }}>
                <button
                  type="button"
                  className="kh-btn kh-btn-secondary"
                  onClick={() => {
                    const target = viewingItem;
                    setViewingItem(null);
                    openEditModal(target);
                  }}
                >
                  Edit SKU
                </button>
                <button type="button" className="kh-btn" onClick={() => setViewingItem(null)}>
                  Close
                </button>
              </div>
            </div>
          </div>
        </div>
      )}

      {movementModalItem && (
        <div
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.45)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 55
          }}
        >
          <div
            className="kh-card"
            style={{ width: "100%", maxWidth: 760, maxHeight: "82vh", overflow: "auto", padding: 20, boxShadow: "0 20px 40px rgba(0,0,0,0.2)" }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <h3 style={{ margin: 0 }}>
                Stock Movement History — {movementModalItem === "ALL" ? "All Items (Branch)" : `${movementModalItem.name} (${movementModalItem.sku})`}
              </h3>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setMovementModalItem(null)}>
                ×
              </button>
            </div>
            {movementsLoading ? (
              <div style={{ fontSize: 13, color: "var(--brand-muted)" }}>Loading movements...</div>
            ) : movements.length === 0 ? (
              <div style={{ fontSize: 13, color: "var(--brand-muted)" }}>No stock movements recorded yet.</div>
            ) : (
              <table className="kh-table">
                <thead>
                  <tr>
                    <th>Time</th>
                    {movementModalItem === "ALL" && <th>Item</th>}
                    <th>Type</th>
                    <th>Delta</th>
                    <th>Balance After</th>
                    <th>Unit Cost</th>
                    <th>Reason / Txn</th>
                  </tr>
                </thead>
                <tbody>
                  {movements.map((m) => {
                    const it = itemById.get(m.item_id);
                    return (
                      <tr key={m.movement_id}>
                        <td style={{ fontSize: 11 }}>{m.created_at.slice(0, 19).replace("T", " ")}</td>
                        {movementModalItem === "ALL" && <td>{it ? it.name : m.item_id}</td>}
                        <td><span className="kh-badge">{m.type}</span></td>
                        <td style={{ fontWeight: 600, color: m.qty_delta_milli >= 0 ? "#15803D" : "#B91C1C" }}>
                          {m.qty_delta_milli >= 0 ? "+" : ""}
                          {formatMilliQty(m.qty_delta_milli, it?.uom || "unit")}
                        </td>
                        <td>{formatMilliQty(m.balance_after_milli, it?.uom || "unit")}</td>
                        <td>{formatPaiseINR(m.unit_cost_paise)}</td>
                        <td style={{ fontSize: 11 }}>{m.reason_code || m.txn_id}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </div>
        </div>
      )}
    </ErpAppShell>
  );
}
