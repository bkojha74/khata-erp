"use client";

import React, { useCallback, useEffect, useMemo, useState } from "react";
import { useRouter } from "next/navigation";
import {
  computeCartTotalsPaise,
  computeItemOfferDiscountPaise,
  formatItemOfferLabel,
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  phonesMatch,
  type CustomerOrder,
  type PublicShopItem,
  type PublicShopSummary
} from "@khata/shared-types";
import { useAuth } from "../../context/AuthContext";
import { detectBrowserLocation } from "../../lib/locationLookup";

interface ShopCartItem {
  item: PublicShopItem;
  qtyMilli: number;
  discountPaise: number;
}

const STATUS_BADGES: Record<string, { label: string; bg: string; fg: string }> = {
  PLACED: { label: "Order Placed", bg: "#EFF6FF", fg: "#1D4ED8" },
  PACKING: { label: "Gathering Items", bg: "#FEF3C7", fg: "#92400E" },
  INVOICED: { label: "Invoice Generated", bg: "#F5F3FF", fg: "#6D28D9" },
  OUT_FOR_DELIVERY: { label: "Out for Delivery", bg: "#DBEAFE", fg: "#0369A1" },
  READY_FOR_PICKUP: { label: "Ready for Pickup at Shop", bg: "#FEF3C7", fg: "#B45309" },
  DELIVERED: { label: "Delivered", bg: "#DCFCE7", fg: "#166534" },
  PICKED_UP: { label: "Picked Up from Shop", bg: "#DCFCE7", fg: "#166534" },
  CANCELLED: { label: "Cancelled", bg: "#FEE2E2", fg: "#991B1B" }
};

