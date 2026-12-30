import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ActivityIndicator, Image, KeyboardAvoidingView, Platform, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import {
  buildShopReorderCart,
  computeCartTotalsPaise,
  computeItemOfferDiscountPaise,
  formatItemOfferLabel,
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  phonesMatch,
  type AuthSession,
  type CustomerOrder,
  type PaymentConfig,
  type PublicShopItem,
  type PublicShopSummary
} from "@khata/shared-types";

interface CartRow {
  item: PublicShopItem;
  qtyMilli: number;
  discountPaise: number;
}

const STATUS_LABELS: Record<string, { label: string; bg: string; fg: string }> = {
  PLACED: { label: "Order Placed", bg: "#EFF6FF", fg: "#1D4ED8" },
  PACKING: { label: "Gathering Items", bg: "#FEF3C7", fg: "#92400E" },
  INVOICED: { label: "Invoice Generated", bg: "#F5F3FF", fg: "#6D28D9" },
  OUT_FOR_DELIVERY: { label: "Out for Delivery", bg: "#DBEAFE", fg: "#0369A1" },
  READY_FOR_PICKUP: { label: "Ready for Pickup", bg: "#FEF3C7", fg: "#B45309" },
  DELIVERED: { label: "Delivered", bg: "#DCFCE7", fg: "#166534" },
  PICKED_UP: { label: "Picked Up", bg: "#DCFCE7", fg: "#166534" },
  CANCELLED: { label: "Cancelled", bg: "#FEE2E2", fg: "#991B1B" }
};

