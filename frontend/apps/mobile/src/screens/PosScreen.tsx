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
  type TaxProfile,
  type TenantBranding
} from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";
import { CustomerPickerModal, type CreateCustomerInput } from "../components/CustomerPickerModal";
import { BarcodeScanModal } from "../components/BarcodeScanModal";
import { shareReceipt, shareReceiptViaWhatsApp, type MobileReceiptSummary } from "../native/nativeIntegrations";

export interface PosScreenProps {
  branding: TenantBranding;
  items: InventoryItem[];
  branches?: Branch[];
  sellerStateCode?: string;
  taxProfile?: TaxProfile | null;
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
  taxProfile = null,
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
  const [showScanner, setShowScanner] = useState(false);
  const [cashRs, setCashRs] = useState("0");
  const [digitalRs, setDigitalRs] = useState("0");
  const [creditRs, setCreditRs] = useState("0");
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");
  const [lastReceipt, setLastReceipt] = useState<MobileReceiptSummary | null>(null);

  const selectedCustomerId = controlledCustomerId !== undefined ? controlledCustomerId : localCustomerId;
  const setSelectedCustomerId = (nextId: string) => {
    if (controlledCustomerId === undefined) setLocalCustomerId(nextId);
    onSelectCustomer?.(nextId);
  };

