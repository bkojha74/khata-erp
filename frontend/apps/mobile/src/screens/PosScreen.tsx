import React, { useEffect, useMemo, useState } from "react";
import { Image, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import {
  computeCartTotalsPaise,
  computeItemOfferDiscountPaise,
  formatItemOfferLabel,
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  resolveBranchName,
  type Branch,
  type Customer,
  type InventoryItem,
  type TenantBranding
} from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";
import { CustomerPickerModal, type CreateCustomerInput } from "../components/CustomerPickerModal";
import { shareReceipt, shareReceiptViaWhatsApp, type MobileReceiptSummary } from "../native/nativeIntegrations";

export interface PosScreenProps {
  branding: TenantBranding;
  items: InventoryItem[];
  branches?: Branch[];
  sellerStateCode?: string;
  customers: Customer[];
  selectedCustomerId?: string;
  onSelectCustomer?: (customerId: string) => void;
  onCreateCustomer?: (input: CreateCustomerInput) => Promise<Customer>;
  onCheckoutSale: (payload: Record<string, unknown>, idempotencyKey: string, offlineRef: string) => Promise<void>;
  onRefresh?: () => Promise<void>;
}

export function PosScreen({
  branding,
  items,
  branches = [],
  sellerStateCode = "27",
  customers,
  selectedCustomerId: controlledCustomerId,
  onSelectCustomer,
  onCreateCustomer,
  onCheckoutSale,
  onRefresh
}: PosScreenProps) {
  const theme = buildThemeTokens(branding);
  const [query, setQuery] = useState("");
  const [cart, setCart] = useState<{ item: InventoryItem; qtyMilli: number }[]>([]);
  const [localCustomerId, setLocalCustomerId] = useState("");
  const [showCustomerModal, setShowCustomerModal] = useState(false);
  const [cashRs, setCashRs] = useState("0");
  const [digitalRs, setDigitalRs] = useState("0");
  const [creditRs, setCreditRs] = useState("0");
  const [status, setStatus] = useState("");
  const [lastReceipt, setLastReceipt] = useState<MobileReceiptSummary | null>(null);

  const selectedCustomerId = controlledCustomerId !== undefined ? controlledCustomerId : localCustomerId;
  const setSelectedCustomerId = (nextId: string) => {
    if (controlledCustomerId === undefined) setLocalCustomerId(nextId);
    onSelectCustomer?.(nextId);
  };

  const filtered = items.filter((it) => {
    const q = query.trim().toLowerCase();
    return !q || it.name.toLowerCase().includes(q) || it.sku.toLowerCase().includes(q) || (it.barcode || "").includes(q);
  });

  const totals = useMemo(() => {
    const res = computeCartTotalsPaise({
      lines: cart.map((c) => ({
        qtyMilli: c.qtyMilli,
        unitPricePaise: c.item.selling_price_paise,
        discountPaise: computeItemOfferDiscountPaise(c.item, c.qtyMilli),
        gstRateBps: c.item.gst_rate_bps,
        cessBps: c.item.cess_bps,
        taxInclusive: c.item.tax_inclusive,
        taxCategory: c.item.tax_category
      })),
      enableRoundOff: true
    });
    return { taxable: res.taxable, tax: res.tax, grand: res.grand };
  }, [cart]);

  useEffect(() => {
    setCashRs((totals.grand / 100).toFixed(2));
    setDigitalRs("0");
    setCreditRs("0");
  }, [totals.grand]);

  const cashPaise = Math.round(Number(cashRs || 0) * 100);
  const digitalPaise = Math.round(Number(digitalRs || 0) * 100);
  const creditPaise = Math.round(Number(creditRs || 0) * 100);
  const paymentSumPaise = cashPaise + digitalPaise + creditPaise;
  const selectedCustomer = customers.find((c) => c.customer_id === selectedCustomerId);

  function addOrIncrement(it: InventoryItem) {
    setCart((prev) => {
      const idx = prev.findIndex((r) => r.item.item_id === it.item_id);
      if (idx >= 0) {
        const copy = [...prev];
        copy[idx] = { ...copy[idx], qtyMilli: copy[idx].qtyMilli + 1000 };
        return copy;
      }
      return [...prev, { item: it, qtyMilli: 1000 }];
    });
  }

  function updateQty(itemId: string, deltaMilli: number) {
    setCart((prev) =>
      prev
        .map((r) => (r.item.item_id === itemId ? { ...r, qtyMilli: r.qtyMilli + deltaMilli } : r))
        .filter((r) => r.qtyMilli > 0)
    );
  }

  function handleBarcodeExactMatch() {
    const trimmed = query.trim().toLowerCase();
    if (!trimmed) return;
    const exact = items.find((it) => (it.barcode || "").toLowerCase() === trimmed || it.sku.toLowerCase() === trimmed);
    if (exact) {
      addOrIncrement(exact);
      setQuery("");
      setStatus(`Added ${exact.name} via barcode/SKU`);
    }
  }

  async function submitSale() {
    if (cart.length === 0) return;
    if (creditPaise > 0 && !selectedCustomerId) {
      setStatus("Select a customer when using Khata Credit.");
      return;
    }
    if (paymentSumPaise !== totals.grand) {
      setStatus(`Payments (${formatPaiseINR(paymentSumPaise)}) must equal Bill Total (${formatPaiseINR(totals.grand)}).`);
      return;
    }
    const offlineRef = generateIdempotencyKey("OFFREC");
    const idem = generateIdempotencyKey("mpos");
    await onCheckoutSale(
      {
        txn_id: idem,
        offline_receipt_ref: offlineRef,
        customer_id: selectedCustomerId || undefined,
        customer_gstin: selectedCustomer?.gstin || undefined,
        seller_state_code: sellerStateCode || "27",
        enable_round_off: true,
        enforce_credit_limit: true,
        lines: cart.map((c) => ({
          item_id: c.item.item_id,
          sku: c.item.sku,
          name: c.item.name,
          hsn_code: c.item.hsn_code || "1006",
          qty_milli: c.qtyMilli,
          unit_price_paise: c.item.selling_price_paise,
          discount_paise: computeItemOfferDiscountPaise(c.item, c.qtyMilli),
          gst_rate_bps: c.item.gst_rate_bps,
          tax_inclusive: c.item.tax_inclusive
        })),
        payments: {
          cash_paise: cashPaise,
          digital_paise: digitalPaise,
          credit_to_khata_paise: creditPaise
        }
      },
      idem,
      offlineRef
    );
    setLastReceipt({
      branding,
      receiptRef: offlineRef,
      customerName: selectedCustomer?.name,
      customerPhone: selectedCustomer?.phone,
      lines: cart.map((c) => ({
        name: c.item.name,
        qtyMilli: c.qtyMilli,
        uom: c.item.uom,
        unitPricePaise: c.item.selling_price_paise
      })),
      totalPaise: totals.grand,
      cashPaise,
      digitalPaise,
      creditPaise
    });
    setCart([]);
    setStatus(`Saved receipt ${offlineRef} (${formatPaiseINR(totals.grand)})`);
  }

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
        <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>Mobile POS Billing</Text>
        {onRefresh && (
          <TouchableOpacity
            onPress={() => {
              setStatus("Refreshing stock...");
              void onRefresh().then(() => setStatus("Stock refreshed."));
            }}
            style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
          >
            <Text style={{ color: "#1E293B", fontSize: 12, fontWeight: "700" }}>Refresh Stock</Text>
          </TouchableOpacity>
        )}
      </View>

      <TextInput
        value={query}
        onChangeText={setQuery}
        onSubmitEditing={handleBarcodeExactMatch}
        placeholder="Scan barcode or search SKU / item..."
        style={{ backgroundColor: "#FFF", padding: 10, borderRadius: 8, borderWidth: 1, borderColor: "#E2E8F0", marginBottom: 10 }}
      />

      {status ? <Text style={{ color: theme.primary, marginBottom: 10, fontWeight: "600" }}>{status}</Text> : null}

      {lastReceipt && (
        <View style={{ backgroundColor: "#F0FDFA", borderWidth: 1, borderColor: theme.primary, padding: 10, borderRadius: 8, marginBottom: 12 }}>
          <Text style={{ fontWeight: "700", color: theme.primary, marginBottom: 4 }}>Last Receipt: {lastReceipt.receiptRef}</Text>
          {lastReceipt.lines.map((ln, idx) => (
            <View key={`${ln.name}-${idx}`} style={{ flexDirection: "row", justifyContent: "space-between", marginBottom: 2 }}>
              <Text style={{ fontSize: 12, color: "#1E293B", flex: 1 }}>
                {ln.name} ({formatMilliQty(ln.qtyMilli, ln.uom || "")})
              </Text>
              <Text style={{ fontSize: 12, color: "#1E293B", fontWeight: "600" }}>
                {formatPaiseINR(Math.round((ln.unitPricePaise * ln.qtyMilli) / 1000))}
              </Text>
            </View>
          ))}
          <Text style={{ fontSize: 12, fontWeight: "700", color: "#0F172A", marginTop: 4, marginBottom: 8 }}>
            Items: {lastReceipt.lines.length} • Total: {formatPaiseINR(lastReceipt.totalPaise)}
          </Text>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <TouchableOpacity
              onPress={() => void shareReceipt(lastReceipt)}
              style={{ flex: 1, backgroundColor: theme.primary, padding: 8, borderRadius: 6, alignItems: "center" }}
            >
              <Text style={{ color: "#FFF", fontSize: 12, fontWeight: "700" }}>Share / Print Text</Text>
            </TouchableOpacity>
            <TouchableOpacity
              onPress={() => void shareReceiptViaWhatsApp(lastReceipt)}
              style={{ flex: 1, backgroundColor: "#16A34A", padding: 8, borderRadius: 6, alignItems: "center" }}
            >
              <Text style={{ color: "#FFF", fontSize: 12, fontWeight: "700" }}>WhatsApp Receipt</Text>
            </TouchableOpacity>
          </View>
        </View>
      )}

      {filtered.slice(0, 6).map((it) => (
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
          <View style={{ flex: 1, flexDirection: "row", alignItems: "center", gap: 8, paddingRight: 8 }}>
            {it.image_url ? (
              <Image
                source={{ uri: it.image_url }}
                style={{ width: 40, height: 40, borderRadius: 6, backgroundColor: "#F1F5F9" }}
                resizeMode="cover"
              />
            ) : null}
            <View style={{ flex: 1 }}>
              <Text style={{ fontWeight: "600", color: theme.textPrimary }}>{it.name}</Text>
              <Text style={{ fontSize: 12, color: "#64748B" }}>
                {it.sku} • {resolveBranchName(it.branch_id, branches)} • Stock: {formatMilliQty(it.current_stock_milli, it.uom)} • {formatPaiseINR(it.selling_price_paise)}
              </Text>
              {formatItemOfferLabel(it) ? (
                <Text style={{ fontSize: 11, color: "#B45309", fontWeight: "600" }}>{formatItemOfferLabel(it)}</Text>
              ) : null}
            </View>
          </View>
          <TouchableOpacity
            onPress={() => addOrIncrement(it)}
            style={{ backgroundColor: theme.primary, paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 }}
          >
            <Text style={{ color: "#FFF", fontWeight: "700" }}>+ Add</Text>
          </TouchableOpacity>
        </View>
      ))}

      <View style={{ backgroundColor: "#FFF", padding: 14, borderRadius: 10, marginTop: 10, marginBottom: 24 }}>
        <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
          <Text style={{ fontWeight: "700" }}>Customer Account</Text>
          <TouchableOpacity
            onPress={() => setShowCustomerModal(true)}
            style={{ backgroundColor: "#F1F5F9", paddingHorizontal: 10, paddingVertical: 5, borderRadius: 6, borderWidth: 1, borderColor: "#CBD5E1" }}
          >
            <Text style={{ color: theme.primary, fontSize: 12, fontWeight: "700" }}>+ Add / Search Customer</Text>
          </TouchableOpacity>
        </View>
        <ScrollView horizontal showsHorizontalScrollIndicator={false} style={{ marginBottom: 8 }}>
          <TouchableOpacity
            onPress={() => setSelectedCustomerId("")}
            style={{
              paddingHorizontal: 10,
              paddingVertical: 6,
              borderRadius: 6,
              marginRight: 6,
              backgroundColor: selectedCustomerId === "" ? theme.primary : "#E2E8F0"
            }}
          >
            <Text style={{ color: selectedCustomerId === "" ? "#FFF" : "#1E293B", fontSize: 12, fontWeight: "600" }}>Walk-in</Text>
          </TouchableOpacity>
          {customers.map((c) => {
            const active = selectedCustomerId === c.customer_id;
            return (
              <TouchableOpacity
                key={c.customer_id}
                onPress={() => setSelectedCustomerId(c.customer_id)}
                style={{
                  paddingHorizontal: 10,
                  paddingVertical: 6,
                  borderRadius: 6,
                  marginRight: 6,
                  backgroundColor: active ? theme.primary : "#E2E8F0"
                }}
              >
                <Text style={{ color: active ? "#FFF" : "#1E293B", fontSize: 12, fontWeight: "600" }}>
                  {c.name} ({formatPaiseINR(c.current_balance_paise)})
                </Text>
              </TouchableOpacity>
            );
          })}
        </ScrollView>
        {selectedCustomer && (
          <View style={{ backgroundColor: "#F8FAFC", borderRadius: 6, padding: 8, marginBottom: 8, borderWidth: 1, borderColor: "#E2E8F0" }}>
            <Text style={{ fontSize: 12, fontWeight: "600", color: "#0F172A" }}>
              {selectedCustomer.name} ({selectedCustomer.phone})
            </Text>
            <Text style={{ fontSize: 11, color: "#64748B" }}>
              Current Credit Due: {formatPaiseINR(selectedCustomer.current_balance_paise)} • Limit:{" "}
              {formatPaiseINR(selectedCustomer.credit_limit_paise)}
            </Text>
          </View>
        )}

        {cart.map((c) => (
          <View key={c.item.item_id} style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", paddingVertical: 6, borderBottomWidth: 1, borderColor: "#F1F5F9" }}>
            <Text style={{ flex: 1, fontSize: 13 }}>{c.item.name}</Text>
            <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
              <TouchableOpacity onPress={() => updateQty(c.item.item_id, -1000)} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 8, paddingVertical: 2, borderRadius: 4 }}>
                <Text style={{ fontWeight: "700" }}>-</Text>
              </TouchableOpacity>
              <Text style={{ fontSize: 12 }}>{formatMilliQty(c.qtyMilli, c.item.uom)}</Text>
              <TouchableOpacity onPress={() => updateQty(c.item.item_id, 1000)} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 8, paddingVertical: 2, borderRadius: 4 }}>
                <Text style={{ fontWeight: "700" }}>+</Text>
              </TouchableOpacity>
            </View>
          </View>
        ))}

        <Text style={{ fontWeight: "700", marginTop: 10, marginBottom: 6 }}>
          Taxable: {formatPaiseINR(totals.taxable)} + GST: {formatPaiseINR(totals.tax)} = Total: {formatPaiseINR(totals.grand)}
        </Text>

        <View style={{ flexDirection: "row", gap: 6, marginBottom: 8 }}>
          <TouchableOpacity
            onPress={() => {
              setCashRs((totals.grand / 100).toFixed(2));
              setDigitalRs("0");
              setCreditRs("0");
            }}
            style={{ backgroundColor: "#F1F5F9", padding: 6, borderRadius: 6 }}
          >
            <Text style={{ fontSize: 11, fontWeight: "700" }}>Full Cash</Text>
          </TouchableOpacity>
          <TouchableOpacity
            onPress={() => {
              setCashRs("0");
              setDigitalRs((totals.grand / 100).toFixed(2));
              setCreditRs("0");
            }}
            style={{ backgroundColor: "#F1F5F9", padding: 6, borderRadius: 6 }}
          >
            <Text style={{ fontSize: 11, fontWeight: "700" }}>Full UPI</Text>
          </TouchableOpacity>
          <TouchableOpacity
            onPress={() => {
              setCashRs("0");
              setDigitalRs("0");
              setCreditRs((totals.grand / 100).toFixed(2));
            }}
            style={{ backgroundColor: "#F1F5F9", padding: 6, borderRadius: 6 }}
          >
            <Text style={{ fontSize: 11, fontWeight: "700" }}>Full Khata Credit</Text>
          </TouchableOpacity>
        </View>

        <View style={{ flexDirection: "row", gap: 6, marginBottom: 10 }}>
          <View style={{ flex: 1 }}>
            <Text style={{ fontSize: 11, color: "#64748B" }}>Cash Rs</Text>
            <TextInput value={cashRs} onChangeText={setCashRs} keyboardType="numeric" style={{ borderWidth: 1, borderColor: "#CBD5E1", padding: 6, borderRadius: 6 }} />
          </View>
          <View style={{ flex: 1 }}>
            <Text style={{ fontSize: 11, color: "#64748B" }}>UPI Rs</Text>
            <TextInput value={digitalRs} onChangeText={setDigitalRs} keyboardType="numeric" style={{ borderWidth: 1, borderColor: "#CBD5E1", padding: 6, borderRadius: 6 }} />
          </View>
          <View style={{ flex: 1 }}>
            <Text style={{ fontSize: 11, color: "#64748B" }}>Khata Credit (Rs)</Text>
            <TextInput value={creditRs} onChangeText={setCreditRs} keyboardType="numeric" style={{ borderWidth: 1, borderColor: "#CBD5E1", padding: 6, borderRadius: 6 }} />
          </View>
        </View>

        <TouchableOpacity
          onPress={() => void submitSale()}
          style={{ backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center" }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700" }}>Finalize Bill (Works Offline)</Text>
        </TouchableOpacity>
      </View>

      <CustomerPickerModal
        visible={showCustomerModal}
        branding={branding}
        customers={customers}
        selectedCustomerId={selectedCustomerId}
        onClose={() => setShowCustomerModal(false)}
        onSelectCustomer={(cid) => {
          setSelectedCustomerId(cid);
          const found = customers.find((c) => c.customer_id === cid);
          if (found) setStatus(`Selected customer: ${found.name}`);
        }}
        onCreateCustomer={
          onCreateCustomer
            ? async (input) => {
                const created = await onCreateCustomer(input);
                setStatus(`Added & selected customer: ${created.name}`);
                return created;
              }
            : undefined
        }
      />
    </ScrollView>
  );
}
