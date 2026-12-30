"use client";

import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import Link from "next/link";
import {
  computeCartTotalsPaise,
  computeItemOfferDiscountPaise,
  computeLinePreviewPaise,
  formatItemOfferLabel,
  formatMilliQty,
  formatPaiseINR,
  generateIdempotencyKey,
  resolveBranchName,
  type CashShift,
  type Customer,
  type InventoryItem,
  type SaleInvoice
} from "@khata/shared-types";
import { CashShiftBar } from "./CashShiftBar";
import { InvoiceReceiptModal } from "./InvoiceReceiptModal";
import { InvoiceSlipLookupModal } from "./InvoiceSlipLookupModal";
import { PosCatalogShelf } from "./PosCatalogShelf";
import { QuickCustomerModal } from "./QuickCustomerModal";
import { UpiQrCard } from "./UpiQrCard";
import { useAuth } from "../context/AuthContext";
import { readCounterPrefs } from "../lib/counterPrefs";

interface CartLine {
  item: InventoryItem;
  qtyMilli: number;
  discountPaise: number;
}

interface SalesPoint {
  key: string;
  label: string;
  totalPaise: number;
  orders: number;
}

type CashierPopupTab =
  | "today_sales"
  | "month_overview"
  | "orders_summary"
  | "catalog_khata"
  | "inv_total"
  | "inv_in_stock"
  | "inv_low_stock"
  | "inv_out_of_stock";

function KpiCard({
  title,
  value,
  subtitle,
  iconBg,
  iconColor,
  icon,
  selected,
  onClick
}: {
  title: string;
  value: string;
  subtitle: string;
  iconBg: string;
  iconColor: string;
  icon: string;
  selected?: boolean;
  onClick?: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={selected}
      className={`kh-card kh-card-clickable${selected ? " is-selected" : ""}`}
      style={{ display: "flex", alignItems: "center", gap: 14, padding: "14px 16px" }}
    >
      <div
        style={{
          width: 46,
          height: 46,
          borderRadius: 999,
          background: iconBg,
          color: iconColor,
          display: "grid",
          placeItems: "center",
          fontSize: 20,
          fontWeight: 700,
          flexShrink: 0
        }}
      >
        {icon}
      </div>
      <div style={{ minWidth: 0, flex: 1 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 6 }}>
          <span style={{ fontSize: 12, color: "var(--brand-muted)", fontWeight: 600 }}>{title}</span>
          <span style={{ fontSize: 11, color: "var(--brand-primary)", fontWeight: 600 }}>Details ›</span>
        </div>
        <div style={{ fontSize: 22, fontWeight: 700, color: "var(--brand-text)", marginTop: 2 }}>{value}</div>
        <div style={{ fontSize: 11, color: "var(--brand-success)", marginTop: 2 }}>{subtitle}</div>
      </div>
    </button>
  );
}