  const filtered = items.filter((it) => {
    if (it.active === false) return false;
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
      gstRegime: taxProfile?.gst_regime,
      enableRoundOff: taxProfile?.enable_round_off ?? true
    });
    return { taxable: res.taxable, tax: res.tax, grand: res.grand };
  }, [cart, taxProfile]);

  useEffect(() => {
    setCashRs((totals.grand / 100).toFixed(2));
    setDigitalRs("0");
    setCreditRs("0");
  }, [totals.grand]);

  const parseNonNegativePaise = (raw: string): number => {
    const n = Number(raw || 0);
    return Number.isFinite(n) && n >= 0 ? Math.round(n * 100) : NaN;
  };
  const cashPaise = parseNonNegativePaise(cashRs);
  const digitalPaise = parseNonNegativePaise(digitalRs);
  const creditPaise = parseNonNegativePaise(creditRs);
  const paymentSumPaise = cashPaise + digitalPaise + creditPaise;
  const selectedCustomer = customers.find((c) => c.customer_id === selectedCustomerId);

  function addOrIncrement(it: InventoryItem) {
    if (it.active === false || it.current_stock_milli <= 0) {
      setStatus(`${it.name} is out of stock.`);
      return;
    }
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
    const exact =
      items.find((it) => (it.barcode || "").toLowerCase() === trimmed || it.sku.toLowerCase() === trimmed) ??
      (filtered.length === 1 ? filtered[0] : undefined);
    if (exact) {
      addOrIncrement(exact);
      setQuery("");
      setStatus(`Added ${exact.name} via barcode/SKU`);
    }
  }

  async function submitSale() {
    if (busy || cart.length === 0) return;
    if (!Number.isFinite(cashPaise) || !Number.isFinite(digitalPaise) || !Number.isFinite(creditPaise)) {
      setStatus("Enter valid non-negative Cash, UPI, and Khata Credit amounts.");
      return;
    }
    if (creditPaise > 0 && !selectedCustomerId) {
      setStatus("Select a customer when using Khata Credit.");
      return;
    }
    if (paymentSumPaise !== totals.grand) {
      setStatus(`Payments (${formatPaiseINR(paymentSumPaise)}) must equal Bill Total (${formatPaiseINR(totals.grand)}).`);
      return;
    }
    setBusy(true);
    const offlineRef = generateIdempotencyKey("OFFREC");
    const idem = generateIdempotencyKey("mpos");
    try {
      await onCheckoutSale(
        {
          txn_id: idem,
          offline_receipt_ref: offlineRef,
          customer_id: selectedCustomerId || undefined,
          customer_gstin: selectedCustomer?.gstin || undefined,
          seller_state_code: taxProfile?.state_code || sellerStateCode || "27",
          gst_regime: taxProfile?.gst_regime,
          enable_round_off: taxProfile?.enable_round_off ?? true,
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
            cess_bps: c.item.cess_bps,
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
      setSelectedCustomerId("");
      setStatus(`Saved receipt ${offlineRef} (${formatPaiseINR(totals.grand)})`);
    } catch (err) {
      setStatus(err instanceof Error ? err.message : "Failed to save sale");
    } finally {
      setBusy(false);
    }
  }

  return (
    <ScrollView keyboardShouldPersistTaps="handled" style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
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

      <View style={{ flexDirection: "row", gap: 8, marginBottom: 10 }}>
        <TextInput
          value={query}
          onChangeText={setQuery}
          onSubmitEditing={handleBarcodeExactMatch}
          placeholder="Scan barcode or search SKU / item..."
          style={{ flex: 1, backgroundColor: "#FFF", padding: 10, borderRadius: 8, borderWidth: 1, borderColor: "#E2E8F0" }}
        />
        <TouchableOpacity
          onPress={() => setShowScanner(true)}
          style={{ backgroundColor: "#0F766E", paddingHorizontal: 12, borderRadius: 8, justifyContent: "center" }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>📷 Scan</Text>
        </TouchableOpacity>
      </View>

      {!query.trim() && items.some((i) => i.active !== false && i.current_stock_milli > 0) && (
        <ScrollView horizontal showsHorizontalScrollIndicator={false} style={{ marginBottom: 10 }}>
          {items
            .filter((i) => i.active !== false && i.current_stock_milli > 0)
            .slice(0, 6)
            .map((it) => (
              <TouchableOpacity
                key={`mpin-${it.item_id}`}
                onPress={() => addOrIncrement(it)}
                style={{
                  backgroundColor: "#FFF",
                  borderWidth: 1,
                  borderColor: "#CBD5E1",
                  paddingHorizontal: 10,
                  paddingVertical: 6,
                  borderRadius: 8,
                  marginRight: 6
                }}
              >
                <Text style={{ fontSize: 11, fontWeight: "700", color: theme.textPrimary }}>
                  + {it.name} ({formatPaiseINR(it.selling_price_paise)})
                </Text>
              </TouchableOpacity>
            ))}
        </ScrollView>
      )}

      {cart.length > 0 && (
        <View style={{ backgroundColor: "#F0FDFA", borderWidth: 1.5, borderColor: theme.primary, padding: 10, borderRadius: 10, marginBottom: 10, gap: 8 }}>
          <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
            <Text style={{ fontWeight: "800", fontSize: 13, color: "#0F172A" }}>
              Cart: {cart.length} item(s) • {formatPaiseINR(totals.grand)}
            </Text>
            <TouchableOpacity
              onPress={() => setShowCustomerModal(true)}
              style={{ backgroundColor: "#FFF", paddingHorizontal: 8, paddingVertical: 4, borderRadius: 6, borderWidth: 1, borderColor: "#CBD5E1" }}
            >
              <Text style={{ fontSize: 11, fontWeight: "700", color: theme.primary }}>
                {selectedCustomer ? selectedCustomer.name : "Walk-in / Pick Customer"}
              </Text>
            </TouchableOpacity>
          </View>
          <View style={{ flexDirection: "row", gap: 6 }}>
            <TouchableOpacity
              disabled={busy}
              onPress={() => {
                setCashRs((totals.grand / 100).toFixed(2));
                setDigitalRs("0");
                setCreditRs("0");
                void submitSale();
              }}
              style={{ flex: 1, backgroundColor: theme.primary, paddingVertical: 8, borderRadius: 6, alignItems: "center" }}
            >
              <Text style={{ color: "#FFF", fontSize: 12, fontWeight: "700" }}>{busy ? "Saving..." : "Quick Cash Bill"}</Text>
            </TouchableOpacity>
            <TouchableOpacity
              disabled={busy}
              onPress={() => {
                setCashRs("0");
                setDigitalRs((totals.grand / 100).toFixed(2));
                setCreditRs("0");
              }}
              style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 8, borderRadius: 6, justifyContent: "center" }}
            >
              <Text style={{ fontSize: 11, fontWeight: "700", color: "#1E293B" }}>UPI</Text>
            </TouchableOpacity>
            <TouchableOpacity
              disabled={busy}
              onPress={() => {
                if (!selectedCustomerId) {
                  setShowCustomerModal(true);
                  setStatus("Pick or add a customer for Khata Credit.");
                  return;
                }
                setCashRs("0");
                setDigitalRs("0");
                setCreditRs((totals.grand / 100).toFixed(2));
              }}
              style={{ backgroundColor: "#FEF3C7", paddingHorizontal: 10, paddingVertical: 8, borderRadius: 6, justifyContent: "center" }}
            >
              <Text style={{ fontSize: 11, fontWeight: "700", color: "#92400E" }}>Khata</Text>
            </TouchableOpacity>
          </View>
        </View>
      )}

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

      {filtered.slice(0, 25).map((it) => (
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
      {filtered.length > 25 && (
        <Text style={{ fontSize: 11, color: "#64748B", marginBottom: 8, fontStyle: "italic" }}>
          Showing top 25 of {filtered.length} matching items. Type a SKU, barcode, or name to narrow results.
        </Text>
      )}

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
          <BarcodeScanModal
        visible={showScanner}
        onClose={() => setShowScanner(false)}
        onScanned={(code) => {
          const lc = code.toLowerCase();
          const hit = items.find(
            (it) => (it.barcode || "").toLowerCase() === lc || it.sku.toLowerCase() === lc
          );
          if (hit) {
            addOrIncrement(hit);
            setStatus(`Scanned ${hit.name}`);
          } else {
            setQuery(code);
          }
        }}
      />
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
            <View style={{ flexDirection: "row", alignItems: "center", gap: 6 }}>
              <TouchableOpacity onPress={() => updateQty(c.item.item_id, -1000)} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 8, paddingVertical: 3, borderRadius: 4 }}>
                <Text style={{ fontWeight: "700" }}>-</Text>
              </TouchableOpacity>
              <TextInput
                keyboardType="numeric"
                value={String(Number((c.qtyMilli / 1000).toFixed(3)))}
                onChangeText={(txt) => {
                  const v = Number(txt);
                  if (!Number.isFinite(v) || v <= 0) return;
                  const targetMilli = Math.max(1, Math.round(v * 1000));
                  setCart((prev) => prev.map((r) => (r.item.item_id === c.item.item_id ? { ...r, qtyMilli: targetMilli } : r)));
                }}
                style={{ width: 48, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 4, paddingVertical: 2, textAlign: "center", fontSize: 12 }}
              />
              <Text style={{ fontSize: 11, color: "#64748B" }}>{c.item.uom || "pcs"}</Text>
              <TouchableOpacity onPress={() => updateQty(c.item.item_id, 1000)} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 8, paddingVertical: 3, borderRadius: 4 }}>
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
              if (!selectedCustomerId) {
                setShowCustomerModal(true);
                setStatus("Select or add a customer when using Khata Credit.");
                return;
              }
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
          disabled={busy}
          onPress={() => void submitSale()}
          style={{ backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center", opacity: busy ? 0.6 : 1 }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Finalizing..." : "Finalize Bill (Works Offline)"}</Text>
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
      <BarcodeScanModal
        visible={showScanner}
        onClose={() => setShowScanner(false)}
        onScanned={(code) => {
          const lc = code.toLowerCase();
          const hit = items.find(
            (it) => (it.barcode || "").toLowerCase() === lc || it.sku.toLowerCase() === lc
          );
          if (hit) {
            addOrIncrement(hit);
            setStatus(`Scanned ${hit.name}`);
          } else {
            setQuery(code);
          }
        }}
      />
    </ScrollView>
  );
}