export function CustomerShopScreen({
  api,
  session,
  onSignOut
}: {
  api: ErpApiClient;
  session: AuthSession;
  onSignOut: () => void;
}) {
  const [tab, setTab] = useState<"SHOPS" | "ORDERS">("SHOPS");
  const [postalFilter, setPostalFilter] = useState(session.user_postal_code || "");
  const [searchQuery, setSearchQuery] = useState("");
  const [shops, setShops] = useState<PublicShopSummary[]>([]);
  const [selectedShop, setSelectedShop] = useState<PublicShopSummary | null>(null);
  const [shopItems, setShopItems] = useState<PublicShopItem[]>([]);
  const [itemFilter, setItemFilter] = useState("");
  const [cart, setCart] = useState<CartRow[]>([]);
  const [orders, setOrders] = useState<CustomerOrder[]>([]);
  const [fulfillmentType, setFulfillmentType] = useState<"DELIVERY" | "PICKUP">("DELIVERY");
  const [paymentMethod, setPaymentMethod] = useState<"PAY_ON_DELIVERY" | "PAY_ONLINE">("PAY_ON_DELIVERY");
  const [onlineRef, setOnlineRef] = useState("");
  const [customerName, setCustomerName] = useState(session.user_name || session.user_email || "");
  const [customerPhone, setCustomerPhone] = useState(session.user_phone || "");
  const [verifiedPhones, setVerifiedPhones] = useState<string[]>(session.user_verified_phones || []);
  const [otpPanelOpen, setOtpPanelOpen] = useState(false);
  const [otpInput, setOtpInput] = useState("");
  const [otpHint, setOtpHint] = useState("");
  const [otpBusy, setOtpBusy] = useState(false);
  const [paymentConfig, setPaymentConfig] = useState<PaymentConfig | null>(null);
  const [deliveryAddress, setDeliveryAddress] = useState(
    session.user_address || [session.user_city, session.user_postal_code].filter(Boolean).join(", ")
  );
  const [busy, setBusy] = useState(false);
  const [statusMsg, setStatusMsg] = useState("");

  const loadShops = useCallback(async (pinOverride?: string, queryOverride?: string) => {
    setBusy(true);
    try {
      const pin = (pinOverride ?? postalFilter).trim();
      const q = (queryOverride ?? searchQuery).trim();
      const res = await api.listMarketplaceShops({
        postal_code: pin || undefined,
        q: q || undefined
      });
      setShops(res.shops || []);
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Failed to load nearby shops");
    } finally {
      setBusy(false);
    }
  }, [api, postalFilter, searchQuery]);

  const loadOrders = useCallback(async () => {
    try {
      const res = await api.listMyMarketplaceOrders();
      setOrders(res.orders || []);
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Could not refresh your orders.");
    }
  }, [api]);

  useEffect(() => {
    const t = setTimeout(() => {
      void loadShops(postalFilter, searchQuery);
    }, 350);
    return () => clearTimeout(t);
  }, [postalFilter, searchQuery, loadShops]);

  useEffect(() => {
    void loadOrders();
    void api
      .getMarketplacePaymentConfig()
      .then((cfg) => setPaymentConfig(cfg))
      .catch(() => {
        // ignore if offline
      });
  }, [loadOrders, api]);

  async function handleReorder(ord: CustomerOrder) {
    setBusy(true);
    setStatusMsg("");
    try {
      const res = await api.listShopItems(ord.tenant_code);
      const live = res.items || [];
      const existingShop =
        shops.find((s) => s.tenant_code === ord.tenant_code || s.tenant_id === ord.tenant_id) ||
        ({
          tenant_id: ord.tenant_id,
          tenant_code: ord.tenant_code,
          company_name: ord.company_name,
          state_code: "27",
          branches: ord.branch_id ? [{ branch_id: ord.branch_id, name: "Main Branch", state_code: "27" }] : []
        } as PublicShopSummary);
      const nextCart = buildShopReorderCart(live, ord.lines);
      setSelectedShop(existingShop);
      setShopItems(live);
      setCart(nextCart);
      if (ord.delivery_address && ord.fulfillment_type === "DELIVERY") {
        setFulfillmentType("DELIVERY");
        setDeliveryAddress(ord.delivery_address);
      } else if (ord.fulfillment_type === "PICKUP") {
        setFulfillmentType("PICKUP");
      }
      setTab("SHOPS");
      setStatusMsg(
        nextCart.length > 0
          ? `Loaded ${nextCart.length} item(s) from ${ord.order_number} into your cart.`
          : `Opened ${ord.company_name}, but items from ${ord.order_number} are out of stock.`
      );
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Could not load shop items for reorder");
    } finally {
      setBusy(false);
    }
  }

  async function selectShop(shop: PublicShopSummary) {
    setSelectedShop(shop);
    setCart([]);
    setStatusMsg("");
    try {
      const res = await api.listShopItems(shop.tenant_code);
      setShopItems(res.items || []);
    } catch (err) {
      setShopItems([]);
      setStatusMsg(err instanceof Error ? err.message : "Failed to load shop items");
    }
  }

  function addToCart(it: PublicShopItem) {
    if (it.current_stock_milli <= 0) return;
    const firstQty = Math.min(it.current_stock_milli, 1000);
    setCart((prev) => {
      const idx = prev.findIndex((c) => c.item.item_id === it.item_id);
      if (idx >= 0) {
        const copy = [...prev];
        if (copy[idx].qtyMilli >= it.current_stock_milli) return prev;
        const nextQty = Math.min(it.current_stock_milli, copy[idx].qtyMilli + 1000);
        copy[idx] = {
          ...copy[idx],
          qtyMilli: nextQty,
          discountPaise: computeItemOfferDiscountPaise(it, nextQty)
        };
        return copy;
      }
      return [...prev, { item: it, qtyMilli: firstQty, discountPaise: computeItemOfferDiscountPaise(it, firstQty) }];
    });
  }

  const cartTotals = useMemo(() => {
    return computeCartTotalsPaise({
      lines: cart.map((c) => ({
        qtyMilli: c.qtyMilli,
        unitPricePaise: c.item.selling_price_paise,
        discountPaise: c.discountPaise,
        gstRateBps: c.item.gst_rate_bps,
        cessBps: c.item.cess_bps,
        taxInclusive: c.item.tax_inclusive,
        taxCategory: c.item.tax_category
      })),
      enableRoundOff: true
    });
  }, [cart]);

  const visibleItems = useMemo(() => {
    const q = itemFilter.trim().toLowerCase();
    return shopItems.filter((it) => !q || it.name.toLowerCase().includes(q) || it.sku.toLowerCase().includes(q));
  }, [shopItems, itemFilter]);

  const isCurrentPhoneVerified = useMemo(
    () => verifiedPhones.some((vp) => phonesMatch(vp, customerPhone)),
    [verifiedPhones, customerPhone]
  );

  useEffect(() => {
    const digits = customerPhone.replace(/\D/g, "");
    if (digits.length < 8) return;
    const t = setTimeout(() => {
      void api
        .getMarketplacePhoneStatus(customerPhone)
        .then((res) => {
          if (res.verified_phones) setVerifiedPhones(res.verified_phones);
        })
        .catch(() => {
          // ignore
        });
    }, 350);
    return () => clearTimeout(t);
  }, [customerPhone, api]);

  async function requestOtp() {
    const digits = customerPhone.replace(/\D/g, "");
    if (digits.length < 8 || digits.length > 15) {
      setStatusMsg("Enter a valid 8 to 15 digit phone number first.");
      return;
    }
    setOtpBusy(true);
    setStatusMsg("");
    try {
      const res = await api.sendMarketplacePhoneOTP(customerPhone.trim());
      setOtpPanelOpen(true);
      setOtpInput("");
      setOtpHint(
        res.dev_otp
          ? `OTP sent to ${res.phone}. (Dev OTP: ${res.dev_otp})`
          : `OTP sent via SMS to ${res.phone}.`
      );
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Failed to send OTP");
    } finally {
      setOtpBusy(false);
    }
  }

  async function verifyOtp() {
    if (!otpInput.trim()) {
      setStatusMsg("Enter the 6-digit OTP.");
      return;
    }
    setOtpBusy(true);
    setStatusMsg("");
    try {
      const res = await api.verifyMarketplacePhoneOTP(customerPhone.trim(), otpInput.trim());
      setVerifiedPhones(res.verified_phones || [res.phone]);
      setOtpPanelOpen(false);
      setOtpInput("");
      setOtpHint("");
      setStatusMsg(`Phone ${res.phone} verified!`);
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "OTP verification failed");
    } finally {
      setOtpBusy(false);
    }
  }

  async function placeOrder() {
    if (!selectedShop || cart.length === 0) return;
    const digits = customerPhone.replace(/\D/g, "");
    if (digits.length < 8 || digits.length > 15) {
      setStatusMsg("Enter a valid 8 to 15 digit phone number.");
      return;
    }
    if (!isCurrentPhoneVerified) {
      await requestOtp();
      setStatusMsg("First-time purchase requires phone OTP verification. Enter the OTP below.");
      return;
    }
    if (fulfillmentType === "DELIVERY" && !deliveryAddress.trim()) {
      setStatusMsg("Please enter a doorstep delivery address.");
      return;
    }
    setBusy(true);
    setStatusMsg("");
    try {
      const manualRef =
        paymentMethod === "PAY_ONLINE" && !paymentConfig?.enabled
          ? onlineRef.trim() || `UPI-${Date.now().toString(36).toUpperCase()}`
          : undefined;
      const ord = await api.placeMarketplaceOrder(
        {
          tenant_code: selectedShop.tenant_code,
          branch_id: cart[0]?.item.branch_id || selectedShop.branches[0]?.branch_id,
          customer_name: customerName.trim() || "Customer",
          customer_phone: customerPhone.trim(),
          customer_email: session.user_email,
          postal_code: postalFilter.trim() || undefined,
          delivery_address: fulfillmentType === "DELIVERY" ? deliveryAddress.trim() : "Customer Counter Pickup",
          fulfillment_type: fulfillmentType,
          payment_method: paymentMethod,
          online_payment_ref: manualRef,
          items: cart.map((c) => ({ item_id: c.item.item_id, qty_milli: c.qtyMilli }))
        },
        generateIdempotencyKey("mcord")
      );
      setCart([]);
      setOnlineRef("");
      if (ord.payment_session) {
        setStatusMsg(
          `Order ${ord.order_number} created (${ord.payment_session.provider} session ready). Complete online payment and tap Verify Payment in My Orders.`
        );
      } else {
        setStatusMsg(`Order ${ord.order_number} placed at ${selectedShop.company_name}!`);
      }
      setTab("ORDERS");
      void loadOrders();
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to place order";
      if (msg.includes("PHONE_VERIFICATION_REQUIRED")) {
        await requestOtp();
      } else {
        setStatusMsg(msg);
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <KeyboardAvoidingView style={{ flex: 1, backgroundColor: "#F8FAFC" }} behavior={Platform.OS === "ios" ? "padding" : undefined}>
      <ScrollView keyboardShouldPersistTaps="handled" style={{ flex: 1, padding: 14 }}>
        <View style={{ backgroundColor: "#0F172A", padding: 14, borderRadius: 12, marginBottom: 12 }}>
          <Text style={{ color: "#FFF", fontSize: 18, fontWeight: "700" }}>Nearby Shops</Text>
          <Text style={{ color: "#CBD5E1", fontSize: 12 }}>
            {session.user_name || session.user_email || "Customer"}
            {postalFilter ? ` • PIN ${postalFilter}` : ""}
          </Text>
        </View>

        {busy && (
          <View style={{ flexDirection: "row", alignItems: "center", gap: 8, marginBottom: 10 }}>
            <ActivityIndicator size="small" color="#0F766E" />
            <Text style={{ color: "#0F766E", fontSize: 12, fontWeight: "600" }}>Loading...</Text>
          </View>
        )}

        {statusMsg ? (
          <View style={{ backgroundColor: "#F0FDF4", borderWidth: 1, borderColor: "#BBF7D0", padding: 10, borderRadius: 8, marginBottom: 12 }}>
            <Text style={{ color: "#166534", fontSize: 12, fontWeight: "600" }}>{statusMsg}</Text>
          </View>
        ) : null}

        {tab === "SHOPS" ? (
          <View style={{ gap: 12, paddingBottom: 24 }}>
            <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, gap: 8, borderWidth: 1, borderColor: "#E2E8F0" }}>
              <Text style={{ fontSize: 12, fontWeight: "700", color: "#334155" }}>Find Shops Near Your Locality</Text>
              <View style={{ flexDirection: "row", gap: 8 }}>
                <TextInput
                  value={postalFilter}
                  onChangeText={setPostalFilter}
                  keyboardType="numeric"
                  placeholder="PIN / ZIP Code"
                  style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
                <TextInput
                  value={searchQuery}
                  onChangeText={setSearchQuery}
                  placeholder="Search shop name..."
                  style={{ flex: 2, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />
              </View>
              <TouchableOpacity
                onPress={() => void loadShops()}
                disabled={busy}
                style={{ backgroundColor: "#0F766E", padding: 10, borderRadius: 8, alignItems: "center" }}
              >
                <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Searching..." : "Search Nearby Shops"}</Text>
              </TouchableOpacity>
            </View>

            {!selectedShop &&
              shops.map((shop) => {
                const shopImg = shop.shop_image_url || shop.logo_light_url;
                return (
                  <TouchableOpacity
                    key={shop.tenant_id}
                    onPress={() => void selectShop(shop)}
                    style={{
                      backgroundColor: "#FFF",
                      padding: 12,
                      borderRadius: 10,
                      borderWidth: 1.5,
                      borderColor: "#E2E8F0",
                      gap: 6
                    }}
                  >
                    {shopImg ? (
                      <Image
                        source={{ uri: shopImg }}
                        style={{ width: "100%", height: 110, borderRadius: 8, backgroundColor: "#F1F5F9" }}
                        resizeMode="cover"
                      />
                    ) : null}
                    <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
                      <Text style={{ fontSize: 16, fontWeight: "700", color: "#0F172A" }}>{shop.company_name}</Text>
                      <Text style={{ fontSize: 11, fontWeight: "700", color: shop.locality_match === "EXACT_PIN" ? "#15803D" : "#0369A1" }}>
                        {shop.locality_match === "EXACT_PIN"
                          ? "In Your PIN"
                          : shop.locality_match === "SAME_PIN_PREFIX"
                            ? "Nearby Area"
                            : "Open Shop"}
                      </Text>
                    </View>
                    <Text style={{ fontSize: 12, color: "#64748B", marginTop: 2 }}>
                      {shop.address || `State ${shop.state_code}`}
                      {shop.postal_code ? ` • PIN ${shop.postal_code}` : ""}
                    </Text>
                  </TouchableOpacity>
                );
              })}

            {shops.length === 0 && !busy && (
              <View style={{ backgroundColor: "#FFF", padding: 14, borderRadius: 10 }}>
                <Text style={{ color: "#64748B", fontSize: 13 }}>
                  No active shops found for this locality yet. Try clearing the PIN filter or searching again.
                </Text>
              </View>
            )}

            {selectedShop && (
              <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, gap: 10, borderWidth: 1, borderColor: "#CBD5E1" }}>
                <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", gap: 8 }}>
                  <Text style={{ fontSize: 16, fontWeight: "700", color: "#0F172A", flex: 1 }}>
                    {selectedShop.company_name} — Available Items
                  </Text>
                  <TouchableOpacity
                    onPress={() => {
                      setSelectedShop(null);
                      setCart([]);
                    }}
                    style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
                  >
                    <Text style={{ fontSize: 11, fontWeight: "700", color: "#1E293B" }}>← All Shops</Text>
                  </TouchableOpacity>
                </View>
                <TextInput
                  value={itemFilter}
                  onChangeText={setItemFilter}
                  placeholder="Search items in shop..."
                  style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                />

                {visibleItems.map((it) => {
                  const out = it.current_stock_milli <= 0;
                  const offer = formatItemOfferLabel(it);
                  return (
                    <View
                      key={it.item_id}
                      style={{
                        flexDirection: "row",
                        justifyContent: "space-between",
                        alignItems: "center",
                        paddingVertical: 8,
                        borderBottomWidth: 1,
                        borderBottomColor: "#F1F5F9"
                      }}
                    >
                      <View style={{ flex: 1, flexDirection: "row", alignItems: "center", gap: 8, paddingRight: 8 }}>
                        {it.image_url ? (
                          <Image
                            source={{ uri: it.image_url }}
                            style={{ width: 42, height: 42, borderRadius: 6, backgroundColor: "#F1F5F9" }}
                            resizeMode="cover"
                          />
                        ) : null}
                        <View style={{ flex: 1 }}>
                          <Text style={{ fontWeight: "700", color: "#0F172A" }}>{it.name}</Text>
                          <Text style={{ fontSize: 12, color: "#64748B" }}>
                            {formatPaiseINR(it.selling_price_paise)} • Stock: {out ? "Out" : formatMilliQty(it.current_stock_milli, it.uom)}
                          </Text>
                          {offer ? <Text style={{ fontSize: 11, color: "#B45309", fontWeight: "600" }}>{offer}</Text> : null}
                        </View>
                      </View>
                      <TouchableOpacity
                        disabled={out}
                        onPress={() => addToCart(it)}
                        style={{
                          backgroundColor: out ? "#CBD5E1" : "#0F766E",
                          paddingHorizontal: 12,
                          paddingVertical: 7,
                          borderRadius: 6
                        }}
                      >
                        <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>{out ? "Out" : "+ Add"}</Text>
                      </TouchableOpacity>
                    </View>
                  );
                })}

                {cart.length > 0 && (
                  <View style={{ gap: 8, paddingTop: 8, borderTopWidth: 1, borderTopColor: "#CBD5E1" }}>
                    <Text style={{ fontWeight: "700", fontSize: 15 }}>Your Order ({cart.length} item types)</Text>
                    {cart.map((c, idx) => (
                      <View key={c.item.item_id} style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
                        <Text style={{ flex: 1 }}>
                          {c.item.name} ({formatMilliQty(c.qtyMilli, c.item.uom)})
                        </Text>
                        <View style={{ flexDirection: "row", gap: 6, alignItems: "center" }}>
                          <TouchableOpacity
                            onPress={() =>
                              setCart((prev) =>
                                prev
                                  .map((row, i) => {
                                    if (i !== idx) return row;
                                    const nq = row.qtyMilli - 1000;
                                    return nq <= 0
                                      ? null
                                      : { ...row, qtyMilli: nq, discountPaise: computeItemOfferDiscountPaise(row.item, nq) };
                                  })
                                  .filter((x): x is CartRow => x !== null)
                              )
                            }
                            style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 8, paddingVertical: 4, borderRadius: 4 }}
                          >
                            <Text>-</Text>
                          </TouchableOpacity>
                          <TouchableOpacity
                            onPress={() => addToCart(c.item)}
                            style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 8, paddingVertical: 4, borderRadius: 4 }}
                          >
                            <Text>+</Text>
                          </TouchableOpacity>
                        </View>
                      </View>
                    ))}

                    <View style={{ flexDirection: "row", gap: 8, marginTop: 4 }}>
                      <TouchableOpacity
                        onPress={() => setFulfillmentType("DELIVERY")}
                        style={{
                          flex: 1,
                          padding: 8,
                          borderRadius: 6,
                          alignItems: "center",
                          backgroundColor: fulfillmentType === "DELIVERY" ? "#0F766E" : "#E2E8F0"
                        }}
                      >
                        <Text style={{ color: fulfillmentType === "DELIVERY" ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 12 }}>
                          Doorstep Delivery
                        </Text>
                      </TouchableOpacity>
                      <TouchableOpacity
                        onPress={() => setFulfillmentType("PICKUP")}
                        style={{
                          flex: 1,
                          padding: 8,
                          borderRadius: 6,
                          alignItems: "center",
                          backgroundColor: fulfillmentType === "PICKUP" ? "#0F766E" : "#E2E8F0"
                        }}
                      >
                        <Text style={{ color: fulfillmentType === "PICKUP" ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 12 }}>
                          Pick Up at Shop
                        </Text>
                      </TouchableOpacity>
                    </View>

                    <View style={{ flexDirection: "row", gap: 8 }}>
                      <TouchableOpacity
                        onPress={() => setPaymentMethod("PAY_ON_DELIVERY")}
                        style={{
                          flex: 1,
                          padding: 8,
                          borderRadius: 6,
                          alignItems: "center",
                          backgroundColor: paymentMethod === "PAY_ON_DELIVERY" ? "#1E293B" : "#E2E8F0"
                        }}
                      >
                        <Text style={{ color: paymentMethod === "PAY_ON_DELIVERY" ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 12 }}>
                          Pay on Delivery/Pickup
                        </Text>
                      </TouchableOpacity>
                      <TouchableOpacity
                        onPress={() => setPaymentMethod("PAY_ONLINE")}
                        style={{
                          flex: 1,
                          padding: 8,
                          borderRadius: 6,
                          alignItems: "center",
                          backgroundColor: paymentMethod === "PAY_ONLINE" ? "#1E293B" : "#E2E8F0"
                        }}
                      >
                        <Text style={{ color: paymentMethod === "PAY_ONLINE" ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 12 }}>
                          Pay Online (UPI)
                        </Text>
                      </TouchableOpacity>
                    </View>

                    <TextInput
                      value={customerName}
                      onChangeText={setCustomerName}
                      placeholder="Your Name *"
                      style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                    />
                    <View style={{ flexDirection: "row", gap: 8, alignItems: "center" }}>
                      <TextInput
                        value={customerPhone}
                        onChangeText={(v) => {
                          setCustomerPhone(v);
                          setOtpPanelOpen(false);
                          setOtpHint("");
                        }}
                        keyboardType="phone-pad"
                        placeholder="Phone *"
                        style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                      />
                      {isCurrentPhoneVerified ? (
                        <Text style={{ backgroundColor: "#DCFCE7", color: "#166534", fontSize: 11, fontWeight: "700", paddingHorizontal: 8, paddingVertical: 6, borderRadius: 6 }}>
                          ✓ Verified
                        </Text>
                      ) : (
                        <TouchableOpacity
                          disabled={otpBusy}
                          onPress={() => void requestOtp()}
                          style={{ backgroundColor: "#FEF3C7", borderWidth: 1, borderColor: "#F59E0B", paddingHorizontal: 10, paddingVertical: 8, borderRadius: 6 }}
                        >
                          <Text style={{ color: "#92400E", fontWeight: "700", fontSize: 11 }}>
                            {otpBusy ? "Sending..." : otpPanelOpen ? "Resend OTP" : "Verify OTP"}
                          </Text>
                        </TouchableOpacity>
                      )}
                    </View>
                    {otpPanelOpen && !isCurrentPhoneVerified && (
                      <View style={{ backgroundColor: "#FFFBEB", borderWidth: 1, borderColor: "#FDE68A", padding: 10, borderRadius: 8, gap: 6 }}>
                        <Text style={{ fontSize: 12, fontWeight: "700", color: "#92400E" }}>Enter Phone OTP</Text>
                        {otpHint ? <Text style={{ fontSize: 11, color: "#78350F" }}>{otpHint}</Text> : null}
                        <View style={{ flexDirection: "row", gap: 8, alignItems: "center" }}>
                          <TextInput
                            value={otpInput}
                            onChangeText={(v) => setOtpInput(v.replace(/\D/g, ""))}
                            keyboardType="number-pad"
                            maxLength={6}
                            placeholder="6-digit OTP"
                            style={{ flex: 1, borderWidth: 1, borderColor: "#F59E0B", backgroundColor: "#FFF", borderRadius: 6, padding: 8, fontWeight: "700" }}
                          />
                          <TouchableOpacity
                            disabled={otpBusy || otpInput.length < 4}
                            onPress={() => void verifyOtp()}
                            style={{ backgroundColor: "#0F766E", paddingHorizontal: 12, paddingVertical: 9, borderRadius: 6 }}
                          >
                            <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>
                              {otpBusy ? "..." : "Confirm OTP"}
                            </Text>
                          </TouchableOpacity>
                        </View>
                      </View>
                    )}
                    {fulfillmentType === "DELIVERY" && (
                      <TextInput
                        value={deliveryAddress}
                        onChangeText={setDeliveryAddress}
                        placeholder="Doorstep Delivery Address *"
                        style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                      />
                    )}
                    {paymentMethod === "PAY_ONLINE" &&
                      (paymentConfig?.enabled ? (
                        <Text style={{ fontSize: 12, color: "#1E3A8A", backgroundColor: "#EFF6FF", padding: 8, borderRadius: 6 }}>
                          Gateway active: {paymentConfig.provider.toUpperCase()} ({paymentConfig.mode || "sandbox"})
                        </Text>
                      ) : (
                        <TextInput
                          value={onlineRef}
                          onChangeText={setOnlineRef}
                          placeholder="UPI Ref (optional)"
                          style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
                        />
                      ))}

                    <Text style={{ fontSize: 16, fontWeight: "800", color: "#0F172A" }}>
                      Est. Total: {formatPaiseINR(cartTotals.grand)}
                    </Text>
                    <TouchableOpacity
                      disabled={busy}
                      onPress={() => void placeOrder()}
                      style={{ backgroundColor: "#0F766E", padding: 12, borderRadius: 8, alignItems: "center" }}
                    >
                      <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Placing..." : "Place Order"}</Text>
                    </TouchableOpacity>
                  </View>
                )}
              </View>
            )}
          </View>
        ) : (
          <View style={{ gap: 10, paddingBottom: 24 }}>
            <TouchableOpacity
              onPress={() => void loadOrders()}
              style={{ backgroundColor: "#E2E8F0", padding: 10, borderRadius: 8, alignItems: "center" }}
            >
              <Text style={{ fontWeight: "700", color: "#0F172A" }}>Refresh Orders</Text>
            </TouchableOpacity>
            {orders.map((ord) => {
              const st = STATUS_LABELS[ord.status] || { label: ord.status, bg: "#F1F5F9", fg: "#334155" };
              return (
                <View key={ord.order_id} style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, borderWidth: 1, borderColor: "#E2E8F0" }}>
                  <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
                    <Text style={{ fontWeight: "700", fontSize: 15 }}>
                      {ord.company_name} • {ord.order_number}
                    </Text>
                    <Text style={{ backgroundColor: st.bg, color: st.fg, fontSize: 11, fontWeight: "700", paddingHorizontal: 8, paddingVertical: 3, borderRadius: 6 }}>
                      {st.label}
                    </Text>
                  </View>
                  <Text style={{ fontSize: 12, color: "#64748B", marginTop: 4 }}>
                    {ord.fulfillment_type === "PICKUP" ? "Shop Pickup" : `Delivery: ${ord.delivery_address}`}
                    {ord.invoice_number ? ` • Inv: ${ord.invoice_number}` : ""}
                  </Text>
                  {(ord.extra_discount_paise || 0) > 0 && (
                    <Text style={{ fontSize: 12, color: "#15803D", fontWeight: "700", marginTop: 2 }}>
                      Shop Discount: -{formatPaiseINR(ord.extra_discount_paise || 0)}
                    </Text>
                  )}
                  <Text style={{ fontSize: 15, fontWeight: "800", marginTop: 4 }}>
                    Total: {formatPaiseINR(ord.final_total_paise || ord.estimated_total_paise)}
                  </Text>
                  <TouchableOpacity
                    disabled={busy}
                    onPress={() => void handleReorder(ord)}
                    style={{ marginTop: 8, backgroundColor: "#F0FDFA", borderWidth: 1, borderColor: "#0F766E", padding: 7, borderRadius: 6, alignItems: "center" }}
                  >
                    <Text style={{ color: "#0F766E", fontWeight: "700", fontSize: 12 }}>1-Tap Reorder Same Items</Text>
                  </TouchableOpacity>
                  {ord.payment_status === "PAYMENT_FAILED" && (
                    <View style={{ marginTop: 8, backgroundColor: "#FEF2F2", borderWidth: 1, borderColor: "#FECACA", padding: 8, borderRadius: 6, gap: 3 }}>
                      <Text style={{ color: "#991B1B", fontWeight: "700", fontSize: 12 }}>
                        Payment Failed{ord.payment_failure_source ? ` (${ord.payment_failure_source})` : ""}
                      </Text>
                      {ord.payment_failure_reason ? (
                        <Text style={{ color: "#7F1D1D", fontSize: 12 }}>
                          {ord.payment_failure_reason}
                          {ord.payment_failure_code ? ` [${ord.payment_failure_code}]` : ""}
                        </Text>
                      ) : null}
                    </View>
                  )}
                  {(ord.payment_status === "PENDING_ONLINE" || ord.payment_status === "PAYMENT_FAILED") &&
                  ord.payment_method === "PAY_ONLINE" &&
                  ord.status !== "CANCELLED" ? (
                    <View style={{ marginTop: 8, flexDirection: "row", gap: 8 }}>
                      {paymentConfig?.enabled ? (
                        <TouchableOpacity
                          onPress={async () => {
                            try {
                              const retried = await api.retryMarketplaceOrderPayment(ord.order_id);
                              setStatusMsg(
                                `New ${retried.payment_session.provider} session (${retried.payment_session.gateway_order_id}) ready for ${ord.order_number}.`
                              );
                            } catch (err) {
                              setStatusMsg(err instanceof Error ? err.message : "Could not initialize retry session.");
                            } finally {
                              void loadOrders();
                            }
                          }}
                          style={{ flex: 1, backgroundColor: "#0F766E", padding: 8, borderRadius: 6, alignItems: "center" }}
                        >
                          <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>Retry Payment</Text>
                        </TouchableOpacity>
                      ) : null}
                      {ord.gateway_order_id ? (
                        <TouchableOpacity
                          onPress={async () => {
                            try {
                              await api.verifyMarketplacePayment({
                                order_id: ord.order_id,
                                gateway_order_id: ord.gateway_order_id!
                              });
                              setStatusMsg(`Payment verified for ${ord.order_number}!`);
                            } catch (err) {
                              setStatusMsg(err instanceof Error ? err.message : "Payment still pending.");
                            } finally {
                              void loadOrders();
                            }
                          }}
                          style={{ flex: 1, backgroundColor: "#FEF3C7", padding: 8, borderRadius: 6, alignItems: "center" }}
                        >
                          <Text style={{ color: "#92400E", fontWeight: "700", fontSize: 12 }}>Verify Payment Status</Text>
                        </TouchableOpacity>
                      ) : null}
                    </View>
                  ) : null}
                </View>
              );
            })}
            {orders.length === 0 && (
              <View style={{ backgroundColor: "#FFF", padding: 14, borderRadius: 10 }}>
                <Text style={{ color: "#64748B" }}>No orders placed yet. Browse nearby shops to order!</Text>
              </View>
            )}
          </View>
        )}
      </ScrollView>

      <View style={{ flexDirection: "row", borderTopWidth: 1, borderTopColor: "#E2E8F0", backgroundColor: "#FFF" }}>
        {(["SHOPS", "ORDERS"] as const).map((t) => (
          <TouchableOpacity
            key={t}
            onPress={() => {
              setTab(t);
              if (t === "ORDERS") void loadOrders();
            }}
            style={{ flex: 1, paddingVertical: 12, alignItems: "center", backgroundColor: tab === t ? "#0F766E" : "#FFF" }}
          >
            <Text style={{ color: tab === t ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 12 }}>
              {t === "SHOPS" ? "NEARBY SHOPS" : `MY ORDERS (${orders.length})`}
            </Text>
          </TouchableOpacity>
        ))}
        <TouchableOpacity
          onPress={onSignOut}
          style={{ paddingHorizontal: 14, paddingVertical: 12, alignItems: "center", justifyContent: "center", backgroundColor: "#FEF2F2", borderLeftWidth: 1, borderLeftColor: "#E2E8F0" }}
        >
          <Text style={{ color: "#DC2626", fontWeight: "700", fontSize: 12 }}>Sign Out</Text>
        </TouchableOpacity>
      </View>
    </KeyboardAvoidingView>
  );
}