export function CashierWorkspace() {
  const { api, session, branding, taxProfile, branches } = useAuth();
  const searchRef = useRef<HTMLInputElement>(null);

  const [items, setItems] = useState<InventoryItem[]>([]);
  const [sales, setSales] = useState<SaleInvoice[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [shifts, setShifts] = useState<CashShift[]>([]);
  const [loading, setLoading] = useState(false);
  const [notice, setNotice] = useState("");
  const [showSlipLookup, setShowSlipLookup] = useState(false);
  const [showAddCustomer, setShowAddCustomer] = useState(false);
  const [activePopup, setActivePopup] = useState<CashierPopupTab | null>(null);

  // Embedded POS state
  const [query, setQuery] = useState("");
  const [cart, setCart] = useState<CartLine[]>([]);
  const [parkedCart, setParkedCart] = useState<CartLine[] | null>(null);
  const [customerId, setCustomerId] = useState("");
  const [showDiscountInput, setShowDiscountInput] = useState(false);
  const [billDiscountRs, setBillDiscountRs] = useState("0");

  // Checkout payment modal state
  const [showPayModal, setShowPayModal] = useState(false);
  const [cashRs, setCashRs] = useState("0");
  const [upiRs, setUpiRs] = useState("0");
  const [creditRs, setCreditRs] = useState("0");
  const [enforceCredit, setEnforceCredit] = useState(() => readCounterPrefs().enforceCreditLimitDefault);
  const [checkoutBusy, setCheckoutBusy] = useState(false);
  const [lastReceipt, setLastReceipt] = useState<SaleInvoice | null>(null);
  const [showReceipt, setShowReceipt] = useState(false);

  // Receive Khata Payment modal state
  const [showReceiveModal, setShowReceiveModal] = useState(false);
  const [payCustId, setPayCustId] = useState("");
  const [payAmountRs, setPayAmountRs] = useState("");
  const [payMode, setPayMode] = useState<"CASH" | "UPI">("CASH");
  const [payNotes, setPayNotes] = useState("Counter payment received");
  const [payBusy, setPayBusy] = useState(false);

  // Chart range state
  const [chartRange, setChartRange] = useState<"week" | "month">("week");

  const loadWorkspace = useCallback(async () => {
    if (!session?.access_token) return;
    setLoading(true);
    try {
      const [itRes, saRes, cuRes, shRes] = await Promise.allSettled([
        api.listAllItems({ all_branches: true }),
        api.listSales(),
        api.listCustomers(),
        api.listShifts()
      ]);
      if (itRes.status === "fulfilled") setItems(itRes.value.items || []);
      if (saRes.status === "fulfilled") setSales(saRes.value.sales || []);
      if (cuRes.status === "fulfilled") {
        const list = cuRes.value.customers || [];
        setCustomers(list);
        if (!payCustId && list.length > 0) {
          const withDue = list.find((c) => c.current_balance_paise > 0) ?? list[0];
          setPayCustId(withDue.customer_id);
        }
      }
      if (shRes.status === "fulfilled") setShifts(shRes.value.shifts || []);
    } finally {
      setLoading(false);
    }
  }, [api, session, payCustId]);

  useEffect(() => {
    void loadWorkspace();
  }, [loadWorkspace]);

  // Scoped metrics strictly for the signed-in Cashier account
  const mySales = useMemo(() => {
    const uid = session?.user_id;
    return sales.filter((s) => {
      if (s.status === "VOIDED" || s.status === "FULL_RETURN") return false;
      return !uid || s.cashier_id === uid;
    });
  }, [sales, session]);

  const todayIso = new Date().toISOString().slice(0, 10);
  const monthIso = todayIso.slice(0, 7);

  const metrics = useMemo(() => {
    const yesterday = new Date(Date.now() - 86400000).toISOString().slice(0, 10);
    const todayList = mySales.filter((s) => (s.business_date || s.created_at || "").startsWith(todayIso));
    const yestList = mySales.filter((s) => (s.business_date || s.created_at || "").startsWith(yesterday));
    const monthList = mySales.filter((s) => (s.business_date || s.created_at || "").startsWith(monthIso));

    const todayPaise = todayList.reduce((acc, s) => acc + (s.grand_total_paise || 0), 0);
    const yestPaise = yestList.reduce((acc, s) => acc + (s.grand_total_paise || 0), 0);
    const monthPaise = monthList.reduce((acc, s) => acc + (s.grand_total_paise || 0), 0);
    const avgOrderPaise =
      monthList.length > 0 ? Math.round(monthPaise / monthList.length) : todayList.length > 0 ? Math.round(todayPaise / todayList.length) : 0;

    let pctVsYest = "Live counter shift";
    if (yestPaise > 0) {
      const delta = (((todayPaise - yestPaise) / yestPaise) * 100).toFixed(1);
      pctVsYest = `${Number(delta) >= 0 ? "↑" : "↓"} ${delta}% vs yesterday`;
    } else if (todayList.length > 0) {
      pctVsYest = `${todayList.length} orders settled today`;
    }

    const activeSkus = items.filter((it) => it.active !== false);
    const inStockSkus = activeSkus.filter((it) => it.current_stock_milli > 0);
    const lowStockSkus = activeSkus.filter((it) => it.current_stock_milli > 0 && it.current_stock_milli <= it.reorder_level_milli);
    const outOfStockSkus = activeSkus.filter((it) => it.current_stock_milli <= 0);
    const offerSkus = activeSkus.filter((it) => Boolean(formatItemOfferLabel(it)));

    return {
      todayPaise,
      todayOrders: todayList.length,
      monthPaise,
      monthOrders: monthList.length,
      avgOrderPaise,
      pctVsYest,
      totalProducts: activeSkus.length,
      inStockCount: inStockSkus.length,
      lowStockCount: lowStockSkus.length,
      outOfStockCount: outOfStockSkus.length,
      offerCount: offerSkus.length,
      todayList,
      monthList,
      activeSkus,
      inStockSkus,
      lowStockSkus,
      outOfStockSkus,
      offerSkus
    };
  }, [mySales, items, todayIso, monthIso]);

  const customerMap = useMemo(() => new Map(customers.map((c) => [c.customer_id, c])), [customers]);

  const monthDailyBreakdown = useMemo(() => {
    const byDate = new Map<string, { date: string; orders: number; totalPaise: number; cashPaise: number; digitalPaise: number; creditPaise: number }>();
    for (const inv of metrics.monthList) {
      const date = (inv.business_date || inv.created_at || "").slice(0, 10) || "Unknown";
      const cur = byDate.get(date) || { date, orders: 0, totalPaise: 0, cashPaise: 0, digitalPaise: 0, creditPaise: 0 };
      cur.orders += 1;
      cur.totalPaise += inv.grand_total_paise || 0;
      cur.cashPaise += inv.payments?.cash_paise || 0;
      cur.digitalPaise += inv.payments?.digital_paise || 0;
      cur.creditPaise += inv.payments?.credit_to_khata_paise || 0;
      byDate.set(date, cur);
    }
    return Array.from(byDate.values()).sort((a, b) => b.date.localeCompare(a.date));
  }, [metrics.monthList]);

  // Daily chart points over 7D or 30D for the cashier's account
  const chartPoints = useMemo<SalesPoint[]>(() => {
    const days = chartRange === "week" ? 7 : 30;
    const byDate = new Map<string, { paise: number; orders: number }>();
    for (const s of mySales) {
      const d = (s.business_date || s.created_at || "").slice(0, 10);
      if (!d) continue;
      const cur = byDate.get(d) || { paise: 0, orders: 0 };
      cur.paise += s.grand_total_paise || 0;
      cur.orders += 1;
      byDate.set(d, cur);
    }
    const pts: SalesPoint[] = [];
    for (let i = days - 1; i >= 0; i--) {
      const dt = new Date(Date.now() - i * 86400000);
      const iso = dt.toISOString().slice(0, 10);
      const entry = byDate.get(iso);
      const label =
        chartRange === "week"
          ? dt.toLocaleDateString("en-IN", { weekday: "short" })
          : dt.toLocaleDateString("en-IN", { day: "numeric", month: "short" });
      pts.push({
        key: iso,
        label,
        totalPaise: entry?.paise || 0,
        orders: entry?.orders || 0
      });
    }
    return pts;
  }, [mySales, chartRange]);

  const topProducts = useMemo(() => {
    const tally = new Map<string, { itemId: string; name: string; qtyMilli: number; revenuePaise: number; uom: string }>();
    const itemMap = new Map(items.map((it) => [it.item_id, it]));
    for (const s of mySales) {
      for (const ln of s.lines || []) {
        const cur = tally.get(ln.item_id) || {
          itemId: ln.item_id,
          name: ln.name,
          qtyMilli: 0,
          revenuePaise: 0,
          uom: itemMap.get(ln.item_id)?.uom || "pcs"
        };
        cur.qtyMilli += ln.qty_milli || 0;
        cur.revenuePaise += ln.line_total_paise || 0;
        tally.set(ln.item_id, cur);
      }
    }
    return Array.from(tally.values())
      .sort((a, b) => b.revenuePaise - a.revenuePaise)
      .slice(0, 5);
  }, [mySales, items]);

  const billDiscountPaise = Math.round(Math.max(0, Number(billDiscountRs || 0)) * 100);

  const cartTotals = useMemo(() => {
    const res = computeCartTotalsPaise({
      lines: cart.map((ln) => ({
        qtyMilli: ln.qtyMilli,
        unitPricePaise: ln.item.selling_price_paise,
        discountPaise: ln.discountPaise,
        gstRateBps: ln.item.gst_rate_bps,
        cessBps: ln.item.cess_bps,
        taxInclusive: ln.item.tax_inclusive,
        taxCategory: ln.item.tax_category
      })),
      billDiscountPaise,
      gstRegime: taxProfile?.gst_regime,
      enableRoundOff: taxProfile?.enable_round_off
    });
    return {
      taxable: res.taxable,
      tax: res.tax,
      grand: res.grand,
      offerSavings: res.lineSavings
    };
  }, [cart, billDiscountPaise, taxProfile]);

  const addItemToCart = useCallback((item: InventoryItem) => {
    if (item.current_stock_milli <= 0) {
      setNotice(`${item.name} is currently out of stock.`);
      return;
    }
    setCart((prev) => {
      const idx = prev.findIndex((c) => c.item.item_id === item.item_id);
      if (idx >= 0) {
        const copy = [...prev];
        const nextQty = copy[idx].qtyMilli + 1000;
        copy[idx] = {
          ...copy[idx],
          qtyMilli: nextQty,
          discountPaise: computeItemOfferDiscountPaise(item, nextQty)
        };
        return copy;
      }
      return [
        ...prev,
        { item, qtyMilli: 1000, discountPaise: computeItemOfferDiscountPaise(item, 1000) }
      ];
    });
  }, []);

  const filteredCatalog = useMemo(() => {
    const q = query.trim().toLowerCase();
    const active = items.filter((it) => it.active !== false);
    const matches = q
      ? active.filter(
          (i) =>
            i.name.toLowerCase().includes(q) ||
            i.sku.toLowerCase().includes(q) ||
            (i.barcode || "").toLowerCase().includes(q)
        )
      : active.filter((i) => i.current_stock_milli > 0);
    return matches.slice(0, 8);
  }, [items, query]);

  function openCheckoutModal() {
    if (cart.length === 0) return;
    const mode = readCounterPrefs().defaultPaymentMode;
    const grandRsStr = (cartTotals.grand / 100).toFixed(2);
    if (mode === "UPI") {
      setCashRs("0");
      setUpiRs(grandRsStr);
      setCreditRs("0");
    } else if (mode === "CREDIT" && customerId) {
      setCashRs("0");
      setUpiRs("0");
      setCreditRs(grandRsStr);
    } else {
      setCashRs(grandRsStr);
      setUpiRs("0");
      setCreditRs("0");
    }
    setShowPayModal(true);
  }

  async function handleBarcodeLookup() {
    const code = query.trim();
    if (!code) return;
    const localExact = items.find(
      (it) => (it.barcode || "").toLowerCase() === code.toLowerCase() || it.sku.toLowerCase() === code.toLowerCase()
    ) ?? (filteredCatalog.length === 1 ? filteredCatalog[0] : undefined);
    if (localExact) {
      addItemToCart(localExact);
      setQuery("");
      setNotice(`Added ${localExact.name} (${localExact.sku})`);
      return;
    }
    try {
      const res = await api.listItems({ barcode: code, all_branches: true, limit: 10 });
      const found = (res.items || []).find(
        (it) => (it.barcode || "").toLowerCase() === code.toLowerCase() || it.sku.toLowerCase() === code.toLowerCase()
      ) ?? res.items?.[0];
      if (found) {
        addItemToCart(found);
        setQuery("");
        setNotice(`Scanned ${found.name} (${found.sku})`);
      }
    } catch {
      // ignore search error
    }
  }

  async function finalizeSale(e: React.FormEvent) {
    e.preventDefault();
    if (cart.length === 0) return;
    const cPaise = Math.round(Math.max(0, Number(cashRs || 0)) * 100);
    const uPaise = Math.round(Math.max(0, Number(upiRs || 0)) * 100);
    const crPaise = Math.round(Math.max(0, Number(creditRs || 0)) * 100);
    if (!Number.isFinite(cPaise + uPaise + crPaise) || cPaise + uPaise + crPaise !== cartTotals.grand) {
      setNotice(`Payment split (${formatPaiseINR(cPaise + uPaise + crPaise)}) must equal Bill Total (${formatPaiseINR(cartTotals.grand)}).`);
      return;
    }
    if (crPaise > 0 && !customerId) {
      setNotice("Select or add a customer before posting Khata Credit.");
      return;
    }
    setCheckoutBusy(true);
    setNotice("");
    const activeShift = shifts.find((s) => s.status === "OPEN");
    try {
      const inv = await api.createSale(
        {
          customer_id: customerId || undefined,
          seller_state_code: taxProfile?.state_code || "27",
          gst_regime: taxProfile?.gst_regime,
          enable_round_off: taxProfile?.enable_round_off,
          shift_id: activeShift?.shift_id,
          bill_discount_paise: billDiscountPaise,
          enforce_credit_limit: enforceCredit,
          lines: cart.map((c) => ({
            item_id: c.item.item_id,
            sku: c.item.sku,
            name: c.item.name,
            hsn_code: c.item.hsn_code || "1006",
            qty_milli: c.qtyMilli,
            unit_price_paise: c.item.selling_price_paise,
            discount_paise: c.discountPaise,
            gst_rate_bps: c.item.gst_rate_bps,
            cess_bps: c.item.cess_bps,
            tax_inclusive: c.item.tax_inclusive
          })),
          payments: {
            cash_paise: cPaise,
            digital_paise: uPaise,
            credit_to_khata_paise: crPaise
          }
        },
        generateIdempotencyKey("cpos")
      );
      setCart([]);
      setBillDiscountRs("0");
      setShowDiscountInput(false);
      setShowPayModal(false);
      setLastReceipt(inv);
      setShowReceipt(true);
      setNotice(`Sold invoice ${inv.invoice_number} for ${formatPaiseINR(inv.grand_total_paise)}.`);
      window.dispatchEvent(new Event("khata:sales-updated"));
      void loadWorkspace();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Unable to complete sale");
    } finally {
      setCheckoutBusy(false);
    }
  }

  async function handleReceiveKhataPayment(e: React.FormEvent) {
    e.preventDefault();
    const amountPaise = Math.round(Number(payAmountRs || 0) * 100);
    if (!payCustId || amountPaise <= 0) {
      setNotice("Select a customer and enter a positive payment amount.");
      return;
    }
    setPayBusy(true);
    try {
      await api.postKhataEntry(
        {
          customer_id: payCustId,
          direction: "CREDIT",
          source_type: "PAYMENT_IN",
          amount_paise: amountPaise,
          payment_mode: payMode,
          notes: payNotes.trim() || "Counter payment collection"
        },
        generateIdempotencyKey("cpay")
      );
      setShowReceiveModal(false);
      setPayAmountRs("");
      setNotice(`Recorded ${formatPaiseINR(amountPaise)} Khata payment via ${payMode}.`);
      void loadWorkspace();
    } catch (err) {
      setNotice(err instanceof Error ? err.message : "Failed to record Khata payment");
    } finally {
      setPayBusy(false);
    }
  }

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "F2") {
        e.preventDefault();
        searchRef.current?.focus();
      } else if (e.key === "F9" && !showPayModal && cart.length > 0) {
        e.preventDefault();
        openCheckoutModal();
      } else if (e.key === "Escape") {
        setActivePopup(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [showPayModal, cart.length, openCheckoutModal]);

  // SVG chart scaling
  const svgW = 460;
  const svgH = 190;
  const padL = 48;
  const padR = 14;
  const padT = 22;
  const padB = 26;
  const plotW = svgW - padL - padR;
  const plotH = svgH - padT - padB;
  const maxVal = Math.max(10000, ...chartPoints.map((p) => p.totalPaise));
  const peakIdx = chartPoints.reduce((best, p, i, arr) => (p.totalPaise > arr[best].totalPaise ? i : best), 0);

  const coords = chartPoints.map((p, idx) => {
    const x = padL + (chartPoints.length > 1 ? (idx / (chartPoints.length - 1)) * plotW : plotW / 2);
    const y = padT + plotH - (p.totalPaise / maxVal) * plotH;
    return { x, y, ...p };
  });

  const linePath = coords.map((pt, i) => `${i === 0 ? "M" : "L"}${pt.x.toFixed(1)},${pt.y.toFixed(1)}`).join(" ");
  const areaPath =
    coords.length > 0
      ? `${linePath} L${coords[coords.length - 1].x.toFixed(1)},${(padT + plotH).toFixed(1)} L${coords[0].x.toFixed(1)},${(padT + plotH).toFixed(1)} Z`
      : "";

  return (
    <div className="kh-cashier-root" style={{ display: "grid", gap: 16 }}>
      <div className="kh-card no-print" style={{ display: "flex", justifyContent: "space-between", alignItems: "center", flexWrap: "wrap", gap: 10 }}>
        <strong style={{ fontSize: 14 }}>Cash Register Shift</strong>
        <CashShiftBar api={api} shifts={shifts} onShiftsChange={setShifts} onMessage={setNotice} />
      </div>
      {notice && (
        <div
          className="kh-card"
          style={{
            borderLeft: "4px solid var(--brand-primary)",
            display: "flex",
            justifyContent: "space-between",
            alignItems: "center",
            gap: 10
          }}
        >
          <span style={{ fontSize: 13 }}>{notice}</span>
          {lastReceipt && (
            <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowReceipt(true)}>
              Print Receipt ({lastReceipt.invoice_number})
            </button>
          )}
        </div>
      )}

      {/* Top 4 KPI Cards */}
      <section className="kh-grid-4">
        <KpiCard
          title="Today's Sales (My Account)"
          value={formatPaiseINR(metrics.todayPaise)}
          subtitle={metrics.pctVsYest}
          iconBg="#DBEAFE"
          iconColor="#2563EB"
          icon="₹"
          selected={activePopup === "today_sales"}
          onClick={() => setActivePopup("today_sales")}
        />
        <KpiCard
          title="This Month's Overview"
          value={formatPaiseINR(metrics.monthPaise)}
          subtitle={`${metrics.monthOrders} orders completed (${monthIso})`}
          iconBg="#EDE9FE"
          iconColor="#6D28D9"
          icon="📈"
          selected={activePopup === "month_overview"}
          onClick={() => setActivePopup("month_overview")}
        />
        <KpiCard
          title="Orders (Today / Month)"
          value={`${metrics.todayOrders} / ${metrics.monthOrders}`}
          subtitle={`Avg bill ${formatPaiseINR(metrics.avgOrderPaise)}`}
          iconBg="#DCFCE7"
          iconColor="#15803D"
          icon="🧾"
          selected={activePopup === "orders_summary"}
          onClick={() => setActivePopup("orders_summary")}
        />
        <KpiCard
          title="Counter Catalog & Khata"
          value={`${metrics.inStockCount} SKUs`}
          subtitle={`${customers.length} customers • ${metrics.offerCount} active offers`}
          iconBg="#FEF3C7"
          iconColor="#B45309"
          icon="🏷"
          selected={activePopup === "catalog_khata"}
          onClick={() => setActivePopup("catalog_khata")}
        />
      </section>

      {/* Main Split: POS Terminal + Sales Overview & Top Products */}
      <section className="kh-cashier-main-grid">
        {/* Left: Embedded Counter POS Terminal */}
        <div className="kh-card" style={{ display: "grid", gap: 12 }}>
          <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
            <div>
              <h2 style={{ margin: 0, fontSize: 18 }}>POS Terminal</h2>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                All-branch items shown with branch tags • Active offers apply automatically (F2 Search)
              </div>
            </div>
            <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => void loadWorkspace()}
                disabled={loading}
              >
                {loading ? "Syncing..." : "Refresh"}
              </button>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => setShowSlipLookup(true)}
              >
                Invoice / Slip Pickup
              </button>
              <button
                type="button"
                className="kh-btn"
                style={{ background: "#0F766E" }}
                onClick={() => setShowReceiveModal(true)}
              >
                Receive Payment
              </button>
            </div>
          </div>

          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <input
              ref={searchRef}
              className="kh-input"
              style={{ flex: 2, minWidth: 200 }}
              placeholder="Scan barcode or search available product / SKU (Enter to scan)..."
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  void handleBarcodeLookup();
                }
              }}
            />
            <select
              className="kh-select"
              style={{ flex: 1, minWidth: 180 }}
              value={customerId}
              onChange={(e) => setCustomerId(e.target.value)}
            >
              <option value="">Walk-in Customer (Cash / UPI)</option>
              {customers.map((c) => (
                <option key={c.customer_id} value={c.customer_id}>
                  {c.name} (Due: {formatPaiseINR(c.current_balance_paise)})
                </option>
              ))}
            </select>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              title="Add new customer immediately"
              onClick={() => setShowAddCustomer(true)}
            >
              + Customer
            </button>
          </div>

          {/* Available Stock Counter Shelf */}
          {items.some((i) => i.active !== false && i.current_stock_milli > 0) && (
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
              <span style={{ fontSize: 11, fontWeight: 700, color: "var(--brand-muted)" }}>Quick Tap:</span>
              {items
                .filter((i) => i.active !== false && i.current_stock_milli > 0)
                .slice(0, 6)
                .map((it) => (
                  <button
                    key={`cw-pin-${it.item_id}`}
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    style={{ padding: "4px 9px", fontSize: 11 }}
                    onClick={() => addItemToCart(it)}
                  >
                    + {it.name} ({formatPaiseINR(it.selling_price_paise)})
                  </button>
                ))}
            </div>
          )}
          <PosCatalogShelf
            items={filteredCatalog}
            branches={branches}
            onSelectItem={addItemToCart}
            maxHeight={220}
            emptyMessage="No matching in-stock items found."
          />

          {/* Cart Table */}
          <table className="kh-table">
            <thead>
              <tr>
                <th>Product</th>
                <th>Price</th>
                <th>Qty</th>
                <th>Total</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {cart.map((c, idx) => {
                const line = computeLinePreviewPaise({
                  qtyMilli: c.qtyMilli,
                  unitPricePaise: c.item.selling_price_paise,
                  discountPaise: c.discountPaise,
                  gstRateBps: c.item.gst_rate_bps,
                  taxInclusive: c.item.tax_inclusive
                });
                const offerBadge = formatItemOfferLabel(c.item);
                return (
                  <tr key={c.item.item_id}>
                    <td>
                      <div style={{ fontWeight: 600 }}>{c.item.name}</div>
                      <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                        {c.item.sku} • {resolveBranchName(c.item.branch_id, branches)}
                      </div>
                      {(offerBadge || c.discountPaise > 0) && (
                        <div style={{ fontSize: 11, color: "#15803D", fontWeight: 600 }}>
                          {offerBadge || "Offer"} (-{formatPaiseINR(c.discountPaise)})
                        </div>
                      )}
                    </td>
                    <td>{formatPaiseINR(c.item.selling_price_paise)}</td>
                    <td style={{ whiteSpace: "nowrap" }}>
                      <button
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        style={{ padding: "3px 8px" }}
                        onClick={() =>
                          setCart((prev) =>
                            prev.map((row, i) => {
                              if (i !== idx) return row;
                              const nextQty = Math.max(1000, row.qtyMilli - 1000);
                              return {
                                ...row,
                                qtyMilli: nextQty,
                                discountPaise: computeItemOfferDiscountPaise(row.item, nextQty)
                              };
                            })
                          )
                        }
                      >
                        -
                      </button>{" "}
                      <input
                        type="number"
                        step="0.001"
                        min="0.001"
                        aria-label={`Quantity for ${c.item.name}`}
                        className="kh-input"
                        style={{ width: 64, padding: "3px 6px", textAlign: "center", display: "inline-block" }}
                        value={Number((c.qtyMilli / 1000).toFixed(3))}
                        onChange={(e) => {
                          const parsed = Number(e.target.value);
                          if (!Number.isFinite(parsed) || parsed <= 0) return;
                          const nextQty = Math.max(1, Math.round(parsed * 1000));
                          setCart((prev) =>
                            prev.map((row, i) =>
                              i === idx
                                ? { ...row, qtyMilli: nextQty, discountPaise: computeItemOfferDiscountPaise(row.item, nextQty) }
                                : row
                            )
                          );
                        }}
                      />{" "}
                      <button
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        style={{ padding: "3px 8px" }}
                        onClick={() =>
                          setCart((prev) =>
                            prev.map((row, i) => {
                              if (i !== idx) return row;
                              const nextQty = row.qtyMilli + 1000;
                              return {
                                ...row,
                                qtyMilli: nextQty,
                                discountPaise: computeItemOfferDiscountPaise(row.item, nextQty)
                              };
                            })
                          )
                        }
                      >
                        +
                      </button>
                    </td>
                    <td style={{ fontWeight: 700 }}>{formatPaiseINR(line.totalPaise)}</td>
                    <td>
                      <button
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        style={{ padding: "3px 8px", color: "var(--brand-danger)" }}
                        onClick={() => setCart((prev) => prev.filter((_, i) => i !== idx))}
                      >
                        ×
                      </button>
                    </td>
                  </tr>
                );
              })}
              {cart.length === 0 && (
                <tr>
                  <td colSpan={5} style={{ textAlign: "center", color: "var(--brand-muted)", padding: "18px 8px" }}>
                    Tap any in-stock item above or scan a barcode to start a counter bill.
                  </td>
                </tr>
              )}
            </tbody>
          </table>

          {showDiscountInput && (
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, padding: "8px 10px", background: "var(--brand-surface)", borderRadius: 8 }}>
              <span style={{ fontSize: 12, fontWeight: 600 }}>Extra Bill Discount (INR):</span>
              <input
                type="number"
                min="0"
                step="1"
                className="kh-input"
                style={{ width: 120 }}
                value={billDiscountRs}
                onChange={(e) => setBillDiscountRs(e.target.value)}
              />
            </div>
          )}

          <div
            style={{
              display: "flex",
              justifyContent: "space-between",
              alignItems: "center",
              paddingTop: 10,
              borderTop: "1px solid var(--brand-border)",
              flexWrap: "wrap",
              gap: 10
            }}
          >
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              disabled={cart.length === 0}
              onClick={() => {
                setCart([]);
                setBillDiscountRs("0");
              }}
            >
              🗑 Clear Cart
            </button>
            <div style={{ textAlign: "right" }}>
              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                Taxable {formatPaiseINR(cartTotals.taxable)} + GST {formatPaiseINR(cartTotals.tax)}
                {(cartTotals.offerSavings > 0 || billDiscountPaise > 0) &&
                  ` • Saved ${formatPaiseINR(cartTotals.offerSavings + billDiscountPaise)}`}
              </div>
              <div style={{ fontSize: 22, fontWeight: 800, color: "var(--brand-text)" }}>
                Total: {formatPaiseINR(cartTotals.grand)}
              </div>
            </div>
          </div>

          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(120px, 1fr))", gap: 10 }}>
            {parkedCart ? (
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => {
                  setCart(parkedCart);
                  setParkedCart(null);
                }}
              >
                ▶ Resume Held ({parkedCart.length})
              </button>
            ) : (
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                disabled={cart.length === 0}
                onClick={() => {
                  setParkedCart(cart);
                  setCart([]);
                }}
              >
                ⏸ Hold Order
              </button>
            )}
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              onClick={() => setShowDiscountInput((v) => !v)}
            >
              🏷 Discount
            </button>
            <button
              type="button"
              className="kh-btn"
              disabled={cart.length === 0}
              onClick={openCheckoutModal}
              style={{ background: "#1D4ED8" }}
            >
              💳 Pay Now
            </button>
          </div>
        </div>

        {/* Right Column: Sales Overview Chart + Top Products */}
        <div style={{ display: "grid", gap: 16 }}>
          <div className="kh-card">
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10, flexWrap: "wrap", gap: 8 }}>
              <div>
                <h3 style={{ margin: 0, fontSize: 16 }}>Sales Overview</h3>
                <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                  Your account&apos;s daily revenue trend ({chartRange === "week" ? "Last 7 Days" : "Last 30 Days"})
                </div>
              </div>
              <div style={{ display: "flex", gap: 4 }}>
                <button
                  type="button"
                  className={chartRange === "week" ? "kh-tab-btn active" : "kh-tab-btn"}
                  style={{ padding: "4px 10px", fontSize: 11 }}
                  onClick={() => setChartRange("week")}
                >
                  This Week
                </button>
                <button
                  type="button"
                  className={chartRange === "month" ? "kh-tab-btn active" : "kh-tab-btn"}
                  style={{ padding: "4px 10px", fontSize: 11 }}
                  onClick={() => setChartRange("month")}
                >
                  This Month
                </button>
              </div>
            </div>

            <svg viewBox={`0 0 ${svgW} ${svgH}`} style={{ width: "100%", height: "auto", display: "block" }}>
              <defs>
                <linearGradient id="cashierSalesGrad" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="#2563EB" stopOpacity="0.24" />
                  <stop offset="100%" stopColor="#2563EB" stopOpacity="0.01" />
                </linearGradient>
              </defs>
              {[0, 0.25, 0.5, 0.75, 1].map((t) => {
                const y = padT + plotH - t * plotH;
                const val = Math.round((t * maxVal) / 100);
                return (
                  <g key={t}>
                    <line x1={padL} y1={y} x2={svgW - padR} y2={y} stroke="#E2E8F0" strokeDasharray="3 3" />
                    <text x={padL - 6} y={y + 3} textAnchor="end" fontSize="9" fill="#64748B">
                      ₹{val >= 1000 ? `${(val / 1000).toFixed(1)}k` : val}
                    </text>
                  </g>
                );
              })}
              {areaPath && <path d={areaPath} fill="url(#cashierSalesGrad)" />}
              {linePath && <path d={linePath} fill="none" stroke="#1D4ED8" strokeWidth="2.5" strokeLinejoin="round" />}
              {coords.map((pt, idx) => {
                const showLabel = chartRange === "week" || idx % 5 === 0 || idx === coords.length - 1;
                const isPeak = idx === peakIdx && pt.totalPaise > 0;
                return (
                  <g key={pt.key}>
                    {(chartRange === "week" || isPeak || pt.totalPaise > 0) && (
                      <circle
                        cx={pt.x}
                        cy={pt.y}
                        r={isPeak ? 4.5 : 3}
                        fill={isPeak ? "#1D4ED8" : "#fff"}
                        stroke="#1D4ED8"
                        strokeWidth="2"
                      />
                    )}
                    {isPeak && (
                      <g transform={`translate(${Math.min(Math.max(pt.x - 36, padL), svgW - 86)}, ${Math.max(2, pt.y - 24)})`}>
                        <rect width="74" height="18" rx="5" fill="#1D4ED8" />
                        <text x="37" y="12" textAnchor="middle" fontSize="9.5" fontWeight="700" fill="#fff">
                          {formatPaiseINR(pt.totalPaise)}
                        </text>
                      </g>
                    )}
                    {showLabel && (
                      <text x={pt.x} y={svgH - 6} textAnchor="middle" fontSize="9.5" fill="#64748B">
                        {pt.label}
                      </text>
                    )}
                  </g>
                );
              })}
            </svg>
          </div>

          <div className="kh-card">
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
              <h3 style={{ margin: 0, fontSize: 16 }}>Top Products (My Counter)</h3>
              <Link href="/sales" style={{ fontSize: 12, color: "var(--brand-primary)", fontWeight: 600, textDecoration: "none" }}>
                View All ›
              </Link>
            </div>
            {topProducts.length === 0 ? (
              <div style={{ fontSize: 12, color: "var(--brand-muted)", padding: "12px 0" }}>
                Complete your first sale to see your top-selling counter products.
              </div>
            ) : (
              <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
                {topProducts.map((tp) => (
                  <div
                    key={tp.itemId}
                    style={{
                      display: "flex",
                      justifyContent: "space-between",
                      alignItems: "center",
                      padding: "8px 10px",
                      borderRadius: 8,
                      background: "var(--brand-surface)"
                    }}
                  >
                    <div>
                      <div style={{ fontWeight: 600, fontSize: 13 }}>{tp.name}</div>
                      <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{formatMilliQty(tp.qtyMilli, tp.uom)} sold</div>
                    </div>
                    <strong style={{ fontSize: 13 }}>{formatPaiseINR(tp.revenuePaise)}</strong>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      </section>

      {/* Bottom Inventory Summary */}
      <section className="kh-card">
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
          <h3 style={{ margin: 0, fontSize: 16 }}>Inventory Summary</h3>
          <Link href="/inventory" style={{ fontSize: 12, color: "var(--brand-primary)", fontWeight: 600, textDecoration: "none" }}>
            View All Stock ›
          </Link>
        </div>
        <div className="kh-grid-4">
          {[
            {
              key: "inv_total" as const,
              count: metrics.totalProducts,
              label: "Total Products",
              color: "#1D4ED8",
              bg: "#F8FAFC",
              border: "#E2E8F0"
            },
            {
              key: "inv_in_stock" as const,
              count: metrics.inStockCount,
              label: "In Stock",
              color: "#15803D",
              bg: "#F0FDF4",
              border: "#BBF7D0"
            },
            {
              key: "inv_low_stock" as const,
              count: metrics.lowStockCount,
              label: "Low Stock",
              color: "#D97706",
              bg: "#FFFBEB",
              border: "#FDE68A"
            },
            {
              key: "inv_out_of_stock" as const,
              count: metrics.outOfStockCount,
              label: "Out of Stock",
              color: "#DC2626",
              bg: "#FEF2F2",
              border: "#FECACA"
            }
          ].map((tile) => {
            const isSel = activePopup === tile.key;
            return (
              <button
                key={tile.key}
                type="button"
                onClick={() => setActivePopup(tile.key)}
                aria-pressed={isSel}
                className={`kh-card-clickable${isSel ? " is-selected" : ""}`}
                style={{
                  padding: "12px 14px",
                  borderRadius: 10,
                  background: tile.bg,
                  border: `1px solid ${isSel ? "var(--brand-primary)" : tile.border}`
                }}
              >
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", gap: 6 }}>
                  <div style={{ fontSize: 22, fontWeight: 800, color: tile.color }}>{tile.count}</div>
                  <span style={{ fontSize: 11, fontWeight: 600, color: tile.color }}>View ›</span>
                </div>
                <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 2 }}>{tile.label}</div>
              </button>
            );
          })}
        </div>
      </section>

      {/* Pay Now Modal */}
      {showPayModal && (
        <div
          className="no-print"
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.5)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 85
          }}
        >
          <form
            onSubmit={finalizeSale}
            className="kh-card"
            style={{ width: "100%", maxWidth: 460, padding: 20, boxShadow: "0 20px 40px rgba(0,0,0,0.22)" }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <h3 style={{ margin: 0 }}>Complete Counter Payment</h3>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowPayModal(false)}>
                ×
              </button>
            </div>
            <div style={{ fontSize: 13, marginBottom: 12, padding: 10, background: "var(--brand-surface)", borderRadius: 8 }}>
              <div style={{ display: "flex", justifyContent: "space-between" }}>
                <span>Store / Workspace:</span>
                <strong>{branding.companyName}</strong>
              </div>
              <div style={{ display: "flex", justifyContent: "space-between", fontSize: 18, fontWeight: 800, marginTop: 6 }}>
                <span>Payable Total:</span>
                <span style={{ color: "var(--brand-primary)" }}>{formatPaiseINR(cartTotals.grand)}</span>
              </div>
            </div>

            <div style={{ marginBottom: 10 }}>
              <label style={{ display: "block", fontSize: 11, fontWeight: 600, marginBottom: 4 }}>
                Customer Account (required for Khata Credit)
              </label>
              <div style={{ display: "flex", gap: 6 }}>
                <select className="kh-select" value={customerId} onChange={(e) => setCustomerId(e.target.value)}>
                  <option value="">Walk-in Customer (Cash / UPI only)</option>
                  {customers.map((c) => (
                    <option key={c.customer_id} value={c.customer_id}>
                      {c.name} — Due {formatPaiseINR(c.current_balance_paise)} / Limit {formatPaiseINR(c.credit_limit_paise)}
                    </option>
                  ))}
                </select>
                <button
                  type="button"
                  className="kh-btn kh-btn-secondary"
                  style={{ whiteSpace: "nowrap" }}
                  onClick={() => setShowAddCustomer(true)}
                >
                  + New
                </button>
              </div>
            </div>

            <div style={{ display: "flex", gap: 6, flexWrap: "wrap", marginBottom: 8 }}>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => {
                  setCashRs((cartTotals.grand / 100).toFixed(2));
                  setUpiRs("0");
                  setCreditRs("0");
                }}
              >
                Full Cash
              </button>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={() => {
                  setCashRs("0");
                  setUpiRs((cartTotals.grand / 100).toFixed(2));
                  setCreditRs("0");
                }}
              >
                Full UPI
              </button>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                disabled={!customerId}
                title={customerId ? "Post full amount to customer Khata" : "Select a customer above for Khata credit"}
                onClick={() => {
                  setCashRs("0");
                  setUpiRs("0");
                  setCreditRs((cartTotals.grand / 100).toFixed(2));
                }}
              >
                Full Khata Credit
              </button>
            </div>
            {!customerId && (
              <div style={{ fontSize: 11, color: "#B45309", marginBottom: 10 }}>
                Select a customer account above to enable <strong>Full Khata Credit</strong>.
              </div>
            )}

            <div className="kh-form-row" style={{ marginBottom: 10 }}>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Cash (INR)</label>
                <input type="number" step="0.01" min="0" className="kh-input" value={cashRs} onChange={(e) => setCashRs(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>UPI / Digital (INR)</label>
                <input type="number" step="0.01" min="0" className="kh-input" value={upiRs} onChange={(e) => setUpiRs(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Khata Credit (INR)</label>
                <input type="number" step="0.01" min="0" className="kh-input" value={creditRs} onChange={(e) => setCreditRs(e.target.value)} />
              </div>
            </div>

            <label style={{ display: "flex", gap: 6, alignItems: "center", fontSize: 12, marginBottom: 14 }}>
              <input type="checkbox" checked={enforceCredit} onChange={(e) => setEnforceCredit(e.target.checked)} />
              Enforce customer credit limit
            </label>

            {Math.round(Math.max(0, Number(upiRs || 0)) * 100) > 0 && readCounterPrefs().upiVpa && (
              <UpiQrCard
                vpa={readCounterPrefs().upiVpa}
                payeeName={branding.companyName}
                amountPaise={Math.round(Math.max(0, Number(upiRs || 0)) * 100)}
                note="Counter UPI Payment"
              />
            )}

            <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowPayModal(false)}>
                Cancel
              </button>
              <button type="submit" className="kh-btn" disabled={checkoutBusy}>
                {checkoutBusy ? "Finalizing..." : "Finalize & Issue GST Invoice"}
              </button>
            </div>
          </form>
        </div>
      )}

      {showReceipt && lastReceipt && (
        <InvoiceReceiptModal
          invoice={lastReceipt}
          branding={branding}
          taxProfile={taxProfile}
          customerPhone={customers.find((c) => c.customer_id === lastReceipt.customer_id)?.phone}
          onClose={() => setShowReceipt(false)}
        />
      )}

      {/* Receive Khata Payment Modal */}
      {showReceiveModal && (
        <div
          className="no-print"
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.5)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 85
          }}
        >
          <form
            onSubmit={handleReceiveKhataPayment}
            className="kh-card"
            style={{ width: "100%", maxWidth: 440, padding: 20, boxShadow: "0 20px 40px rgba(0,0,0,0.22)" }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <h3 style={{ margin: 0 }}>Receive Customer Payment (Khata)</h3>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowReceiveModal(false)}>
                ×
              </button>
            </div>
            <div style={{ display: "grid", gap: 10 }}>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Customer *</label>
                <select
                  className="kh-select"
                  value={payCustId}
                  onChange={(e) => {
                    const id = e.target.value;
                    setPayCustId(id);
                    const found = customers.find((c) => c.customer_id === id);
                    if (found && found.current_balance_paise > 0) {
                      setPayAmountRs((found.current_balance_paise / 100).toFixed(2));
                    }
                  }}
                  required
                >
                  <option value="">Select customer</option>
                  {customers.map((c) => (
                    <option key={c.customer_id} value={c.customer_id}>
                      {c.name} — Due {formatPaiseINR(c.current_balance_paise)}
                    </option>
                  ))}
                </select>
              </div>
              <div className="kh-form-2">
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Amount Received (INR) *</label>
                  <input
                    type="number"
                    step="0.01"
                    min="1"
                    className="kh-input"
                    placeholder="e.g. 500"
                    value={payAmountRs}
                    onChange={(e) => setPayAmountRs(e.target.value)}
                    required
                  />
                </div>
                <div>
                  <label style={{ fontSize: 11, fontWeight: 600 }}>Payment Mode</label>
                  <select className="kh-select" value={payMode} onChange={(e) => setPayMode(e.target.value as "CASH" | "UPI")}>
                    <option value="CASH">Cash</option>
                    <option value="UPI">Digital / UPI</option>
                  </select>
                </div>
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Notes</label>
                <input className="kh-input" value={payNotes} onChange={(e) => setPayNotes(e.target.value)} />
              </div>
            </div>
            <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 14 }}>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setShowReceiveModal(false)}>
                Cancel
              </button>
              <button type="submit" className="kh-btn" disabled={payBusy}>
                {payBusy ? "Recording..." : "Record Payment"}
              </button>
            </div>
          </form>
        </div>
      )}
      <InvoiceSlipLookupModal
        open={showSlipLookup}
        onClose={() => setShowSlipLookup(false)}
        onSettled={(m) => {
          setNotice(m);
          void loadWorkspace();
        }}
      />
      <QuickCustomerModal
        open={showAddCustomer}
        onClose={() => setShowAddCustomer(false)}
        onCreated={(created) => {
          setCustomers((prev) => [created, ...prev]);
          setCustomerId(created.customer_id);
          setPayCustId(created.customer_id);
          setNotice(`Customer "${created.name}" created and selected for this bill.`);
        }}
      />
      {activePopup && (
        <div
          className="no-print"
          onClick={() => setActivePopup(null)}
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.55)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 90
          }}
        >
          <div
            className="kh-card"
            onClick={(e) => e.stopPropagation()}
            style={{
              width: "100%",
              maxWidth: 780,
              maxHeight: "86vh",
              overflowY: "auto",
              padding: 20,
              boxShadow: "0 20px 48px rgba(0,0,0,0.28)",
              display: "grid",
              gap: 14
            }}
          >
            {(() => {
              const sumPayments = (list: SaleInvoice[]) =>
                list.reduce(
                  (acc, inv) => ({
                    cash: acc.cash + (inv.payments?.cash_paise || 0),
                    digital: acc.digital + (inv.payments?.digital_paise || 0),
                    credit: acc.credit + (inv.payments?.credit_to_khata_paise || 0)
                  }),
                  { cash: 0, digital: 0, credit: 0 }
                );

              const invConfig: Record<
                "inv_total" | "inv_in_stock" | "inv_low_stock" | "inv_out_of_stock",
                { title: string; subtitle: string; rows: InventoryItem[]; emptyText: string }
              > = {
                inv_total: {
                  title: "Total Products — All Active SKUs",
                  subtitle: `${metrics.totalProducts} active products across branches`,
                  rows: metrics.activeSkus,
                  emptyText: "No active SKUs found."
                },
                inv_in_stock: {
                  title: "In-Stock Products",
                  subtitle: `${metrics.inStockCount} SKUs currently available for counter billing`,
                  rows: metrics.inStockSkus,
                  emptyText: "No in-stock items right now."
                },
                inv_low_stock: {
                  title: "Low Stock Alerts",
                  subtitle: `${metrics.lowStockCount} SKUs at or below reorder threshold`,
                  rows: metrics.lowStockSkus,
                  emptyText: "No low-stock SKUs."
                },
                inv_out_of_stock: {
                  title: "Out of Stock Items",
                  subtitle: `${metrics.outOfStockCount} SKUs currently out of stock`,
                  rows: metrics.outOfStockSkus,
                  emptyText: "Great — no items are out of stock."
                }
              };

              const meta: Record<CashierPopupTab, { title: string; subtitle: string; href: string; hrefLabel: string }> = {
                today_sales: {
                  title: "Today's Sales — Account Breakdown",
                  subtitle: `${todayIso} • ${metrics.todayOrders} settled orders totaling ${formatPaiseINR(metrics.todayPaise)}`,
                  href: "/sales",
                  hrefLabel: "Open Sales & Returns ›"
                },
                month_overview: {
                  title: `This Month's Overview (${monthIso})`,
                  subtitle: `${metrics.monthOrders} orders completed • Total ${formatPaiseINR(metrics.monthPaise)}`,
                  href: "/sales",
                  hrefLabel: "View Full Sales History ›"
                },
                orders_summary: {
                  title: "Orders (Today / Month)",
                  subtitle: `Today: ${metrics.todayOrders} • This Month: ${metrics.monthOrders} • Avg Bill: ${formatPaiseINR(metrics.avgOrderPaise)}`,
                  href: "/sales",
                  hrefLabel: "Open Sales & Returns ›"
                },
                catalog_khata: {
                  title: "Counter Catalog, Active Offers & Khata Customers",
                  subtitle: `${metrics.inStockCount} in-stock SKUs • ${customers.length} customers • ${metrics.offerCount} active offers`,
                  href: "/khatabook",
                  hrefLabel: "Open Khatabook Ledgers ›"
                },
                inv_total: { ...invConfig.inv_total, href: "/inventory", hrefLabel: "Manage Inventory ›" },
                inv_in_stock: { ...invConfig.inv_in_stock, href: "/inventory", hrefLabel: "Manage Inventory ›" },
                inv_low_stock: { ...invConfig.inv_low_stock, href: "/inventory", hrefLabel: "Restock in Inventory ›" },
                inv_out_of_stock: { ...invConfig.inv_out_of_stock, href: "/inventory", hrefLabel: "Restock in Inventory ›" }
              };

              const header = meta[activePopup];
              const renderInvoiceTable = (list: SaleInvoice[], emptyMsg: string) =>
                list.length === 0 ? (
                  <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
                    {emptyMsg}
                  </div>
                ) : (
                  <table className="kh-table">
                    <thead>
                      <tr>
                        <th>Invoice #</th>
                        <th>Branch / Date</th>
                        <th>Customer</th>
                        <th>Payment Split</th>
                        <th>Total</th>
                      </tr>
                    </thead>
                    <tbody>
                      {list.slice(0, 25).map((inv) => {
                        const cust = inv.customer_id ? customerMap.get(inv.customer_id) : undefined;
                        return (
                          <tr key={inv.invoice_id}>
                            <td>
                              <strong>{inv.invoice_number}</strong>
                              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{inv.lines?.length || 0} item(s)</div>
                            </td>
                            <td>
                              <div>{resolveBranchName(inv.branch_id, branches)}</div>
                              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{inv.business_date || inv.created_at?.slice(0, 10)}</div>
                            </td>
                            <td>{cust ? cust.name : "Walk-in Customer"}</td>
                            <td style={{ fontSize: 11 }}>
                              {inv.payments?.cash_paise > 0 && <div>Cash: {formatPaiseINR(inv.payments.cash_paise)}</div>}
                              {inv.payments?.digital_paise > 0 && <div>UPI: {formatPaiseINR(inv.payments.digital_paise)}</div>}
                              {inv.payments?.credit_to_khata_paise > 0 && (
                                <div style={{ color: "#B45309" }}>Khata: {formatPaiseINR(inv.payments.credit_to_khata_paise)}</div>
                              )}
                            </td>
                            <td>
                              <strong>{formatPaiseINR(inv.grand_total_paise)}</strong>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                );

              const renderInventoryTable = (rows: InventoryItem[], emptyText: string) =>
                rows.length === 0 ? (
                  <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
                    {emptyText}
                  </div>
                ) : (
                  <table className="kh-table">
                    <thead>
                      <tr>
                        <th>Product</th>
                        <th>Branch</th>
                        <th>Stock / Alert</th>
                        <th>Price</th>
                        <th />
                      </tr>
                    </thead>
                    <tbody>
                      {rows.map((it) => {
                        const offer = formatItemOfferLabel(it);
                        const out = it.current_stock_milli <= 0;
                        const low = !out && it.current_stock_milli <= it.reorder_level_milli;
                        return (
                          <tr key={it.item_id}>
                            <td>
                              <div style={{ fontWeight: 700 }}>{it.name}</div>
                              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                                {it.sku}
                                {offer ? ` • 🏷 ${offer}` : ""}
                              </div>
                            </td>
                            <td>
                              <span className="kh-badge" style={{ background: "#E0F2FE", color: "#0369A1", fontSize: 11 }}>
                                {resolveBranchName(it.branch_id, branches)}
                              </span>
                            </td>
                            <td>
                              <span style={{ fontWeight: 700, color: out ? "#DC2626" : low ? "#D97706" : "#15803D" }}>
                                {formatMilliQty(it.current_stock_milli, it.uom)}
                              </span>
                              <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                                Alert ≤ {formatMilliQty(it.reorder_level_milli, it.uom)}
                              </div>
                            </td>
                            <td>
                              <strong>{formatPaiseINR(it.selling_price_paise)}</strong>
                            </td>
                            <td style={{ textAlign: "right" }}>
                              <button
                                type="button"
                                className="kh-btn kh-btn-secondary"
                                disabled={out}
                                onClick={() => {
                                  addItemToCart(it);
                                  setActivePopup(null);
                                }}
                              >
                                + Add to Bill
                              </button>
                            </td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                );

              return (
                <>
                  <div style={{ display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 12 }}>
                    <div>
                      <h3 style={{ margin: 0, fontSize: 18 }}>{header.title}</h3>
                      <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 2 }}>{header.subtitle}</div>
                    </div>
                    <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setActivePopup(null)}>
                      ×
                    </button>
                  </div>

                  {activePopup === "today_sales" && (() => {
                    const split = sumPayments(metrics.todayList);
                    return (
                      <>
                        <div className="kh-grid-4">
                          <div style={{ padding: 10, borderRadius: 8, background: "#EFF6FF" }}>
                            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Today Total</div>
                            <strong style={{ fontSize: 16 }}>{formatPaiseINR(metrics.todayPaise)}</strong>
                          </div>
                          <div style={{ padding: 10, borderRadius: 8, background: "#F0FDF4" }}>
                            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Cash</div>
                            <strong style={{ fontSize: 16 }}>{formatPaiseINR(split.cash)}</strong>
                          </div>
                          <div style={{ padding: 10, borderRadius: 8, background: "#F5F3FF" }}>
                            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>UPI / Digital</div>
                            <strong style={{ fontSize: 16 }}>{formatPaiseINR(split.digital)}</strong>
                          </div>
                          <div style={{ padding: 10, borderRadius: 8, background: "#FFFBEB" }}>
                            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Khata Credit</div>
                            <strong style={{ fontSize: 16 }}>{formatPaiseINR(split.credit)}</strong>
                          </div>
                        </div>
                        {renderInvoiceTable(metrics.todayList, "No orders billed under your account today yet.")}
                      </>
                    );
                  })()}

                  {activePopup === "month_overview" && (() => {
                    const split = sumPayments(metrics.monthList);
                    return (
                      <>
                        <div className="kh-grid-4">
                          <div style={{ padding: 10, borderRadius: 8, background: "#F5F3FF" }}>
                            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Month Revenue</div>
                            <strong style={{ fontSize: 16 }}>{formatPaiseINR(metrics.monthPaise)}</strong>
                          </div>
                          <div style={{ padding: 10, borderRadius: 8, background: "#F0FDF4" }}>
                            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Cash Collected</div>
                            <strong style={{ fontSize: 16 }}>{formatPaiseINR(split.cash)}</strong>
                          </div>
                          <div style={{ padding: 10, borderRadius: 8, background: "#EFF6FF" }}>
                            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>UPI / Digital</div>
                            <strong style={{ fontSize: 16 }}>{formatPaiseINR(split.digital)}</strong>
                          </div>
                          <div style={{ padding: 10, borderRadius: 8, background: "#FFFBEB" }}>
                            <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>Khata Credit</div>
                            <strong style={{ fontSize: 16 }}>{formatPaiseINR(split.credit)}</strong>
                          </div>
                        </div>
                        {monthDailyBreakdown.length === 0 ? (
                          <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 12, background: "var(--brand-surface)", borderRadius: 8 }}>
                            No sales recorded for {monthIso} yet.
                          </div>
                        ) : (
                          <table className="kh-table">
                            <thead>
                              <tr>
                                <th>Date</th>
                                <th>Orders</th>
                                <th>Cash</th>
                                <th>UPI</th>
                                <th>Khata</th>
                                <th>Total</th>
                              </tr>
                            </thead>
                            <tbody>
                              {monthDailyBreakdown.map((d) => (
                                <tr key={d.date}>
                                  <td><strong>{d.date}</strong></td>
                                  <td>{d.orders}</td>
                                  <td>{formatPaiseINR(d.cashPaise)}</td>
                                  <td>{formatPaiseINR(d.digitalPaise)}</td>
                                  <td>{formatPaiseINR(d.creditPaise)}</td>
                                  <td><strong>{formatPaiseINR(d.totalPaise)}</strong></td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        )}
                      </>
                    );
                  })()}

                  {activePopup === "orders_summary" &&
                    renderInvoiceTable(
                      [...metrics.monthList].sort((a, b) => (b.created_at || "").localeCompare(a.created_at || "")),
                      "No orders completed this month yet."
                    )}

                  {activePopup === "catalog_khata" && (
                    <div style={{ display: "grid", gap: 14 }}>
                      <div>
                        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 6 }}>
                          <strong style={{ fontSize: 13 }}>Khata Customers ({customers.length})</strong>
                          <button
                            type="button"
                            className="kh-btn kh-btn-secondary"
                            onClick={() => {
                              setActivePopup(null);
                              setShowAddCustomer(true);
                            }}
                          >
                            + Add Customer
                          </button>
                        </div>
                        {customers.length === 0 ? (
                          <div style={{ fontSize: 13, color: "var(--brand-muted)", padding: 10, background: "var(--brand-surface)", borderRadius: 8 }}>
                            No customers created yet.
                          </div>
                        ) : (
                          <table className="kh-table">
                            <thead>
                              <tr>
                                <th>Name</th>
                                <th>Phone</th>
                                <th>Current Due</th>
                                <th>Credit Limit</th>
                                <th />
                              </tr>
                            </thead>
                            <tbody>
                              {customers.map((c) => (
                                <tr key={c.customer_id}>
                                  <td><strong>{c.name}</strong></td>
                                  <td>{c.phone}</td>
                                  <td style={{ color: c.current_balance_paise > 0 ? "#B45309" : "#15803D", fontWeight: 600 }}>
                                    {formatPaiseINR(c.current_balance_paise)}
                                  </td>
                                  <td>{formatPaiseINR(c.credit_limit_paise)}</td>
                                  <td style={{ textAlign: "right" }}>
                                    <button
                                      type="button"
                                      className="kh-btn kh-btn-secondary"
                                      onClick={() => {
                                        setCustomerId(c.customer_id);
                                        setActivePopup(null);
                                      }}
                                    >
                                      Select for Bill
                                    </button>
                                  </td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        )}
                      </div>

                      <div>
                        <strong style={{ fontSize: 13, display: "block", marginBottom: 6 }}>
                          Active Item Offers ({metrics.offerSkus.length})
                        </strong>
                        {renderInventoryTable(metrics.offerSkus, "No promotional item offers configured right now.")}
                      </div>
                    </div>
                  )}

                  {(activePopup === "inv_total" ||
                    activePopup === "inv_in_stock" ||
                    activePopup === "inv_low_stock" ||
                    activePopup === "inv_out_of_stock") &&
                    renderInventoryTable(invConfig[activePopup].rows, invConfig[activePopup].emptyText)}

                  <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, paddingTop: 6, borderTop: "1px solid var(--brand-border)" }}>
                    <Link href={header.href} className="kh-btn kh-btn-secondary" style={{ textDecoration: "none" }}>
                      {header.hrefLabel}
                    </Link>
                    <button type="button" className="kh-btn" onClick={() => setActivePopup(null)}>
                      Close
                    </button>
                  </div>
                </>
              );
            })()}
          </div>
        </div>
      )}
    </div>
  );
}
