import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Alert, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import {
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  type CashShift,
  type SaleInvoice,
  type TenantBranding
} from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export function MobileSalesScreen({
  api,
  branding,
  canManageShift,
  canCreateReturn,
  onChanged
}: {
  api: ErpApiClient;
  branding: TenantBranding;
  canManageShift: boolean;
  canCreateReturn: boolean;
  onChanged?: () => void;
}) {
  const theme = buildThemeTokens(branding);
  const scrollRef = useRef<ScrollView>(null);
  const [sales, setSales] = useState<SaleInvoice[]>([]);
  const [shifts, setShifts] = useState<CashShift[]>([]);
  const [searchQ, setSearchQ] = useState("");
  const [openingFloatRs, setOpeningFloatRs] = useState("1000");
  const [countedCashRs, setCountedCashRs] = useState("");
  const [retInv, setRetInv] = useState<SaleInvoice | null>(null);
  const [retType, setRetType] = useState<"PARTIAL_RETURN" | "FULL_RETURN" | "VOID">("FULL_RETURN");
  const [refundMode, setRefundMode] = useState<"CASH" | "DIGITAL" | "STORE_CREDIT">("CASH");
  const [retQtyByItem, setRetQtyByItem] = useState<Record<string, string>>({});
  const [reasonCode, setReasonCode] = useState("CUSTOMER_RETURN");
  const [approvedBy, setApprovedBy] = useState("");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");

  const load = useCallback(async () => {
    setBusy(true);
    try {
      const [sRes, shRes] = await Promise.allSettled([
        api.listSales(),
        canManageShift ? api.listShifts() : Promise.resolve({ shifts: [] as CashShift[] })
      ]);
      if (sRes.status === "fulfilled") setSales(sRes.value.sales || []);
      if (shRes.status === "fulfilled") setShifts(shRes.value.shifts || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to load sales history");
    } finally {
      setBusy(false);
    }
  }, [api, canManageShift]);

  useEffect(() => {
    void load();
  }, [load]);

  const openShift = shifts.find((s) => s.status === "OPEN");

  useEffect(() => {
    if (openShift) {
      setCountedCashRs(((openShift.expected_cash_paise || 0) / 100).toFixed(2));
    } else {
      setCountedCashRs("");
    }
  }, [openShift?.shift_id, openShift?.expected_cash_paise]);

  async function handleOpenShift() {
    const val = Number(openingFloatRs);
    if (!Number.isFinite(val) || val < 0) {
      setMsg("Enter a valid non-negative opening float.");
      return;
    }
    setBusy(true);
    setMsg("");
    try {
      const sh = await api.openShift(Math.round(val * 100), generateIdempotencyKey("msho"));
      setShifts((prev) => [sh, ...prev.filter((x) => x.shift_id !== sh.shift_id)]);
      setMsg(`Opened shift with ${formatPaiseINR(sh.opening_float_paise)}.`);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to open cash shift");
    } finally {
      setBusy(false);
    }
  }

  async function handleCloseShift() {
    if (!openShift) return;
    const val = Number(countedCashRs);
    if (!Number.isFinite(val) || val < 0) {
      setMsg("Enter a valid counted cash amount.");
      return;
    }
    setBusy(true);
    setMsg("");
    try {
      const closed = await api.closeShift(openShift.shift_id, Math.round(val * 100), generateIdempotencyKey("mshc"));
      setShifts((prev) => prev.map((x) => (x.shift_id === closed.shift_id ? closed : x)));
      setMsg(`Shift closed. Expected ${formatPaiseINR(closed.expected_cash_paise)}, Variance ${formatPaiseINR(closed.variance_paise)}.`);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to close shift");
    } finally {
      setBusy(false);
    }
  }

  function startReturn(inv: SaleInvoice) {
    setRetInv(inv);
    setRetType("FULL_RETURN");
    setRefundMode("CASH");
    const init: Record<string, string> = {};
    for (const l of inv.lines) {
      init[l.item_id] = String(l.qty_milli / 1000);
    }
    setRetQtyByItem(init);
    scrollRef.current?.scrollTo({ y: 0, animated: true });
  }

  async function submitReturn() {
    if (!retInv) return;
    setBusy(true);
    setMsg("");
    try {
      const lines = retInv.lines
        .map((l) => ({
          item_id: l.item_id,
          qty_milli: retType === "PARTIAL_RETURN" ? Math.round(Number(retQtyByItem[l.item_id] || 0) * 1000) : l.qty_milli
        }))
        .filter((l) => l.qty_milli > 0);
      await api.returnOrVoidSale(
        {
          original_invoice_id: retInv.invoice_id,
          return_type: retType,
          refund_mode: refundMode,
          reason_code: reasonCode.trim() || "CUSTOMER_RETURN",
          approved_by: approvedBy.trim() || undefined,
          lines
        },
        generateIdempotencyKey("mret")
      );
      setMsg(`${retType} completed for ${retInv.invoice_number}.`);
      setRetInv(null);
      onChanged?.();
      await load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Return / Void failed");
    } finally {
      setBusy(false);
    }
  }

  const filtered = useMemo(() => {
    const q = searchQ.trim().toLowerCase();
    return sales.filter(
      (s) =>
        !q ||
        s.invoice_number.toLowerCase().includes(q) ||
        (s.offline_receipt_ref || "").toLowerCase().includes(q)
    );
  }, [sales, searchQ]);

  return (
    <ScrollView ref={scrollRef} style={{ flex: 1, backgroundColor: theme.surface, padding: 14 }}>
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
        <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>Sales &amp; Cash Shifts</Text>
        <TouchableOpacity onPress={() => void load()} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}>
          <Text style={{ fontWeight: "700", fontSize: 12, color: "#1E293B" }}>Refresh</Text>
        </TouchableOpacity>
      </View>

      {msg ? (
        <View style={{ backgroundColor: "#F0FDF4", borderWidth: 1, borderColor: "#BBF7D0", padding: 10, borderRadius: 8, marginBottom: 10 }}>
          <Text style={{ color: "#166534", fontSize: 12, fontWeight: "600" }}>{msg}</Text>
        </View>
      ) : null}

      {canManageShift && (
        <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, gap: 8, marginBottom: 12, borderWidth: 1, borderColor: "#E2E8F0" }}>
          <Text style={{ fontWeight: "700", fontSize: 14 }}>Cash Drawer Shift</Text>
          {openShift ? (
            <>
              <Text style={{ fontSize: 12, color: "#15803D", fontWeight: "700" }}>
                OPEN • Expected Drawer Cash: {formatPaiseINR(openShift.expected_cash_paise)}
              </Text>
              <Text style={{ fontSize: 11, color: "#64748B" }}>
                Float {formatPaiseINR(openShift.opening_float_paise)} • Cash Sales {formatPaiseINR(openShift.cash_sales_paise || 0)} • Khata Cash{" "}
                {formatPaiseINR(openShift.cash_khata_collected_paise || 0)} • Drawer Exp {formatPaiseINR(openShift.cash_drawer_expenses_paise || 0)}
              </Text>
              <View style={{ flexDirection: "row", gap: 8 }}>
                <TextInput
                  value={countedCashRs}
                  onChangeText={setCountedCashRs}
                  keyboardType="numeric"
                  placeholder="Counted Cash (INR)"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TouchableOpacity
                  disabled={busy}
                  onPress={() =>
                    Alert.alert(
                      "Close Cash Shift",
                      `Close shift with counted cash ₹${countedCashRs || "0"} (Expected ${formatPaiseINR(openShift.expected_cash_paise)})?`,
                      [
                        { text: "Cancel", style: "cancel" },
                        { text: "Close Shift", onPress: () => void handleCloseShift() }
                      ]
                    )
                  }
                  style={{ backgroundColor: "#1E293B", paddingHorizontal: 14, borderRadius: 6, justifyContent: "center" }}
                >
                  <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>Close Shift</Text>
                </TouchableOpacity>
              </View>
            </>
          ) : (
            <View style={{ flexDirection: "row", gap: 8 }}>
              <TextInput
                value={openingFloatRs}
                onChangeText={setOpeningFloatRs}
                keyboardType="numeric"
                placeholder="Opening Float (INR)"
                style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
              <TouchableOpacity
                disabled={busy}
                onPress={() => void handleOpenShift()}
                style={{ backgroundColor: theme.primary, paddingHorizontal: 14, borderRadius: 6, justifyContent: "center" }}
              >
                <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>Open Cash Shift</Text>
              </TouchableOpacity>
            </View>
          )}
        </View>
      )}

      {retInv && (
        <View style={{ backgroundColor: "#FEF2F2", borderWidth: 1, borderColor: "#FECACA", padding: 12, borderRadius: 10, gap: 8, marginBottom: 12 }}>
          <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
            <Text style={{ fontWeight: "700", color: "#991B1B" }}>Return / Void — {retInv.invoice_number}</Text>
            <TouchableOpacity onPress={() => setRetInv(null)}>
              <Text style={{ fontWeight: "700", color: "#475569" }}>Close</Text>
            </TouchableOpacity>
          </View>
          <View style={{ flexDirection: "row", gap: 6 }}>
            {(["PARTIAL_RETURN", "FULL_RETURN", "VOID"] as const).map((t) => (
              <TouchableOpacity
                key={t}
                onPress={() => setRetType(t)}
                style={{ flex: 1, padding: 7, borderRadius: 6, alignItems: "center", backgroundColor: retType === t ? "#DC2626" : "#FFF" }}
              >
                <Text style={{ color: retType === t ? "#FFF" : "#1E293B", fontSize: 10, fontWeight: "700" }}>{t}</Text>
              </TouchableOpacity>
            ))}
          </View>
          <View style={{ flexDirection: "row", gap: 6 }}>
            {(["CASH", "DIGITAL", "STORE_CREDIT"] as const).map((m) => (
              <TouchableOpacity
                key={m}
                onPress={() => setRefundMode(m)}
                style={{ flex: 1, padding: 7, borderRadius: 6, alignItems: "center", backgroundColor: refundMode === m ? "#1E293B" : "#FFF" }}
              >
                <Text style={{ color: refundMode === m ? "#FFF" : "#1E293B", fontSize: 10, fontWeight: "700" }}>{m}</Text>
              </TouchableOpacity>
            ))}
          </View>
          {retType === "PARTIAL_RETURN" &&
            retInv.lines.map((l) => (
              <View key={l.item_id} style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
                <Text style={{ flex: 1, fontSize: 12 }}>
                  {l.name} ({formatMilliQty(l.qty_milli)})
                </Text>
                <TextInput
                  value={retQtyByItem[l.item_id] ?? "0"}
                  onChangeText={(v) => setRetQtyByItem((prev) => ({ ...prev, [l.item_id]: v }))}
                  keyboardType="numeric"
                  style={{ width: 80, backgroundColor: "#FFF", borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 6 }}
                />
              </View>
            ))}
          <TextInput
            value={reasonCode}
            onChangeText={setReasonCode}
            placeholder="Reason code"
            style={{ backgroundColor: "#FFF", borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
          />
          {retType === "VOID" && (
            <TextInput
              value={approvedBy}
              onChangeText={setApprovedBy}
              placeholder="Supervisor ID (if Cashier)"
              style={{ backgroundColor: "#FFF", borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
          )}
          <TouchableOpacity
            disabled={busy}
            onPress={() =>
              Alert.alert(`Confirm ${retType}`, `Process ${retType} for invoice ${retInv.invoice_number}?`, [
                { text: "Cancel", style: "cancel" },
                { text: "Confirm", style: "destructive", onPress: () => void submitReturn() }
              ])
            }
            style={{ backgroundColor: "#DC2626", padding: 10, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFF", fontWeight: "700" }}>Confirm {retType}</Text>
          </TouchableOpacity>
        </View>
      )}

      <TextInput
        value={searchQ}
        onChangeText={setSearchQ}
        placeholder="Search invoice # or mobile ref..."
        style={{ backgroundColor: "#FFF", borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 8, padding: 10, marginBottom: 10 }}
      />

      <View style={{ gap: 8, paddingBottom: 24 }}>
        {filtered.map((inv) => {
          const closed = inv.status === "FULL_RETURN" || inv.status === "VOIDED";
          return (
            <View key={inv.invoice_id} style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 8, gap: 4 }}>
              <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
                <Text style={{ fontWeight: "700" }}>{inv.invoice_number}</Text>
                <Text style={{ fontSize: 11, fontWeight: "700", color: closed ? "#DC2626" : "#15803D" }}>{inv.status}</Text>
              </View>
              <Text style={{ fontSize: 12, color: "#64748B" }}>
                {inv.business_date} • Total {formatPaiseINR(inv.grand_total_paise)}
                {inv.offline_receipt_ref ? ` • Ref ${inv.offline_receipt_ref}` : ""}
              </Text>
              {canCreateReturn && !closed && (
                <TouchableOpacity
                  onPress={() => startReturn(inv)}
                  style={{ alignSelf: "flex-start", marginTop: 4, backgroundColor: "#FEE2E2", paddingHorizontal: 10, paddingVertical: 5, borderRadius: 6 }}
                >
                  <Text style={{ color: "#991B1B", fontSize: 11, fontWeight: "700" }}>Return / Void</Text>
                </TouchableOpacity>
              )}
            </View>
          );
        })}
        {filtered.length === 0 && (
          <Text style={{ color: "#64748B", fontSize: 13 }}>No sales invoices found.</Text>
        )}
      </View>
    </ScrollView>
  );
}
