import React, { useState } from "react";
import { ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import {
  formatPaiseINR,
  generateIdempotencyKey,
  type InventoryItem,
  type TenantBranding
} from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export interface PosScreenProps {
  branding: TenantBranding;
  items: InventoryItem[];
  onCheckoutSale: (payload: Record<string, unknown>, idempotencyKey: string, offlineRef: string) => Promise<void>;
}

export function PosScreen({ branding, items, onCheckoutSale }: PosScreenProps) {
  const theme = buildThemeTokens(branding);
  const [query, setQuery] = useState("");
  const [cart, setCart] = useState<{ item: InventoryItem; qtyMilli: number }[]>([]);
  const [status, setStatus] = useState("");

  const filtered = items.filter((it) => {
    const q = query.trim().toLowerCase();
    return !q || it.name.toLowerCase().includes(q) || it.sku.toLowerCase().includes(q) || (it.barcode || "").includes(q);
  });

  const totalPaise = cart.reduce((acc, row) => acc + Math.round((row.item.selling_price_paise * row.qtyMilli) / 1000), 0);

  async function submitSale() {
    if (cart.length === 0) return;
    const offlineRef = generateIdempotencyKey("OFFREC");
    const idem = generateIdempotencyKey("mpos");
    await onCheckoutSale(
      {
        txn_id: idem,
        offline_receipt_ref: offlineRef,
        seller_state_code: "27",
        enforce_credit_limit: true,
        lines: cart.map((c) => ({
          item_id: c.item.item_id,
          sku: c.item.sku,
          name: c.item.name,
          hsn_code: c.item.hsn_code || "1006",
          qty_milli: c.qtyMilli,
          unit_price_paise: c.item.selling_price_paise,
          gst_rate_bps: c.item.gst_rate_bps,
          tax_inclusive: c.item.tax_inclusive
        })),
        payments: { cash_paise: totalPaise }
      },
      idem,
      offlineRef
    );
    setCart([]);
    setStatus(`Saved receipt ${offlineRef}`);
  }

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary, marginBottom: 10 }}>Mobile POS Billing</Text>
      <TextInput
        value={query}
        onChangeText={setQuery}
        placeholder="Search SKU or Barcode..."
        style={{ backgroundColor: "#FFF", padding: 10, borderRadius: 8, borderWidth: 1, borderColor: "#E2E8F0", marginBottom: 12 }}
      />
      {status ? <Text style={{ color: theme.primary, marginBottom: 10, fontWeight: "600" }}>{status}</Text> : null}

      {filtered.slice(0, 8).map((it) => (
        <View
          key={it.item_id}
          style={{
            backgroundColor: "#FFF",
            padding: 12,
            borderRadius: 8,
            marginBottom: 8,
            flexDirection: "row",
            justifyContent: "space-between",
            alignItems: "center"
          }}
        >
          <View>
            <Text style={{ fontWeight: "600", color: theme.textPrimary }}>{it.name}</Text>
            <Text style={{ fontSize: 12, color: "#64748B" }}>
              {it.sku} • {formatPaiseINR(it.selling_price_paise)}
            </Text>
          </View>
          <TouchableOpacity
            onPress={() => setCart((prev) => [...prev, { item: it, qtyMilli: 1000 }])}
            style={{ backgroundColor: theme.primary, paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 }}
          >
            <Text style={{ color: "#FFF", fontWeight: "700" }}>+ Add</Text>
          </TouchableOpacity>
        </View>
      ))}

      <View style={{ backgroundColor: "#FFF", padding: 14, borderRadius: 10, marginTop: 12 }}>
        <Text style={{ fontWeight: "700", marginBottom: 8 }}>
          Cart Items: {cart.length} • Total: {formatPaiseINR(totalPaise)}
        </Text>
        <TouchableOpacity
          onPress={() => void submitSale()}
          style={{ backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center" }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700" }}>Issue Provisional / Online Receipt</Text>
        </TouchableOpacity>
      </View>
    </ScrollView>
  );
}
