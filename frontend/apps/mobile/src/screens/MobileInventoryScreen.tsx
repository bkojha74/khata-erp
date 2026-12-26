import React, { useState } from "react";
import { Image, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import {
  formatItemOfferLabel,
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  resolveBranchName,
  type Branch,
  type InventoryItem,
  type TenantBranding
} from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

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
  const [name, setName] = useState("");
  const [uom, setUom] = useState("pcs");
  const [priceRs, setPriceRs] = useState("100");
  const [costRs, setCostRs] = useState("70");
  const [openingQty, setOpeningQty] = useState("20");
  const [gstBps, setGstBps] = useState("500");
  const [offerLabel, setOfferLabel] = useState("");
  const [offerPct, setOfferPct] = useState("0");
  const [imageUrl, setImageUrl] = useState("");
  const [search, setSearch] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");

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
    const q = search.trim().toLowerCase();
    return !q || it.name.toLowerCase().includes(q) || it.sku.toLowerCase().includes(q);
  });

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 14 }}>
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
        <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>Inventory ({items.length})</Text>
        <TouchableOpacity
          onPress={() => setShowAdd((v) => !v)}
          style={{ backgroundColor: theme.primary, paddingHorizontal: 12, paddingVertical: 7, borderRadius: 6 }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>{showAdd ? "Close Form" : "+ Add SKU"}</Text>
        </TouchableOpacity>
      </View>

      {msg ? (
        <View style={{ backgroundColor: "#F0FDF4", borderWidth: 1, borderColor: "#BBF7D0", padding: 10, borderRadius: 8, marginBottom: 12 }}>
          <Text style={{ color: "#166534", fontSize: 12, fontWeight: "600" }}>{msg}</Text>
        </View>
      ) : null}

      {showAdd && (
        <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, gap: 8, marginBottom: 12, borderWidth: 1, borderColor: "#CBD5E1" }}>
          <Text style={{ fontWeight: "700", fontSize: 14 }}>New Inventory Item</Text>
          <TextInput
            value={sku}
            onChangeText={setSku}
            placeholder="SKU * (e.g. SUGAR-1KG)"
            style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
          />
          <TextInput
            value={name}
            onChangeText={setName}
            placeholder="Item Name *"
            style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
          />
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
            <TextInput
              value={gstBps}
              onChangeText={setGstBps}
              keyboardType="numeric"
              placeholder="GST bps (500=5%)"
              style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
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
          <TextInput
            value={imageUrl}
            onChangeText={setImageUrl}
            autoCapitalize="none"
            placeholder="Item Image CDN URL (optional)"
            style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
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

      <TextInput
        value={search}
        onChangeText={setSearch}
        placeholder="Search SKU or item name..."
        style={{ backgroundColor: "#FFF", padding: 10, borderRadius: 8, borderWidth: 1, borderColor: "#E2E8F0", marginBottom: 10 }}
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
                {it.image_url ? (
                  <Image
                    source={{ uri: it.image_url }}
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
              <View style={{ flexDirection: "row", gap: 6 }}>
                <TouchableOpacity
                  disabled={busy}
                  onPress={() => void quickAdjust(it, -1000)}
                  style={{ backgroundColor: "#FEE2E2", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
                >
                  <Text style={{ color: "#991B1B", fontWeight: "700" }}>-1</Text>
                </TouchableOpacity>
                <TouchableOpacity
                  disabled={busy}
                  onPress={() => void quickAdjust(it, 1000)}
                  style={{ backgroundColor: "#DCFCE7", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
                >
                  <Text style={{ color: "#166534", fontWeight: "700" }}>+1</Text>
                </TouchableOpacity>
              </View>
            </View>
          );
        })}
      </View>
    </ScrollView>
  );
}