export default function CustomerShopPage() {
  const router = useRouter();
  const { api, session, setSession, authReady, logout } = useAuth();
  const [tab, setTab] = useState<"browse" | "orders">("browse");
  const [postalFilter, setPostalFilter] = useState("");
  const [shopSearch, setShopSearch] = useState("");
  const [shops, setShops] = useState<PublicShopSummary[]>([]);
  const [selectedShop, setSelectedShop] = useState<PublicShopSummary | null>(null);
  const [shopItems, setShopItems] = useState<PublicShopItem[]>([]);
  const [itemQuery, setItemQuery] = useState("");
  const [cart, setCart] = useState<ShopCartItem[]>([]);
  const [orders, setOrders] = useState<CustomerOrder[]>([]);
  const [loadingShops, setLoadingShops] = useState(false);
  const [loadingOrders, setLoadingOrders] = useState(false);
  const [locBusy, setLocBusy] = useState(false);

  // Checkout fields
  const [fulfillmentType, setFulfillmentType] = useState<"DELIVERY" | "PICKUP">("DELIVERY");
  const [paymentMethod, setPaymentMethod] = useState<"PAY_ON_DELIVERY" | "PAY_ONLINE">("PAY_ON_DELIVERY");
  const [onlineRef, setOnlineRef] = useState("");
  const [customerName, setCustomerName] = useState("");
  const [customerPhone, setCustomerPhone] = useState("");
  const [deliveryAddress, setDeliveryAddress] = useState("");
  const [verifiedPhones, setVerifiedPhones] = useState<string[]>([]);
  const [otpPanelOpen, setOtpPanelOpen] = useState(false);
  const [otpInput, setOtpInput] = useState("");
  const [otpBusy, setOtpBusy] = useState(false);
  const [otpHint, setOtpHint] = useState("");
  const [placing, setPlacing] = useState(false);
  const [msg, setMsg] = useState("");

  useEffect(() => {
    if (authReady && !session?.access_token) {
      router.replace("/login");
    }
  }, [authReady, session, router]);

  useEffect(() => {
    if (!session) return;
    if (session.user_postal_code && !postalFilter) setPostalFilter(session.user_postal_code);
    if (session.user_name && !customerName) setCustomerName(session.user_name);
    if (session.user_phone && !customerPhone) setCustomerPhone(session.user_phone);
    if (session.user_verified_phones?.length) {
      setVerifiedPhones((prev) => (prev.length > 0 ? prev : session.user_verified_phones || []));
    }
    if ((session.user_address || session.user_city) && !deliveryAddress) {
      setDeliveryAddress(session.user_address || [session.user_city, session.user_postal_code].filter(Boolean).join(", "));
    }
  }, [session, postalFilter, customerName, customerPhone, deliveryAddress]);

  const loadShops = useCallback(async (pinOverride?: string) => {
    setLoadingShops(true);
    try {
      const pin = pinOverride !== undefined ? pinOverride : postalFilter;
      const res = await api.listMarketplaceShops({ postal_code: pin.trim() || undefined, q: shopSearch.trim() || undefined });
      setShops(res.shops || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to load nearby shops");
    } finally {
      setLoadingShops(false);
    }
  }, [api, postalFilter, shopSearch]);

  const loadOrders = useCallback(async () => {
    if (!session?.access_token) return;
    setLoadingOrders(true);
    try {
      const res = await api.listMyMarketplaceOrders();
      setOrders(res.orders || []);
    } catch {
      // ignore if offline
    } finally {
      setLoadingOrders(false);
    }
  }, [api, session]);

  useEffect(() => {
    if (!authReady || !session?.access_token) return;
    void loadShops();
    void loadOrders();
  }, [authReady, session, loadShops, loadOrders]);

  async function selectShop(shop: PublicShopSummary) {
    setSelectedShop(shop);
    setCart([]);
    setMsg("");
    try {
      const res = await api.listShopItems(shop.tenant_code);
      setShopItems(res.items || []);
    } catch (err) {
      setShopItems([]);
      setMsg(err instanceof Error ? err.message : "Failed to load shop items");
    }
  }

  function addToCart(it: PublicShopItem) {
    if (it.current_stock_milli <= 0) return;
    setCart((prev) => {
      const idx = prev.findIndex((c) => c.item.item_id === it.item_id);
      if (idx >= 0) {
        const copy = [...prev];
        const nextQty = Math.min(it.current_stock_milli, copy[idx].qtyMilli + 1000);
        copy[idx] = {
          ...copy[idx],
          qtyMilli: nextQty,
          discountPaise: computeItemOfferDiscountPaise(it, nextQty)
        };
        return copy;
      }
      return [...prev, { item: it, qtyMilli: 1000, discountPaise: computeItemOfferDiscountPaise(it, 1000) }];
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

  const filteredItems = useMemo(() => {
    const q = itemQuery.trim().toLowerCase();
    return shopItems.filter(
      (it) => !q || it.name.toLowerCase().includes(q) || it.sku.toLowerCase().includes(q) || (it.category || "").toLowerCase().includes(q)
    );
  }, [shopItems, itemQuery]);

  const isCurrentPhoneVerified = useMemo(
    () => verifiedPhones.some((vp) => phonesMatch(vp, customerPhone)),
    [verifiedPhones, customerPhone]
  );

  useEffect(() => {
    if (!authReady || !session?.access_token) return;
    const digits = customerPhone.replace(/\D/g, "");
    if (digits.length < 8) return;
    const timer = window.setTimeout(() => {
      void api
        .getMarketplacePhoneStatus(customerPhone)
        .then((res) => {
          if (res.verified_phones) {
            setVerifiedPhones(res.verified_phones);
          }
        })
        .catch(() => {
          // ignore offline/transient check error
        });
    }, 350);
    return () => window.clearTimeout(timer);
  }, [authReady, session, customerPhone, api]);

  async function requestPhoneOtp() {
    const digits = customerPhone.replace(/\D/g, "");
    if (digits.length < 8 || digits.length > 15) {
      setMsg("Please enter a valid 8 to 15 digit phone number first.");
      return;
    }
    setOtpBusy(true);
    setMsg("");
    try {
      const res = await api.sendMarketplacePhoneOTP(customerPhone.trim());
      setOtpPanelOpen(true);
      setOtpInput("");
      setOtpHint(
        res.dev_otp
          ? `OTP sent via SMS to ${res.phone}. (Dev OTP: ${res.dev_otp})`
          : `OTP sent via SMS to ${res.phone}. Enter the 6-digit code below.`
      );
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to send OTP");
    } finally {
      setOtpBusy(false);
    }
  }

  async function confirmPhoneOtp() {
    if (!otpInput.trim()) {
      setMsg("Please enter the 6-digit OTP.");
      return;
    }
    setOtpBusy(true);
    setMsg("");
    try {
      const res = await api.verifyMarketplacePhoneOTP(customerPhone.trim(), otpInput.trim());
      const nextVerified = res.verified_phones || [res.phone];
      setVerifiedPhones(nextVerified);
      if (session) {
        setSession({ ...session, user_verified_phones: nextVerified });
      }
      setOtpPanelOpen(false);
      setOtpInput("");
      setOtpHint("");
      setMsg(`Phone ${res.phone} verified! You can now place your order.`);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "OTP verification failed");
    } finally {
      setOtpBusy(false);
    }
  }

  async function handlePlaceOrder(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedShop || cart.length === 0) return;
    const phoneDigits = customerPhone.replace(/\D/g, "");
    if (phoneDigits.length < 8 || phoneDigits.length > 15) {
      setMsg("Please enter a valid 8 to 15 digit phone number.");
      return;
    }
    if (!isCurrentPhoneVerified) {
      await requestPhoneOtp();
      setMsg("First-time order with this phone requires OTP verification. Enter the OTP below to verify your number.");
      return;
    }
    if (fulfillmentType === "DELIVERY" && !deliveryAddress.trim()) {
      setMsg("Please enter a doorstep delivery address.");
      return;
    }
    setPlacing(true);
    setMsg("");
    try {
      const created = await api.placeMarketplaceOrder(
        {
          tenant_code: selectedShop.tenant_code,
          branch_id: cart[0]?.item.branch_id || selectedShop.branches[0]?.branch_id,
          customer_name: customerName.trim() || session?.user_email || "Customer",
          customer_phone: customerPhone.trim(),
          customer_email: session?.user_email,
          postal_code: postalFilter.trim() || undefined,
          delivery_address: fulfillmentType === "DELIVERY" ? deliveryAddress.trim() : "Customer Counter Pickup",
          fulfillment_type: fulfillmentType,
          payment_method: paymentMethod,
          online_payment_ref: paymentMethod === "PAY_ONLINE" ? onlineRef.trim() || `UPI-${Date.now().toString(36).toUpperCase()}` : undefined,
          items: cart.map((c) => ({ item_id: c.item.item_id, qty_milli: c.qtyMilli }))
        },
        generateIdempotencyKey("custord")
      );
      setCart([]);
      setOnlineRef("");
      setMsg(`Order ${created.order_number} placed at ${selectedShop.company_name}! The shop owner will pack, apply any bill offers, and generate your invoice.`);
      setTab("orders");
      void loadOrders();
    } catch (err) {
      const errText = err instanceof Error ? err.message : "Failed to place order";
      if (errText.includes("PHONE_VERIFICATION_REQUIRED")) {
        await requestPhoneOtp();
      } else {
        setMsg(errText);
      }
    } finally {
      setPlacing(false);
    }
  }

  if (!authReady || !session?.access_token) {
    return null;
  }

  return (
    <div style={{ minHeight: "100vh", background: "var(--brand-surface)" }}>
      <header
        style={{
          background: "#0F172A",
          color: "#fff",
          padding: "14px 20px",
          display: "flex",
          justifyContent: "space-between",
          alignItems: "center",
          gap: 12,
          flexWrap: "wrap"
        }}
      >
        <div>
          <div style={{ fontSize: 18, fontWeight: 800 }}>Khata Local Marketplace</div>
          <div style={{ fontSize: 12, opacity: 0.78 }}>
            Discover nearby shops in your locality, order online, and choose doorstep delivery or shop pickup
          </div>
        </div>
        <div style={{ display: "flex", alignItems: "center", gap: 10, flexWrap: "wrap" }}>
          <span className="kh-badge" style={{ background: "rgba(255,255,255,0.14)", color: "#fff" }}>
            {session.user_name || session.user_email || "Customer"}
            {postalFilter ? ` • PIN ${postalFilter}` : ""}
          </span>
          <button
            type="button"
            className="kh-btn kh-btn-secondary"
            onClick={() => {
              logout();
              router.replace("/login");
            }}
          >
            Sign Out
          </button>
        </div>
      </header>

      <main style={{ maxWidth: 1220, margin: "0 auto", padding: 18, display: "grid", gap: 16 }}>
        {msg && (
          <div className="kh-card" style={{ borderLeft: "4px solid var(--brand-primary)", display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10 }}>
            <span style={{ fontSize: 13, fontWeight: 600 }}>{msg}</span>
            <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setMsg("")}>
              Dismiss
            </button>
          </div>
        )}

        <div className="kh-tab-bar">
          <button type="button" className={`kh-tab-btn ${tab === "browse" ? "active" : ""}`} onClick={() => setTab("browse")}>
            Browse Shops Near Me ({shops.length})
          </button>
          <button
            type="button"
            className={`kh-tab-btn ${tab === "orders" ? "active" : ""}`}
            onClick={() => {
              setTab("orders");
              void loadOrders();
            }}
          >
            My Orders &amp; Invoices ({orders.length})
          </button>
        </div>

        {tab === "browse" && (
          <>
            {/* Locality Filter */}
            <div className="kh-card" style={{ display: "flex", gap: 10, flexWrap: "wrap", alignItems: "flex-end" }}>
              <div style={{ flex: 1, minWidth: 180 }}>
                <label style={{ fontSize: 11, fontWeight: 700, display: "block", marginBottom: 4 }}>Your Locality ZIP / PIN Code</label>
                <input
                  className="kh-input"
                  placeholder="e.g. 400001"
                  value={postalFilter}
                  onChange={(e) => setPostalFilter(e.target.value)}
                />
              </div>
              <div style={{ flex: 2, minWidth: 220 }}>
                <label style={{ fontSize: 11, fontWeight: 700, display: "block", marginBottom: 4 }}>Search Shop Name or Area</label>
                <input
                  className="kh-input"
                  placeholder="Search local grocery, medical, hardware..."
                  value={shopSearch}
                  onChange={(e) => setShopSearch(e.target.value)}
                />
              </div>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                disabled={locBusy}
                onClick={async () => {
                  setLocBusy(true);
                  try {
                    const loc = await detectBrowserLocation();
                    if (loc?.postalCode) {
                      setPostalFilter(loc.postalCode);
                      void loadShops(loc.postalCode);
                    }
                  } finally {
                    setLocBusy(false);
                  }
                }}
              >
                {locBusy ? "Detecting..." : "Auto-Detect Locality"}
              </button>
              <button type="button" className="kh-btn" disabled={loadingShops} onClick={() => void loadShops()}>
                {loadingShops ? "Searching..." : "Find Nearby Shops"}
              </button>
            </div>

            {/* Shop Cards */}
            <div className="kh-grid-3">
              {shops.map((shop) => {
                const isSel = selectedShop?.tenant_id === shop.tenant_id;
                const shopImg = shop.shop_image_url || shop.logo_light_url;
                return (
                  <button
                    key={shop.tenant_id}
                    type="button"
                    onClick={() => void selectShop(shop)}
                    className={`kh-card kh-card-clickable${isSel ? " is-selected" : ""}`}
                    style={{ display: "grid", gap: 8, borderLeft: `4px solid ${shop.primary_hex || "var(--brand-primary)"}` }}
                  >
                    {shopImg && (
                      <img
                        src={shopImg}
                        alt={shop.company_name}
                        style={{ width: "100%", height: 110, objectFit: "cover", borderRadius: 8, border: "1px solid var(--brand-border)" }}
                      />
                    )}
                    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 6 }}>
                      <strong style={{ fontSize: 16 }}>{shop.company_name}</strong>
                      <span
                        className="kh-badge"
                        style={{
                          background:
                            shop.locality_match === "EXACT_PIN"
                              ? "#DCFCE7"
                              : shop.locality_match === "SAME_PIN_PREFIX"
                                ? "#DBEAFE"
                                : "#F1F5F9",
                          color:
                            shop.locality_match === "EXACT_PIN"
                              ? "#166534"
                              : shop.locality_match === "SAME_PIN_PREFIX"
                                ? "#1D4ED8"
                                : "#475569"
                        }}
                      >
                        {shop.locality_match === "EXACT_PIN"
                          ? "In Your PIN"
                          : shop.locality_match === "SAME_PIN_PREFIX"
                            ? "Nearby Area"
                            : "Open Shop"}
                      </span>
                    </div>
                    <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
                      {shop.address || `State ${shop.state_code}`}
                      {shop.postal_code ? ` • PIN ${shop.postal_code}` : ""}
                    </div>
                    <div style={{ fontSize: 11, color: "var(--brand-primary)", fontWeight: 600 }}>
                      {shop.branches.length} branch(es) • Click to view items ›
                    </div>
                  </button>
                );
              })}
              {shops.length === 0 && !loadingShops && (
                <div className="kh-card" style={{ color: "var(--brand-muted)", fontSize: 13 }}>
                  No active shops found for your filter yet. Clear PIN/search or onboard a shop first.
                </div>
              )}
            </div>

            {/* Selected Shop Items & Checkout */}
            {selectedShop && (
              <div className="kh-grid-2" style={{ alignItems: "start" }}>
                <div className="kh-card" style={{ display: "grid", gap: 12 }}>
                  <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                    <div>
                      <h3 style={{ margin: 0 }}>{selectedShop.company_name} — Available Items</h3>
                      <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>Tap an in-stock item box to add to your order</div>
                    </div>
                    <button type="button" className="kh-btn kh-btn-secondary" onClick={() => void selectShop(selectedShop)}>
                      Refresh Items
                    </button>
                  </div>
                  <input
                    className="kh-input"
                    placeholder="Filter shop items..."
                    value={itemQuery}
                    onChange={(e) => setItemQuery(e.target.value)}
                  />
                  <div
                    style={{
                      display: "grid",
                      gridTemplateColumns: "repeat(auto-fill, minmax(175px, 1fr))",
                      gap: 8,
                      maxHeight: 400,
                      overflowY: "auto",
                      padding: 6,
                      background: "var(--brand-surface)",
                      borderRadius: 10,
                      border: "1px solid var(--brand-border)"
                    }}
                  >
                    {filteredItems.map((it) => {
                      const out = it.current_stock_milli <= 0;
                      const offer = formatItemOfferLabel(it);
                      const branchName = selectedShop.branches.find((b) => b.branch_id === it.branch_id)?.name || "Main Branch";
                      return (
                        <button
                          key={it.item_id}
                          type="button"
                          disabled={out}
                          onClick={() => addToCart(it)}
                          className={out ? undefined : "kh-card-clickable"}
                          style={{
                            textAlign: "left",
                            padding: "9px 10px",
                            borderRadius: 8,
                            border: "1px solid var(--brand-border)",
                            background: out ? "#F1F5F9" : "#fff",
                            opacity: out ? 0.65 : 1,
                            cursor: out ? "not-allowed" : "pointer",
                            display: "flex",
                            flexDirection: "column",
                            gap: 4
                          }}
                        >
                          <div style={{ display: "flex", gap: 8, alignItems: "flex-start" }}>
                            {it.image_url && (
                              <img
                                src={it.image_url}
                                alt={it.name}
                                style={{ width: 40, height: 40, borderRadius: 6, objectFit: "cover", border: "1px solid var(--brand-border)", flexShrink: 0 }}
                              />
                            )}
                            <div style={{ flex: 1, minWidth: 0, display: "flex", justifyContent: "space-between", gap: 6 }}>
                              <span style={{ fontWeight: 700, fontSize: 13 }}>{it.name}</span>
                              <strong style={{ fontSize: 12, color: "var(--brand-primary)" }}>{formatPaiseINR(it.selling_price_paise)}</strong>
                            </div>
                          </div>
                          <div style={{ display: "flex", justifyContent: "space-between", fontSize: 11, color: "var(--brand-muted)" }}>
                            <span>{it.sku}</span>
                            <span style={{ fontWeight: 600, color: out ? "#DC2626" : "#15803D" }}>
                              {out ? "Out of stock" : formatMilliQty(it.current_stock_milli, it.uom)}
                            </span>
                          </div>
                          <div style={{ display: "flex", gap: 4, flexWrap: "wrap" }}>
                            <span className="kh-badge" style={{ background: "#E0F2FE", color: "#0369A1", fontSize: 10 }}>
                              {branchName}
                            </span>
                            {offer && (
                              <span className="kh-badge" style={{ background: "#FEF3C7", color: "#92400E", fontSize: 10 }}>
                                🏷 {offer}
                              </span>
                            )}
                          </div>
                        </button>
                      );
                    })}
                    {filteredItems.length === 0 && (
                      <div style={{ fontSize: 12, color: "var(--brand-muted)", padding: 10 }}>No items listed in this shop yet.</div>
                    )}
                  </div>
                </div>

                {/* Order Cart & Delivery/Payment Form */}
                <form className="kh-card" onSubmit={handlePlaceOrder} style={{ display: "grid", gap: 12 }}>
                  <h3 style={{ margin: 0 }}>Your Order ({cart.length})</h3>
                  {cart.length === 0 ? (
                    <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
                      Select available items from {selectedShop.company_name} to build your order.
                    </div>
                  ) : (
                    <table className="kh-table">
                      <thead>
                        <tr>
                          <th>Item</th>
                          <th>Qty</th>
                          <th>Total</th>
                        </tr>
                      </thead>
                      <tbody>
                        {cart.map((c, idx) => (
                          <tr key={c.item.item_id}>
                            <td>
                              <strong>{c.item.name}</strong>
                              {c.discountPaise > 0 && (
                                <div style={{ fontSize: 11, color: "#15803D" }}>Offer: -{formatPaiseINR(c.discountPaise)}</div>
                              )}
                            </td>
                            <td style={{ whiteSpace: "nowrap" }}>
                              <button
                                type="button"
                                className="kh-btn kh-btn-secondary"
                                style={{ padding: "2px 7px" }}
                                onClick={() =>
                                  setCart((prev) =>
                                    prev
                                      .map((row, i) => {
                                        if (i !== idx) return row;
                                        const nextQty = row.qtyMilli - 1000;
                                        return nextQty <= 0
                                          ? null
                                          : { ...row, qtyMilli: nextQty, discountPaise: computeItemOfferDiscountPaise(row.item, nextQty) };
                                      })
                                      .filter((x): x is ShopCartItem => x !== null)
                                  )
                                }
                              >
                                -
                              </button>{" "}
                              {formatMilliQty(c.qtyMilli, c.item.uom)}{" "}
                              <button
                                type="button"
                                className="kh-btn kh-btn-secondary"
                                style={{ padding: "2px 7px" }}
                                onClick={() => addToCart(c.item)}
                              >
                                +
                              </button>
                            </td>
                            <td>
                              <strong>{formatPaiseINR(Math.round((c.item.selling_price_paise * c.qtyMilli) / 1000) - c.discountPaise)}</strong>
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  )}

                  <div style={{ display: "grid", gap: 8 }}>
                    <label style={{ fontSize: 12, fontWeight: 700 }}>How would you like to receive your order?</label>
                    <div style={{ display: "flex", gap: 8 }}>
                      <button
                        type="button"
                        className={`kh-btn ${fulfillmentType === "DELIVERY" ? "" : "kh-btn-secondary"}`}
                        style={{ flex: 1 }}
                        onClick={() => setFulfillmentType("DELIVERY")}
                      >
                        Deliver to My Doorstep
                      </button>
                      <button
                        type="button"
                        className={`kh-btn ${fulfillmentType === "PICKUP" ? "" : "kh-btn-secondary"}`}
                        style={{ flex: 1 }}
                        onClick={() => setFulfillmentType("PICKUP")}
                      >
                        I Will Pick Up at Shop
                      </button>
                    </div>
                  </div>

                  <div className="kh-form-2">
                    <div>
                      <label style={{ fontSize: 11, fontWeight: 600 }}>Your Name *</label>
                      <input className="kh-input" value={customerName} onChange={(e) => setCustomerName(e.target.value)} required />
                    </div>
                    <div>
                      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 2 }}>
                        <label style={{ fontSize: 11, fontWeight: 600 }}>Phone *</label>
                        {customerPhone.replace(/\D/g, "").length >= 8 && (
                          <span
                            className="kh-badge"
                            style={{
                              fontSize: 10,
                              background: isCurrentPhoneVerified ? "#DCFCE7" : "#FEF3C7",
                              color: isCurrentPhoneVerified ? "#166534" : "#92400E"
                            }}
                          >
                            {isCurrentPhoneVerified ? "✓ Verified" : "OTP Required"}
                          </span>
                        )}
                      </div>
                      <div style={{ display: "flex", gap: 6 }}>
                        <input
                          className="kh-input"
                          placeholder="e.g. 9876543210"
                          value={customerPhone}
                          onChange={(e) => {
                            setCustomerPhone(e.target.value);
                            setOtpPanelOpen(false);
                            setOtpHint("");
                          }}
                          required
                        />
                        {!isCurrentPhoneVerified && (
                          <button
                            type="button"
                            className="kh-btn kh-btn-secondary"
                            style={{ whiteSpace: "nowrap" }}
                            disabled={otpBusy}
                            onClick={() => void requestPhoneOtp()}
                          >
                            {otpBusy ? "Sending..." : otpPanelOpen ? "Resend OTP" : "Verify OTP"}
                          </button>
                        )}
                      </div>
                    </div>
                  </div>

                  {otpPanelOpen && !isCurrentPhoneVerified && (
                    <div
                      style={{
                        padding: 12,
                        borderRadius: 8,
                        background: "#FFFBEB",
                        border: "1px solid #FDE68A",
                        display: "grid",
                        gap: 8
                      }}
                    >
                      <div style={{ fontSize: 12, fontWeight: 700, color: "#92400E" }}>
                        Verify Phone Number (First-Time Order Security)
                      </div>
                      {otpHint && <div style={{ fontSize: 12, color: "#78350F" }}>{otpHint}</div>}
                      <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                        <input
                          className="kh-input"
                          style={{ maxWidth: 180, letterSpacing: 3, fontWeight: 700 }}
                          inputMode="numeric"
                          maxLength={6}
                          placeholder="6-digit OTP"
                          value={otpInput}
                          onChange={(e) => setOtpInput(e.target.value.replace(/\D/g, ""))}
                        />
                        <button
                          type="button"
                          className="kh-btn"
                          disabled={otpBusy || otpInput.length < 4}
                          onClick={() => void confirmPhoneOtp()}
                        >
                          {otpBusy ? "Verifying..." : "Confirm OTP"}
                        </button>
                        <button
                          type="button"
                          className="kh-btn kh-btn-secondary"
                          disabled={otpBusy}
                          onClick={() => void requestPhoneOtp()}
                        >
                          Resend
                        </button>
                      </div>
                    </div>
                  )}

                  {fulfillmentType === "DELIVERY" && (
                    <div>
                      <label style={{ fontSize: 11, fontWeight: 600 }}>Doorstep Delivery Address *</label>
                      <input
                        className="kh-input"
                        placeholder="House / Flat, Street, Landmark"
                        value={deliveryAddress}
                        onChange={(e) => setDeliveryAddress(e.target.value)}
                        required
                      />
                    </div>
                  )}

                  <div style={{ display: "grid", gap: 8 }}>
                    <label style={{ fontSize: 12, fontWeight: 700 }}>Payment Method</label>
                    <div style={{ display: "flex", gap: 8 }}>
                      <button
                        type="button"
                        className={`kh-btn ${paymentMethod === "PAY_ON_DELIVERY" ? "" : "kh-btn-secondary"}`}
                        style={{ flex: 1 }}
                        onClick={() => setPaymentMethod("PAY_ON_DELIVERY")}
                      >
                        {fulfillmentType === "PICKUP" ? "Pay at Shop Counter" : "Pay on Delivery (Cash/UPI)"}
                      </button>
                      <button
                        type="button"
                        className={`kh-btn ${paymentMethod === "PAY_ONLINE" ? "" : "kh-btn-secondary"}`}
                        style={{ flex: 1 }}
                        onClick={() => setPaymentMethod("PAY_ONLINE")}
                      >
                        Pay Online Now (UPI)
                      </button>
                    </div>
                    {paymentMethod === "PAY_ONLINE" && (
                      <input
                        className="kh-input"
                        placeholder="UPI / Payment Reference (optional — auto-recorded if blank)"
                        value={onlineRef}
                        onChange={(e) => setOnlineRef(e.target.value)}
                      />
                    )}
                  </div>

                  <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", paddingTop: 8, borderTop: "1px solid var(--brand-border)" }}>
                    <div>
                      <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                        Est. Taxable {formatPaiseINR(cartTotals.taxable)} + GST {formatPaiseINR(cartTotals.tax)}
                      </div>
                      <div style={{ fontSize: 20, fontWeight: 800 }}>Est. Total: {formatPaiseINR(cartTotals.grand)}</div>
                    </div>
                    <button type="submit" className="kh-btn" disabled={placing || cart.length === 0}>
                      {placing ? "Placing Order..." : paymentMethod === "PAY_ONLINE" ? "Pay Online & Place Order" : "Place Order"}
                    </button>
                  </div>
                </form>
              </div>
            )}
          </>
        )}

        {tab === "orders" && (
          <div className="kh-card" style={{ display: "grid", gap: 12 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <h3 style={{ margin: 0 }}>My Orders &amp; Delivery / Pickup Status</h3>
              <button type="button" className="kh-btn kh-btn-secondary" disabled={loadingOrders} onClick={() => void loadOrders()}>
                {loadingOrders ? "Refreshing..." : "Refresh Status"}
              </button>
            </div>
            {orders.length === 0 ? (
              <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
                You have not placed any orders yet. Select a shop near you to order items!
              </div>
            ) : (
              <div style={{ display: "grid", gap: 12 }}>
                {orders.map((ord) => {
                  const badge = STATUS_BADGES[ord.status] || { label: ord.status, bg: "#F1F5F9", fg: "#334155" };
                  return (
                    <div key={ord.order_id} className="kh-card" style={{ background: "#fff", border: "1px solid var(--brand-border)" }}>
                      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 10, flexWrap: "wrap", marginBottom: 8 }}>
                        <div>
                          <div style={{ fontSize: 15, fontWeight: 800 }}>
                            {ord.company_name} — <span style={{ color: "var(--brand-primary)" }}>{ord.order_number}</span>
                          </div>
                          <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
                            {ord.fulfillment_type === "PICKUP" ? "🏪 Shop Counter Pickup" : `🚚 Doorstep Delivery: ${ord.delivery_address}`}
                            {" • "}Payment: {ord.payment_status.replace(/_/g, " ")}
                            {ord.invoice_number ? ` • Invoice: ${ord.invoice_number}` : ""}
                          </div>
                        </div>
                        <span className="kh-badge" style={{ background: badge.bg, color: badge.fg, fontWeight: 700 }}>
                          {badge.label}
                        </span>
                      </div>

                      <div style={{ fontSize: 12, marginBottom: 8 }}>
                        {ord.lines.map((l) => (
                          <span key={l.item_id} className="kh-badge" style={{ marginRight: 6, marginBottom: 4 }}>
                            {l.name} × {formatMilliQty(l.qty_milli, l.uom)} ({formatPaiseINR(l.line_total_paise)})
                          </span>
                        ))}
                      </div>

                      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", fontSize: 13, flexWrap: "wrap", gap: 8 }}>
                        <div>
                          {(ord.extra_discount_paise || 0) > 0 && (
                            <span style={{ color: "#15803D", fontWeight: 700, marginRight: 10 }}>
                              Shop Offer Discount: -{formatPaiseINR(ord.extra_discount_paise || 0)}
                              {ord.discount_notes ? ` (${ord.discount_notes})` : ""}
                            </span>
                          )}
                        </div>
                        <div style={{ fontSize: 16, fontWeight: 800 }}>
                          Final Total: {formatPaiseINR(ord.final_total_paise || ord.estimated_total_paise)}
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        )}
      </main>
    </div>
  );
}
