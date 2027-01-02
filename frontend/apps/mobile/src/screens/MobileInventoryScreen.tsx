import React, { useState } from "react";
import { Image, Modal, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import {
  formatItemOfferLabel,
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  resolveBranchName,
  sanitizeMediaUrl,
  type Branch,
  type InventoryItem,
  type StockTransfer,
  type TenantBranding
} from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";
import { MobileImagePickerField } from "../components/MobileImagePickerField";
import { BarcodeScanModal } from "../components/BarcodeScanModal";

export function MobileInventoryScreen({
  api,
  branding,
  items,
  branches,
  onSynced
}: {
  api: ErpApiClient;
  branding: TenantBranding;
  items: InventoryItem[];
  branches: Branch[];
  onSynced: () => Promise<void>;
}) {
  const theme = buildThemeTokens(branding);
  const [showAdd, setShowAdd] = useState(false);
  const [sku, setSku] = useState("");
  const [barcode, setBarcode] = useState("");
  const [name, setName] = useState("");
  const [uom, setUom] = useState("pcs");
  const [priceRs, setPriceRs] = useState("100");
  const [costRs, setCostRs] = useState("70");
  const [openingQty, setOpeningQty] = useState("20");
  const [gstBps, setGstBps] = useState("500");
  const [offerLabel, setOfferLabel] = useState("");
  const [offerPct, setOfferPct] = useState("0");
  const [imageUrl, setImageUrl] = useState("");
  const [editing, setEditing] = useState<InventoryItem | null>(null);
  const [editName, setEditName] = useState("");
  const [editBarcode, setEditBarcode] = useState("");
  const [editCategory, setEditCategory] = useState("");
  const [editUom, setEditUom] = useState("pcs");
  const [editHsn, setEditHsn] = useState("");
  const [editPriceRs, setEditPriceRs] = useState("0");
  const [editCostRs, setEditCostRs] = useState("0");
  const [editReorderQty, setEditReorderQty] = useState("5");
  const [editGstBps, setEditGstBps] = useState("500");
  const [editOfferLabel, setEditOfferLabel] = useState("");
  const [editOfferPct, setEditOfferPct] = useState("0");
  const [editOfferFlatRs, setEditOfferFlatRs] = useState("0");
  const [editImageUrl, setEditImageUrl] = useState("");
  const [editActive, setEditActive] = useState(true);
  const [search, setSearch] = useState("");
  const [scanTarget, setScanTarget] = useState<"search" | "add_barcode" | null>(null);
  const [lowStockOnly, setLowStockOnly] = useState(false);
  const [transferModalOpen, setTransferModalOpen] = useState(false);
  const [transfers, setTransfers] = useState<StockTransfer[]>([]);
  const [trToBranchId, setTrToBranchId] = useState("");
  const [trItemId, setTrItemId] = useState("");
  const [trQty, setTrQty] = useState("1");
  const [trNotes, setTrNotes] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");

  async function openTransfersModal() {
    setTransferModalOpen(true);
    const activeBr = items.find((it) => it.branch_id)?.branch_id;
    const sibling = branches.find((b) => b.branch_id !== activeBr);
    if (!trToBranchId && sibling) setTrToBranchId(sibling.branch_id);
    if (!trItemId) {
      const firstStock = items.find((it) => it.current_stock_milli > 0);
      if (firstStock) setTrItemId(firstStock.item_id);
    }
    try {
      const res = await api.listTransfers({ all_branches: true, limit: 25 });
      setTransfers(res.transfers || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to load transfers");
    }
  }

  async function handleDispatchTransfer() {
    const qtyMilli = Math.round(Number(trQty || 0) * 1000);
    if (!trToBranchId || !trItemId || qtyMilli <= 0) {
      setMsg("Select destination branch, SKU, and positive qty.");
      return;
    }
    setBusy(true);
    try {
      const created = await api.createTransfer(
        {
          to_branch_id: trToBranchId,
          notes: trNotes.trim() || undefined,
          lines: [{ item_id: trItemId, qty_milli: qtyMilli }]
        },
        generateIdempotencyKey("mtrf")
      );
      setTrNotes("");
      setMsg(`Dispatched ${created.doc_number}.`);
      const res = await api.listTransfers({ all_branches: true, limit: 25 });
      setTransfers(res.transfers || []);
      await onSynced();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Transfer failed");
    } finally {
      setBusy(false);
    }
  }

  function openEditModal(it: InventoryItem) {
    setEditing(it);
    setEditName(it.name);
    setEditBarcode(it.barcode || "");
    setEditCategory(it.category || "General");
    setEditUom(it.uom || "pcs");
    setEditHsn(it.hsn_code || "1006");
    setEditPriceRs(String((it.selling_price_paise || 0) / 100));
    setEditCostRs(String((it.wac_cost_paise || 0) / 100));
    setEditReorderQty(String((it.reorder_level_milli || 0) / 1000));
    setEditGstBps(String(it.gst_rate_bps ?? 500));
    setEditOfferLabel(it.offer_label || "");
    setEditOfferPct(String((it.offer_discount_bps || 0) / 100));
    setEditOfferFlatRs(String((it.offer_discount_paise || 0) / 100));
    setEditImageUrl(it.image_url || "");
    setEditActive(it.active ?? true);
  }

  async function handleSaveEdit() {
    if (!editing || !editName.trim()) {
      setMsg("Item Name is required.");
      return;
    }
    setBusy(true);
    setMsg("");
    try {
      const updated = await api.updateItem(
        editing.item_id,
        {
          name: editName.trim(),
          barcode: editBarcode.trim() || undefined,
          category: editCategory.trim() || "General",
          uom: editUom.trim() || "pcs",
          hsn_code: editHsn.trim() || "1006",
          gst_rate_bps: Number(editGstBps || 0),
          selling_price_paise: Math.round(Math.max(0, Number(editPriceRs || 0)) * 100),
          wac_cost_paise: Math.round(Math.max(0, Number(editCostRs || 0)) * 100),
          reorder_level_milli: Math.round(Math.max(0, Number(editReorderQty || 0)) * 1000),
          offer_label: editOfferLabel.trim(),
          offer_discount_bps: Math.round(Math.max(0, Number(editOfferPct || 0)) * 100),
          offer_discount_paise: Math.round(Math.max(0, Number(editOfferFlatRs || 0)) * 100),
          image_url: editImageUrl.trim(),
          active: editActive
        },
        generateIdempotencyKey("medtitm")
      );
      setEditing(null);
      setMsg(`Updated "${updated.name}" (${updated.sku}).`);
      await onSynced();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to update SKU");
    } finally {
      setBusy(false);
    }
  }

  async function handleCreateItem() {
    if (!sku.trim() || !name.trim()) {
      setMsg("SKU and Item Name are required.");
      return;
    }
    setBusy(true);
    setMsg("");
    try {
      const created = await api.createItem(
        {
          sku: sku.trim(),
          barcode: barcode.trim() || undefined,
          name: name.trim(),
          category: "General",
          uom: uom.trim() || "pcs",
          hsn_code: "1006",
          tax_category: Number(gstBps) === 0 ? "EXEMPT" : "TAXABLE",
          gst_rate_bps: Number(gstBps || 0),
          opening_stock_milli: Math.round(Number(openingQty || 0) * 1000),
          reorder_level_milli: 5000,
          opening_cost_paise: Math.round(Number(costRs || 0) * 100),
          selling_price_paise: Math.round(Number(priceRs || 0) * 100),
          offer_label: offerLabel.trim() || undefined,
          offer_discount_bps: Math.round(Math.max(0, Number(offerPct || 0)) * 100),
          image_url: imageUrl.trim() || undefined,
          tax_inclusive: false
        },
        generateIdempotencyKey("mitm")
      );
      setSku("");
      setBarcode("");
      setName("");
      setOfferLabel("");
      setOfferPct("0");
      setImageUrl("");
      setShowAdd(false);
      setMsg(`Added SKU "${created.name}" (${created.sku}).`);
      await onSynced();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to add SKU");
    } finally {
      setBusy(false);
    }
  }

  async function quickAdjust(it: InventoryItem, deltaMilli: number) {
    setBusy(true);
    setMsg("");
    try {
      await api.adjustStock(
        {
          item_id: it.item_id,
          type: deltaMilli > 0 ? "ADJUSTMENT_POS" : "ADJUSTMENT_NEG",
          qty_delta_milli: deltaMilli,
          reason_code: "MOBILE_COUNT"
        },
        generateIdempotencyKey("madj")
      );
      setMsg(`Updated stock for ${it.name}.`);
      await onSynced();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to adjust stock");
    } finally {
      setBusy(false);
    }
  }

  const filtered = items.filter((it) => {
    if (lowStockOnly && it.current_stock_milli > it.reorder_level_milli) return false;
    const q = search.trim().toLowerCase();
    return !q || it.name.toLowerCase().includes(q) || it.sku.toLowerCase().includes(q);
  });

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 14 }}>
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
        <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>Inventory ({items.length})</Text>
        <View style={{ flexDirection: "row", gap: 6 }}>
          {branches.length >= 2 && (
            <TouchableOpacity
              onPress={() => void openTransfersModal()}
              style={{ backgroundColor: "#0F172A", paddingHorizontal: 10, paddingVertical: 7, borderRadius: 6 }}
            >
              <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>Transfers</Text>
            </TouchableOpacity>
          )}
          <TouchableOpacity
            onPress={() => setShowAdd((v) => !v)}
            style={{ backgroundColor: theme.primary, paddingHorizontal: 12, paddingVertical: 7, borderRadius: 6 }}
          >
            <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>{showAdd ? "Close Form" : "+ Add SKU"}</Text>
          </TouchableOpacity>
        </View>
      </View>

      {msg ? (
        <View style={{ backgroundColor: "#F0FDF4", borderWidth: 1, borderColor: "#BBF7D0", padding: 10, borderRadius: 8, marginBottom: 12 }}>
          <Text style={{ color: "#166534", fontSize: 12, fontWeight: "600" }}>{msg}</Text>
        </View>
      ) : null}

      {showAdd && (
        <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, gap: 8, marginBottom: 12, borderWidth: 1, borderColor: "#CBD5E1" }}>
          <Text style={{ fontWeight: "700", fontSize: 14 }}>New Inventory Item</Text>
          <View style={{ flexDirection: "row", gap: 6, alignItems: "center" }}>
            <TextInput
              value={sku}
              onChangeText={setSku}
              placeholder="SKU * (e.g. SUGAR-1KG)"
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <TouchableOpacity
              onPress={() => {
                const slug = (name.trim() || "SKU").toUpperCase().replace(/[^A-Z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 12);
                setSku(`${slug || "ITM"}-${String(Date.now()).slice(-4)}`);
              }}
              style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 9, borderRadius: 6 }}
            >
              <Text style={{ fontSize: 11, fontWeight: "700", color: "#1E293B" }}>Auto SKU</Text>
            </TouchableOpacity>
          </View>
          <TextInput
            value={name}
            onChangeText={setName}
            placeholder="Item Name *"
            style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
          />
          <View style={{ flexDirection: "row", gap: 6, alignItems: "center" }}>
            <TextInput
              value={barcode}
              onChangeText={setBarcode}
              placeholder="Barcode / EAN (optional)"
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <TouchableOpacity
              onPress={() => setScanTarget("add_barcode")}
              style={{ backgroundColor: "#0F766E", paddingHorizontal: 10, paddingVertical: 9, borderRadius: 6 }}
            >
              <Text style={{ fontSize: 11, fontWeight: "700", color: "#FFF" }}>📷 Scan</Text>
            </TouchableOpacity>
          </View>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <TextInput
              value={uom}
              onChangeText={setUom}
              placeholder="UOM (pcs/kg)"
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <TextInput
              value={openingQty}
              onChangeText={setOpeningQty}
              keyboardType="numeric"
              placeholder="Opening Qty"
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
          </View>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <TextInput
              value={priceRs}
              onChangeText={setPriceRs}
              keyboardType="numeric"
              placeholder="Sale Price (INR)"
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <TextInput
              value={costRs}
              onChangeText={setCostRs}
              keyboardType="numeric"
              placeholder="Cost (INR)"
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <View style={{ flex: 1 }}>
              <TextInput
                value={gstBps}
                onChangeText={setGstBps}
                keyboardType="numeric"
                placeholder="GST bps"
                style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
            </View>
          </View>
          <View style={{ flexDirection: "row", gap: 6 }}>
            {[
              { label: "0% GST", val: "0" },
              { label: "5%", val: "500" },
              { label: "12%", val: "1200" },
              { label: "18%", val: "1800" },
              { label: "28%", val: "2800" }
            ].map((s) => (
              <TouchableOpacity
                key={s.val}
                onPress={() => setGstBps(s.val)}
                style={{ flex: 1, paddingVertical: 5, borderRadius: 6, alignItems: "center", backgroundColor: gstBps === s.val ? theme.primary : "#F1F5F9" }}
              >
                <Text style={{ fontSize: 11, fontWeight: "700", color: gstBps === s.val ? "#FFF" : "#334155" }}>{s.label}</Text>
              </TouchableOpacity>
            ))}
          </View>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <TextInput
              value={offerLabel}
              onChangeText={setOfferLabel}
              placeholder="Offer Label (optional)"
              style={{ flex: 2, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <TextInput
              value={offerPct}
              onChangeText={setOfferPct}
              keyboardType="numeric"
              placeholder="Offer %"
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
          </View>
          <MobileImagePickerField
            label="Item Image (optional — uploaded to CDN)"
            value={imageUrl}
            onChange={setImageUrl}
            onUpload={(blob) => api.uploadMedia(blob, "items")}
          />
          <TouchableOpacity
            disabled={busy}
            onPress={() => void handleCreateItem()}
            style={{ backgroundColor: theme.primary, padding: 11, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Saving..." : "Create Item"}</Text>
          </TouchableOpacity>
        </View>
      )}

      <View style={{ flexDirection: "row", gap: 8, marginBottom: 10 }}>
        <TextInput
          value={search}
          onChangeText={setSearch}
          placeholder="Search SKU or item name..."
          style={{ flex: 1, backgroundColor: "#FFF", padding: 10, borderRadius: 8, borderWidth: 1, borderColor: "#E2E8F0" }}
        />
        <TouchableOpacity
          onPress={() => setScanTarget("search")}
          style={{ paddingHorizontal: 10, justifyContent: "center", borderRadius: 8, backgroundColor: "#0F766E" }}
        >
          <Text style={{ fontSize: 11, fontWeight: "700", color: "#FFF" }}>📷</Text>
        </TouchableOpacity>
        <TouchableOpacity
          onPress={() => setLowStockOnly((v) => !v)}
          style={{ paddingHorizontal: 10, justifyContent: "center", borderRadius: 8, backgroundColor: lowStockOnly ? "#D97706" : "#E2E8F0" }}
        >
          <Text style={{ fontSize: 11, fontWeight: "700", color: lowStockOnly ? "#FFF" : "#1E293B" }}>Low Stock</Text>
        </TouchableOpacity>
      </View>

      <BarcodeScanModal
        visible={scanTarget !== null}
        onClose={() => setScanTarget(null)}
        onScanned={(code) => {
          if (scanTarget === "add_barcode") setBarcode(code);
          else setSearch(code);
        }}
      />

      <View style={{ gap: 8, paddingBottom: 24 }}>
        {filtered.map((it) => {
          const offer = formatItemOfferLabel(it);
          return (
            <View
              key={it.item_id}
              style={{
                backgroundColor: "#FFF",
                padding: 12,
                borderRadius: 8,
                flexDirection: "row",
                justifyContent: "space-between",
                alignItems: "center"
              }}
            >
              <View style={{ flex: 1, flexDirection: "row", alignItems: "center", gap: 8, paddingRight: 8 }}>
                {sanitizeMediaUrl(it.image_url) ? (
                  <Image
                    source={{ uri: sanitizeMediaUrl(it.image_url) }}
                    style={{ width: 40, height: 40, borderRadius: 6, backgroundColor: "#F1F5F9" }}
                    resizeMode="cover"
                  />
                ) : null}
                <View style={{ flex: 1 }}>
                  <Text style={{ fontWeight: "700", color: theme.textPrimary }}>{it.name}</Text>
                  <Text style={{ fontSize: 12, color: "#64748B" }}>
                    {it.sku} • {resolveBranchName(it.branch_id, branches)} • {formatPaiseINR(it.selling_price_paise)}
                  </Text>
                  <Text style={{ fontSize: 12, fontWeight: "600", color: it.current_stock_milli <= it.reorder_level_milli ? "#D97706" : "#15803D" }}>
                    Stock: {formatMilliQty(it.current_stock_milli, it.uom)}
                  </Text>
                  {offer ? <Text style={{ fontSize: 11, color: "#B45309" }}>{offer}</Text> : null}
                </View>
              </View>
              <View style={{ flexDirection: "row", gap: 5 }}>
                <TouchableOpacity
                  disabled={busy}
                  onPress={() => openEditModal(it)}
                  style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 8, paddingVertical: 6, borderRadius: 6 }}
                >
                  <Text style={{ color: "#1E293B", fontWeight: "700", fontSize: 12 }}>Edit</Text>
                </TouchableOpacity>
                <TouchableOpacity
                  disabled={busy}
                  onPress={() => void quickAdjust(it, -1000)}
                  style={{ backgroundColor: "#FEE2E2", paddingHorizontal: 8, paddingVertical: 6, borderRadius: 6 }}
                >
                  <Text style={{ color: "#991B1B", fontWeight: "700", fontSize: 12 }}>-1</Text>
                </TouchableOpacity>
                <TouchableOpacity
                  disabled={busy}
                  onPress={() => void quickAdjust(it, 1000)}
                  style={{ backgroundColor: "#DCFCE7", paddingHorizontal: 8, paddingVertical: 6, borderRadius: 6 }}
                >
                  <Text style={{ color: "#166534", fontWeight: "700", fontSize: 12 }}>+1</Text>
                </TouchableOpacity>
                <TouchableOpacity
                  disabled={busy}
                  onPress={() => void quickAdjust(it, 10000)}
                  style={{ backgroundColor: "#DBEAFE", paddingHorizontal: 8, paddingVertical: 6, borderRadius: 6 }}
                >
                  <Text style={{ color: "#1D4ED8", fontWeight: "700", fontSize: 12 }}>+10</Text>
                </TouchableOpacity>
              </View>
            </View>
          );
        })}
      </View>

      <Modal visible={Boolean(editing)} animationType="slide" transparent>
        <View style={{ flex: 1, backgroundColor: "rgba(15,23,42,0.5)", justifyContent: "center", padding: 16 }}>
          <ScrollView style={{ backgroundColor: "#FFF", borderRadius: 12, padding: 16, maxHeight: "88%" }}>
            <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <Text style={{ fontSize: 16, fontWeight: "700" }}>Edit Item — {editing?.sku}</Text>
              <TouchableOpacity onPress={() => setEditing(null)}>
                <Text style={{ fontWeight: "700", color: "#475569" }}>Close</Text>
              </TouchableOpacity>
            </View>
            <View style={{ gap: 8, paddingBottom: 20 }}>
              <TextInput
                value={editName}
                onChangeText={setEditName}
                placeholder="Item Name *"
                style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
              <View style={{ flexDirection: "row", gap: 8 }}>
                <TextInput
                  value={editBarcode}
                  onChangeText={setEditBarcode}
                  placeholder="Barcode / EAN"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TextInput
                  value={editCategory}
                  onChangeText={setEditCategory}
                  placeholder="Category"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
              </View>
              <View style={{ flexDirection: "row", gap: 8 }}>
                <TextInput
                  value={editUom}
                  onChangeText={setEditUom}
                  placeholder="UOM (pcs/kg)"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TextInput
                  value={editHsn}
                  onChangeText={setEditHsn}
                  placeholder="HSN Code"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TextInput
                  value={editGstBps}
                  onChangeText={setEditGstBps}
                  keyboardType="numeric"
                  placeholder="GST bps"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
              </View>
              <View style={{ flexDirection: "row", gap: 8 }}>
                <TextInput
                  value={editPriceRs}
                  onChangeText={setEditPriceRs}
                  keyboardType="numeric"
                  placeholder="Sale INR"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TextInput
                  value={editCostRs}
                  onChangeText={setEditCostRs}
                  keyboardType="numeric"
                  placeholder="WAC INR"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TextInput
                  value={editReorderQty}
                  onChangeText={setEditReorderQty}
                  keyboardType="numeric"
                  placeholder="Reorder"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
              </View>
              <View style={{ flexDirection: "row", gap: 8 }}>
                <TextInput
                  value={editOfferLabel}
                  onChangeText={setEditOfferLabel}
                  placeholder="Offer Label"
                  style={{ flex: 2, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TextInput
                  value={editOfferPct}
                  onChangeText={setEditOfferPct}
                  keyboardType="numeric"
                  placeholder="Offer %"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TextInput
                  value={editOfferFlatRs}
                  onChangeText={setEditOfferFlatRs}
                  keyboardType="numeric"
                  placeholder="Flat INR"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
              </View>
              <MobileImagePickerField
                label="Item Image"
                value={editImageUrl}
                onChange={setEditImageUrl}
                onUpload={(blob) => api.uploadMedia(blob, "items")}
              />
              <TouchableOpacity
                onPress={() => setEditActive((v) => !v)}
                style={{ backgroundColor: editActive ? "#DCFCE7" : "#FEE2E2", padding: 9, borderRadius: 6, alignItems: "center" }}
              >
                <Text style={{ fontWeight: "700", fontSize: 12, color: editActive ? "#166534" : "#991B1B" }}>
                  Status: {editActive ? "ACTIVE SKU (tap to deactivate)" : "INACTIVE SKU (tap to activate)"}
                </Text>
              </TouchableOpacity>
              <TouchableOpacity
                disabled={busy}
                onPress={() => void handleSaveEdit()}
                style={{ backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center" }}
              >
                <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Saving..." : "Save Item Changes"}</Text>
              </TouchableOpacity>
            </View>
          </ScrollView>
        </View>
      </Modal>

      <Modal visible={transferModalOpen} animationType="slide" onRequestClose={() => setTransferModalOpen(false)}>
        <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
          <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
            <Text style={{ fontSize: 17, fontWeight: "700", color: theme.textPrimary }}>Inter-Branch Transfers</Text>
            <TouchableOpacity onPress={() => setTransferModalOpen(false)} style={{ padding: 6 }}>
              <Text style={{ fontWeight: "700", color: theme.primary }}>Close</Text>
            </TouchableOpacity>
          </View>

          <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, borderWidth: 1, borderColor: "#CBD5E1", gap: 8, marginBottom: 14 }}>
            <Text style={{ fontWeight: "700", fontSize: 13 }}>Dispatch Stock</Text>
            <ScrollView horizontal showsHorizontalScrollIndicator={false}>
              <View style={{ flexDirection: "row", gap: 6 }}>
                {branches.map((b) => (
                  <TouchableOpacity
                    key={b.branch_id}
                    onPress={() => setTrToBranchId(b.branch_id)}
                    style={{
                      paddingHorizontal: 10,
                      paddingVertical: 6,
                      borderRadius: 6,
                      backgroundColor: trToBranchId === b.branch_id ? theme.primary : "#F1F5F9"
                    }}
                  >
                    <Text style={{ fontSize: 11, fontWeight: "700", color: trToBranchId === b.branch_id ? "#FFF" : "#334155" }}>
                      To: {b.name}
                    </Text>
                  </TouchableOpacity>
                ))}
              </View>
            </ScrollView>
            <ScrollView horizontal showsHorizontalScrollIndicator={false}>
              <View style={{ flexDirection: "row", gap: 6 }}>
                {items
                  .filter((it) => it.current_stock_milli > 0)
                  .slice(0, 20)
                  .map((it) => (
                    <TouchableOpacity
                      key={it.item_id}
                      onPress={() => setTrItemId(it.item_id)}
                      style={{
                        paddingHorizontal: 10,
                        paddingVertical: 6,
                        borderRadius: 6,
                        backgroundColor: trItemId === it.item_id ? "#0F172A" : "#F1F5F9"
                      }}
                    >
                      <Text style={{ fontSize: 11, fontWeight: "700", color: trItemId === it.item_id ? "#FFF" : "#334155" }}>
                        {it.name} ({formatMilliQty(it.current_stock_milli, it.uom)})
                      </Text>
                    </TouchableOpacity>
                  ))}
              </View>
            </ScrollView>
            <View style={{ flexDirection: "row", gap: 8 }}>
              <TextInput
                value={trQty}
                onChangeText={setTrQty}
                keyboardType="numeric"
                placeholder="Qty"
                style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
              <TextInput
                value={trNotes}
                onChangeText={setTrNotes}
                placeholder="Notes (optional)"
                style={{ flex: 2, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
            </View>
            <TouchableOpacity
              disabled={busy}
              onPress={() => void handleDispatchTransfer()}
              style={{ backgroundColor: theme.primary, padding: 11, borderRadius: 8, alignItems: "center" }}
            >
              <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Dispatching..." : "Dispatch Transfer"}</Text>
            </TouchableOpacity>
          </View>

          {transfers.map((tr) => (
            <View
              key={tr.transfer_id}
              style={{ backgroundColor: "#FFF", padding: 10, borderRadius: 8, borderWidth: 1, borderColor: "#E2E8F0", marginBottom: 8, gap: 4 }}
            >
              <View style={{ flexDirection: "row", justifyContent: "space-between" }}>
                <Text style={{ fontWeight: "700", fontSize: 13 }}>{tr.doc_number}</Text>
                <Text style={{ fontWeight: "700", fontSize: 11, color: tr.status === "RECEIVED" ? "#166534" : "#92400E" }}>
                  {tr.status}
                </Text>
              </View>
              <Text style={{ fontSize: 12, color: "#475569" }}>
                {resolveBranchName(tr.from_branch_id, branches)} → {resolveBranchName(tr.to_branch_id, branches)}
              </Text>
              <Text style={{ fontSize: 11, color: "#64748B" }}>
                {(tr.lines || []).map((ln) => `${ln.name}: ${formatMilliQty(ln.qty_milli, ln.uom)}`).join(", ")} • {formatPaiseINR(tr.total_value_paise)}
              </Text>
              {tr.status === "IN_TRANSIT" && (
                <View style={{ flexDirection: "row", gap: 8, marginTop: 4 }}>
                  <TouchableOpacity
                    disabled={busy}
                    onPress={async () => {
                      setBusy(true);
                      try {
                        await api.receiveTransfer(tr.transfer_id, generateIdempotencyKey("mtrf_rec"));
                        const res = await api.listTransfers({ all_branches: true, limit: 25 });
                        setTransfers(res.transfers || []);
                        await onSynced();
                      } catch (err) {
                        setMsg(err instanceof Error ? err.message : "Receive failed");
                      } finally {
                        setBusy(false);
                      }
                    }}
                    style={{ backgroundColor: "#166534", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
                  >
                    <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 11 }}>Receive</Text>
                  </TouchableOpacity>
                  <TouchableOpacity
                    disabled={busy}
                    onPress={async () => {
                      setBusy(true);
                      try {
                        await api.cancelTransfer(tr.transfer_id, "Cancelled on mobile", generateIdempotencyKey("mtrf_can"));
                        const res = await api.listTransfers({ all_branches: true, limit: 25 });
                        setTransfers(res.transfers || []);
                        await onSynced();
                      } catch (err) {
                        setMsg(err instanceof Error ? err.message : "Cancel failed");
                      } finally {
                        setBusy(false);
                      }
                    }}
                    style={{ backgroundColor: "#FEE2E2", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
                  >
                    <Text style={{ color: "#991B1B", fontWeight: "700", fontSize: 11 }}>Cancel</Text>
                  </TouchableOpacity>
                </View>
              )}
            </View>
          ))}
        </ScrollView>
      </Modal>
    </ScrollView>
  );
}
