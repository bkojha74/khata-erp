import React, { useCallback, useEffect, useState } from "react";
import { Alert, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import {
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  type CustomerOrder,
  type TenantBranding
} from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export function StoreOrdersScreen({
  api,
  branding,
  onOrderInvoiced
}: {
  api: ErpApiClient;
  branding: TenantBranding;
  onOrderInvoiced?: () => void;
}) {
  const theme = buildThemeTokens(branding);
  const [orders, setOrders] = useState<CustomerOrder[]>([]);
  const [extraDiscRs, setExtraDiscRs] = useState<Record<string, string>>({});
  const [discNotes, setDiscNotes] = useState<Record<string, string>>({});
  const [filterMode, setFilterMode] = useState<"ACTIVE" | "ALL" | "DONE">("ACTIVE");
  const [showOfferFor, setShowOfferFor] = useState<Record<string, boolean>>({});
  const [busyId, setBusyId] = useState("");
  const [msg, setMsg] = useState("");

  const load = useCallback(async () => {
    try {
      const res = await api.listStoreOrders();
      setOrders(res.orders || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to load online orders");
    }
  }, [api]);

  useEffect(() => {
    void load();
  }, [load]);

  async function changeStatus(ord: CustomerOrder, nextStatus: string) {
    setBusyId(ord.order_id);
    setMsg("");
    try {
      await api.updateStoreOrderStatus(ord.order_id, { status: nextStatus }, generateIdempotencyKey("most"));
      setMsg(`${ord.order_number} marked ${nextStatus.replace(/_/g, " ")}.`);
      void load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to update order");
    } finally {
      setBusyId("");
    }
  }

  async function generateInvoice(ord: CustomerOrder, markDelivered = false) {
    setBusyId(ord.order_id);
    setMsg("");
    try {
      const discPaise = Math.round(Math.max(0, Number(extraDiscRs[ord.order_id] || 0)) * 100);
      const res = await api.invoiceStoreOrder(
        ord.order_id,
        {
          extra_discount_paise: discPaise,
          discount_notes: (discNotes[ord.order_id] || "").trim() || undefined,
          payment_mode: ord.payment_method === "PAY_ONLINE" ? "DIGITAL" : "CASH",
          mark_delivered: markDelivered
        },
        generateIdempotencyKey("moinv")
      );
      setMsg(
        markDelivered
          ? `Completed ${ord.order_number} → ${res.invoice.invoice_number} (${formatPaiseINR(res.invoice.grand_total_paise)})`
          : `Invoiced ${ord.order_number} → ${res.invoice.invoice_number} (${formatPaiseINR(res.invoice.grand_total_paise)})`
      );
      onOrderInvoiced?.();
      void load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to generate invoice");
    } finally {
      setBusyId("");
    }
  }

  const visibleOrders = orders.filter((ord) => {
    const isDone = ord.status === "DELIVERED" || ord.status === "PICKED_UP" || ord.status === "CANCELLED";
    if (filterMode === "ACTIVE") return !isDone;
    if (filterMode === "DONE") return isDone;
    return true;
  });

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 14 }}>
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
        <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>Online Customer Orders</Text>
        <TouchableOpacity
          onPress={() => void load()}
          style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
        >
          <Text style={{ fontWeight: "700", fontSize: 12, color: "#1E293B" }}>Refresh</Text>
        </TouchableOpacity>
      </View>

      <View style={{ flexDirection: "row", gap: 6, marginBottom: 10 }}>
        {(["ACTIVE", "DONE", "ALL"] as const).map((m) => (
          <TouchableOpacity
            key={m}
            onPress={() => setFilterMode(m)}
            style={{
              flex: 1,
              paddingVertical: 7,
              borderRadius: 6,
              alignItems: "center",
              backgroundColor: filterMode === m ? theme.primary : "#E2E8F0"
            }}
          >
            <Text style={{ color: filterMode === m ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 12 }}>
              {m === "ACTIVE" ? "Active Queue" : m === "DONE" ? "Completed" : `All (${orders.length})`}
            </Text>
          </TouchableOpacity>
        ))}
      </View>

      {msg ? (
        <View style={{ backgroundColor: "#F0FDF4", borderWidth: 1, borderColor: "#BBF7D0", padding: 10, borderRadius: 8, marginBottom: 12 }}>
          <Text style={{ color: "#166534", fontSize: 12, fontWeight: "600" }}>{msg}</Text>
        </View>
      ) : null}

      {visibleOrders.length === 0 ? (
        <View style={{ backgroundColor: "#FFF", padding: 14, borderRadius: 10 }}>
          <Text style={{ color: "#64748B", fontSize: 13 }}>
            No orders in this queue.
          </Text>
        </View>
      ) : (
        <View style={{ gap: 12, paddingBottom: 24 }}>
          {visibleOrders.map((ord) => {
            const isPickup = ord.fulfillment_type === "PICKUP";
            const isDone = ord.status === "DELIVERED" || ord.status === "PICKED_UP" || ord.status === "CANCELLED";
            const isBusy = busyId === ord.order_id;
            return (
              <View
                key={ord.order_id}
                style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, borderWidth: 1, borderColor: "#E2E8F0", gap: 8 }}
              >
                <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
                  <Text style={{ fontWeight: "700", fontSize: 15, color: theme.textPrimary }}>{ord.order_number}</Text>
                  <Text style={{ fontSize: 11, fontWeight: "700", color: theme.primary }}>{ord.status.replace(/_/g, " ")}</Text>
                </View>

                <Text style={{ fontSize: 12, color: "#475569" }}>
                  {ord.customer_name} ({ord.customer_phone}) • {isPickup ? "Shop Counter Pickup" : `Deliver: ${ord.delivery_address}`}
                </Text>
                <Text style={{ fontSize: 12, color: "#64748B" }}>
                  Payment: {ord.payment_method === "PAY_ONLINE" ? "Paid Online" : ord.payment_status.replace(/_/g, " ")}
                  {ord.invoice_number ? ` • Inv: ${ord.invoice_number}` : ""}
                </Text>

                {ord.lines.map((ln) => (
                  <Text key={ln.item_id} style={{ fontSize: 12, color: "#0F172A" }}>
                    • {ln.name} × {formatMilliQty(ln.qty_milli, ln.uom)} — {formatPaiseINR(ln.line_total_paise)}
                  </Text>
                ))}

                <Text style={{ fontSize: 16, fontWeight: "800", color: theme.primary }}>
                  Total: {formatPaiseINR(ord.final_total_paise || ord.estimated_total_paise)}
                </Text>

                {!isDone && (
                  <View style={{ gap: 8, paddingTop: 6, borderTopWidth: 1, borderTopColor: "#F1F5F9" }}>
                    {!ord.invoice_id && showOfferFor[ord.order_id] && (
                      <View style={{ flexDirection: "row", gap: 8 }}>
                        <TextInput
                          value={extraDiscRs[ord.order_id] ?? "0"}
                          onChangeText={(v) => setExtraDiscRs((p) => ({ ...p, [ord.order_id]: v }))}
                          keyboardType="numeric"
                          placeholder="Offer Discount (INR)"
                          style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                        />
                        <TextInput
                          value={discNotes[ord.order_id] ?? ""}
                          onChangeText={(v) => setDiscNotes((p) => ({ ...p, [ord.order_id]: v }))}
                          placeholder="Offer note"
                          style={{ flex: 2, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                        />
                      </View>
                    )}

                    <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
                      {!ord.invoice_id && (
                        <>
                          <TouchableOpacity
                            disabled={isBusy}
                            onPress={() => void generateInvoice(ord, true)}
                            style={{ backgroundColor: "#15803D", paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 }}
                          >
                            <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>
                              {isPickup ? "1-Tap Invoice & Picked Up" : "1-Tap Invoice & Delivered"}
                            </Text>
                          </TouchableOpacity>
                          <TouchableOpacity
                            disabled={isBusy}
                            onPress={() => void generateInvoice(ord, false)}
                            style={{ backgroundColor: theme.primary, paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 }}
                          >
                            <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>Invoice Only</Text>
                          </TouchableOpacity>
                          <TouchableOpacity
                            onPress={() => setShowOfferFor((p) => ({ ...p, [ord.order_id]: !p[ord.order_id] }))}
                            style={{ backgroundColor: "#F1F5F9", paddingHorizontal: 10, paddingVertical: 8, borderRadius: 6 }}
                          >
                            <Text style={{ fontWeight: "700", fontSize: 12, color: "#334155" }}>
                              {showOfferFor[ord.order_id] ? "Hide Offer" : "+ Offer"}
                            </Text>
                          </TouchableOpacity>
                          <TouchableOpacity
                            disabled={isBusy}
                            onPress={() =>
                              Alert.alert("Cancel Order", `Cancel ${ord.order_number}?`, [
                                { text: "Keep", style: "cancel" },
                                { text: "Cancel Order", style: "destructive", onPress: () => void changeStatus(ord, "CANCELLED") }
                              ])
                            }
                            style={{ backgroundColor: "#FEE2E2", paddingHorizontal: 10, paddingVertical: 8, borderRadius: 6 }}
                          >
                            <Text style={{ color: "#B91C1C", fontWeight: "700", fontSize: 12 }}>Cancel</Text>
                          </TouchableOpacity>
                        </>
                      )}
                      {ord.invoice_id && ord.status === "INVOICED" && (
                        <TouchableOpacity
                          disabled={isBusy}
                          onPress={() => void changeStatus(ord, isPickup ? "READY_FOR_PICKUP" : "OUT_FOR_DELIVERY")}
                          style={{ backgroundColor: "#2563EB", paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 }}
                        >
                          <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>
                            {isPickup ? "Ready for Pickup" : "Out for Delivery"}
                          </Text>
                        </TouchableOpacity>
                      )}
                      {ord.invoice_id && (
                        <TouchableOpacity
                          disabled={isBusy}
                          onPress={() => void changeStatus(ord, isPickup ? "PICKED_UP" : "DELIVERED")}
                          style={{ backgroundColor: "#15803D", paddingHorizontal: 12, paddingVertical: 8, borderRadius: 6 }}
                        >
                          <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>
                            {isPickup ? "Picked Up & Paid" : "Delivered & Paid"}
                          </Text>
                        </TouchableOpacity>
                      )}
                    </View>
                  </View>
                )}
              </View>
            );
          })}
        </View>
      )}
    </ScrollView>
  );
}
