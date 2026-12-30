"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  WORLD_STANDARD_MENU,
  decodeJwtClaims,
  getUiDictionary,
  hasPermission,
  formatPaiseINR,
  type AuthSession,
  type Customer,
  type InventoryItem,
  type NotificationReceipt,
  type TenantBranding,
  type UiLocale
} from "@khata/shared-types";
import { buildThemeTokens, toWebCssVariables } from "@khata/theme-tokens";
import { useAuth } from "../context/AuthContext";
import { readCounterPrefs, writeCounterPrefs } from "../lib/counterPrefs";
import { ErrorBoundary } from "./ErrorBoundary";
import { resolveGatewayUrl } from "../lib/gatewayUrl";

interface AppShellProps {
  branding?: TenantBranding;
  userPermissions?: string[];
  isPlatformManager?: boolean;
  todayProfitPaise?: number;
  children?: React.ReactNode;
}

export function ErpAppShell({
  branding: propBranding,
  userPermissions: propPerms,
  isPlatformManager: propPlatform,
  todayProfitPaise,
  children
}: AppShellProps) {
  const auth = useAuth();
  const pathname = usePathname();
  const router = useRouter();
  const [liveTodayProfit, setLiveTodayProfit] = useState<number | undefined>(todayProfitPaise);
  const [liveMyTodaySales, setLiveMyTodaySales] = useState<number | undefined>(undefined);
  const [notifications, setNotifications] = useState<NotificationReceipt[]>([]);
  const [notifOpen, setNotifOpen] = useState(false);
  const [notifSeenAt, setNotifSeenAt] = useState<number>(0);
  const [searchOpen, setSearchOpen] = useState(false);
  const [quickQuery, setQuickQuery] = useState("");
  const [quickItems, setQuickItems] = useState<InventoryItem[]>([]);
  const [quickCustomers, setQuickCustomers] = useState<Customer[]>([]);
  const [navOpen, setNavOpen] = useState(false);
  const [eodOpenNudge, setEodOpenNudge] = useState(false);
  const [helpOpen, setHelpOpen] = useState(false);
  const [uiLocale, setUiLocale] = useState<UiLocale>("en");
  const [practiceBanner, setPracticeBanner] = useState(false);

  useEffect(() => {
    const syncPrefs = () => {
      const p = readCounterPrefs();
      setUiLocale(p.uiLocale);
      setPracticeBanner(p.practiceModeBanner);
    };
    syncPrefs();
    window.addEventListener("khata:prefs-updated", syncPrefs);
    return () => window.removeEventListener("khata:prefs-updated", syncPrefs);
  }, []);

  const branding = propBranding ?? auth.branding;
  const userPermissions = propPerms ?? auth.session?.permissions ?? ["*"];
  const isPlatformManager =
    propPlatform ??
    Boolean(
      auth.session?.is_platform_manager ||
        auth.session?.role_name === "SOFTWARE_MANAGER" ||
        auth.session?.role_name === "PLATFORM_MANAGER"
    );
  const canSeeProfit = hasPermission(userPermissions, "reports:profit:read");
  const canCloseEod = hasPermission(userPermissions, "reports:eod:close") || hasPermission(userPermissions, "reports:sales:read");

  useEffect(() => {
    if (auth.authReady && !auth.session?.access_token) {
      router.replace("/login");
    }
  }, [auth.authReady, auth.session, router]);

  useEffect(() => {
    setNavOpen(false);
    setNotifOpen(false);
  }, [pathname]);

  useEffect(() => {
    setLiveTodayProfit(todayProfitPaise);
  }, [todayProfitPaise]);

  useEffect(() => {
    if (!auth.session?.access_token) return;
    const refreshHeaderMetric = () => {
      const today = new Date().toISOString().slice(0, 10);
      if (todayProfitPaise === undefined && canSeeProfit) {
        void auth.api
          .getProfitBreakdown(today)
          .then((rep) => setLiveTodayProfit(rep.summary?.net_profit_paise ?? 0))
          .catch(() => {
            // ignore if unauthorized
          });
      } else if (!canSeeProfit) {
        void auth.api
          .listSales(today)
          .then((res) => {
            const uid = auth.session?.user_id;
            const total = (res.sales || [])
              .filter((s) => (!uid || s.cashier_id === uid) && s.status !== "VOIDED" && s.status !== "FULL_RETURN")
              .reduce((sum, s) => sum + (s.grand_total_paise || 0), 0);
            setLiveMyTodaySales(total);
          })
          .catch(() => {
            // ignore offline
          });
      }
    };
    refreshHeaderMetric();
    if (canCloseEod && auth.session?.role_name !== "CUSTOMER") {
      const d = new Date();
      const localToday = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
      if (d.getHours() >= 19) {
        void auth.api
          .getEodSnapshot(localToday)
          .then(() => setEodOpenNudge(false))
          .catch(() => setEodOpenNudge(true));
      } else {
        setEodOpenNudge(false);
      }
    }
    window.addEventListener("khata:sales-updated", refreshHeaderMetric);
    return () => window.removeEventListener("khata:sales-updated", refreshHeaderMetric);
  }, [todayProfitPaise, canSeeProfit, canCloseEod, auth.session, auth.api]);

  useEffect(() => {
    if (!auth.session?.access_token) return;
    try {
      const savedSeen = window.localStorage.getItem(`khata_notif_seen_${auth.session.user_id}`);
      if (savedSeen) setNotifSeenAt(Number(savedSeen) || 0);
    } catch {
      // ignore storage errors
    }
    void auth.api
      .listNotifications()
      .then((res) => setNotifications(res.notifications || []))
      .catch(() => {
        // ignore if audit-service offline
      });
  }, [auth.session, auth.api]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setSearchOpen((v) => !v);
      } else if (e.key === "Escape") {
        setSearchOpen(false);
        setNavOpen(false);
        setNotifOpen(false);
        setHelpOpen(false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  useEffect(() => {
    if (!searchOpen || !auth.session?.access_token) return;
    const q = quickQuery.trim();
    void Promise.allSettled([
      auth.api.listItems({ q: q || undefined, limit: 6 }),
      auth.api.listCustomers(q || undefined)
    ]).then(([iRes, cRes]) => {
      if (iRes.status === "fulfilled") setQuickItems(iRes.value.items || []);
      if (cRes.status === "fulfilled") setQuickCustomers((cRes.value.customers || []).slice(0, 6));
    });
  }, [searchOpen, quickQuery, auth.session, auth.api]);

  const claims = auth.session?.access_token ? decodeJwtClaims(auth.session.access_token) : {};
  const userEmail = typeof claims.email === "string" ? claims.email.toLowerCase() : "";

  const myNotifications = notifications.filter((n) => {
    if (hasPermission(userPermissions, "tenant:admin:manage")) return true;
    const rec = (n.recipient || "").trim();
    const recLower = rec.toLowerCase();
    return (
      rec === "ALL" ||
      rec === auth.session?.user_id ||
      rec === auth.session?.role_name ||
      (userEmail && recLower === userEmail)
    );
  });

  const unreadCount = myNotifications.filter((n) => new Date(n.sent_at).getTime() > notifSeenAt).length;

  function markNotificationsRead() {
    const nowMs = Date.now();
    setNotifSeenAt(nowMs);
    if (auth.session?.user_id) {
      try {
        window.localStorage.setItem(`khata_notif_seen_${auth.session.user_id}`, String(nowMs));
      } catch {
        // ignore
      }
    }
  }

  const tokens = buildThemeTokens(branding);
  const cssVars = toWebCssVariables(tokens) as React.CSSProperties;

  if (!auth.authReady || !auth.session?.access_token) {
    return null;
  }

  const visibleMenu = WORLD_STANDARD_MENU.filter((item) => {
    if (item.platformOnly) return isPlatformManager;
    return hasPermission(userPermissions, item.requiredPermission);
  });

  return (
    <div className="kh-shell" style={cssVars}>
      <div className="kh-mobile-bar no-print">
        <div style={{ display: "flex", alignItems: "center", gap: 10, minWidth: 0 }}>
          <button
            type="button"
            aria-label="Open navigation menu"
            onClick={() => setNavOpen(true)}
            style={{
              background: "rgba(255,255,255,0.14)",
              color: "#fff",
              border: "1px solid rgba(255,255,255,0.25)",
              borderRadius: 6,
              padding: "6px 10px",
              fontSize: 15,
              fontWeight: 700,
              cursor: "pointer"
            }}
          >
            ☰
          </button>
          <span style={{ fontWeight: 700, fontSize: 15, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
            {branding.companyName}
          </span>
        </div>
        <button
          type="button"
          className="kh-btn kh-btn-secondary"
          style={{ padding: "5px 10px", fontSize: 12 }}
          onClick={() => setSearchOpen(true)}
        >
          Search
        </button>
      </div>

      {navOpen && <div className="kh-sidebar-backdrop no-print" onClick={() => setNavOpen(false)} />}

      <aside className={navOpen ? "kh-sidebar open" : "kh-sidebar"}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 8, marginBottom: 4 }}>
          {branding.logoLightUrl ? (
            <img src={branding.logoLightUrl} alt={branding.companyName} style={{ maxHeight: 34, objectFit: "contain" }} />
          ) : (
            <div style={{ fontWeight: 700, fontSize: 18 }}>{branding.companyName}</div>
          )}
          <button type="button" className="kh-sidebar-close" aria-label="Close navigation menu" onClick={() => setNavOpen(false)}>
            ×
          </button>
        </div>
        {branding.logoLightUrl ? (
          <div style={{ fontWeight: 700, fontSize: 18, marginBottom: 4 }}>{branding.companyName}</div>
        ) : null}
        <div style={{ fontSize: 12, opacity: 0.75, marginBottom: 12 }}>
          Workspace: {auth.session?.tenant_code || branding.tenantCode}
        </div>

        {(auth.session?.workspaces?.length ?? 0) > 1 && (
          <div style={{ marginBottom: 12 }}>
            <label style={{ display: "block", fontSize: 11, opacity: 0.75, marginBottom: 4 }}>Switch Workspace</label>
            <select
              className="kh-select"
              value={auth.session?.tenant_id || ""}
              onChange={async (e) => {
                const next = await auth.api.switchWorkspace(e.target.value);
                auth.setSession(next);
              }}
              style={{ background: "#0F172A", color: "#fff", borderColor: "#334155" }}
            >
              {auth.session?.workspaces?.map((ws) => (
                <option key={ws.tenant_id} value={ws.tenant_id}>
                  {ws.company_name} ({ws.role_name})
                </option>
              ))}
            </select>
          </div>
        )}

        {auth.permittedBranches.length > 0 && (
          <div style={{ marginBottom: 16 }}>
            <label style={{ display: "block", fontSize: 11, opacity: 0.75, marginBottom: 4 }}>
              {auth.session?.role_name === "CASHIER" ? "Today's Branch (Max 1 Day)" : "Branch"}
            </label>
            {auth.session?.role_name === "CASHIER" ? (
              <div style={{ display: "grid", gap: 6 }}>
                <div
                  style={{
                    background: "#0F172A",
                    color: "#fff",
                    border: "1px solid #334155",
                    borderRadius: 6,
                    padding: "7px 9px",
                    fontSize: 12
                  }}
                >
                  <div style={{ fontWeight: 700 }}>
                    {auth.permittedBranches.find((b) => b.branch_id === auth.activeBranchId)?.name || "Select Branch"}
                  </div>
                  {auth.dailyBranchLock && (
                    <div style={{ fontSize: 10, opacity: 0.75, marginTop: 2 }}>
                      Valid today until {new Date(auth.dailyBranchLock.expiresAt).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}
                    </div>
                  )}
                </div>
                {auth.permittedBranches.length > 1 && (
                  <button
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    style={{ padding: "4px 8px", fontSize: 11 }}
                    onClick={auth.promptBranchSelection}
                  >
                    Switch Today&apos;s Branch
                  </button>
                )}
              </div>
            ) : (
              <select
                className="kh-select"
                value={auth.activeBranchId}
                onChange={(e) => auth.setActiveBranchId(e.target.value)}
                style={{ background: "#0F172A", color: "#fff", borderColor: "#334155" }}
              >
                {auth.permittedBranches.map((b) => (
                  <option key={b.branch_id} value={b.branch_id}>
                    {b.name} ({b.state_code})
                  </option>
                ))}
              </select>
            )}
          </div>
        )}

        <nav style={{ display: "flex", flexDirection: "column", gap: 6, flex: 1 }}>
          {visibleMenu.map((m) => {
            const active = pathname === m.route;
            const localizedLabel = getUiDictionary(uiLocale).menuLabels[m.id] || m.label;
            return (
              <Link
                key={m.id}
                href={m.route}
                style={{
                  color: "#E2E8F0",
                  textDecoration: "none",
                  padding: "8px 10px",
                  borderRadius: 6,
                  background: active ? "var(--brand-primary)" : "transparent",
                  fontWeight: active ? 600 : 400,
                  fontSize: 14
                }}
              >
                {localizedLabel}
              </Link>
            );
          })}
        </nav>

        <div style={{ paddingTop: 14, borderTop: "1px solid rgba(255,255,255,0.12)", fontSize: 12 }}>
          {auth.session ? (
            <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
              <span style={{ opacity: 0.8 }}>
                Role: <strong>{auth.session.role_name}</strong>
              </span>
              <button className="kh-btn kh-btn-secondary" onClick={auth.logout}>
                Sign Out
              </button>
            </div>
          ) : (
            <Link href="/login" style={{ color: "var(--brand-accent)", fontWeight: 600, textDecoration: "none" }}>
              Sign In to Live Backend →
            </Link>
          )}
        </div>
      </aside>

      <main className="kh-main">
        {auth.session?.impersonator_id && (
          <div
            className="no-print"
            style={{
              background: "#FEF3C7",
              border: "1px solid #F59E0B",
              color: "#92400E",
              padding: "8px 14px",
              borderRadius: 8,
              marginBottom: 14,
              fontSize: 13,
              fontWeight: 600,
              display: "flex",
              justifyContent: "space-between",
              alignItems: "center",
              gap: 10,
              flexWrap: "wrap"
            }}
          >
            <span>
              READ-ONLY SUPPORT SESSION — Impersonating {auth.session.tenant_code || auth.session.tenant_id} (Actor: {auth.session.impersonator_id})
            </span>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              style={{ fontSize: 12, padding: "4px 10px" }}
              onClick={() => {
                try {
                  const raw = window.sessionStorage.getItem("khata_platform_session_backup_v1");
                  if (raw) {
                    const orig = JSON.parse(raw) as AuthSession;
                    window.sessionStorage.removeItem("khata_platform_session_backup_v1");
                    auth.setSession(orig);
                    router.push("/platform");
                    return;
                  }
                } catch {
                  // fallback sign out
                }
                auth.logout();
              }}
            >
              Exit Support View
            </button>
          </div>
        )}

        <header className="kh-page-header">
          <div>
            <h1 style={{ margin: 0, fontSize: 22, color: "var(--brand-text)" }}>Daily Pulse &amp; Khatabook ERP</h1>
            <div style={{ fontSize: 11, color: auth.session ? "var(--brand-success)" : "var(--brand-muted)", marginTop: 2 }}>
              {auth.session
                ? `Connected to Gateway (${resolveGatewayUrl()})`
                : "Not signed in — showing preview layout (Sign In for live backend data)"}
            </div>
          </div>
          <div className="kh-header-actions" style={{ position: "relative" }}>
            {eodOpenNudge && pathname !== "/reports" && (
              <Link
                href="/reports"
                className="kh-badge"
                style={{
                  background: "#FEF3C7",
                  color: "#92400E",
                  border: "1px solid #F59E0B",
                  textDecoration: "none",
                  fontWeight: 700,
                  padding: "5px 10px"
                }}
              >
                Close Today&apos;s EOD →
              </Link>
            )}
            <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setSearchOpen(true)}>
              Quick Search (Ctrl+K)
            </button>
            {auth.session && (
              <div style={{ position: "relative" }}>
                <button
                  type="button"
                  className="kh-btn kh-btn-secondary"
                  aria-label="Notifications"
                  title="Messages & Notifications"
                  onClick={() => {
                    const next = !notifOpen;
                    setNotifOpen(next);
                    if (next) {
                      markNotificationsRead();
                    }
                  }}
                  style={{ position: "relative", padding: "7px 11px" }}
                >
                  🔔
                  {unreadCount > 0 && (
                    <span
                      style={{
                        position: "absolute",
                        top: -5,
                        right: -5,
                        background: "var(--brand-danger)",
                        color: "#fff",
                        borderRadius: 999,
                        fontSize: 10,
                        fontWeight: 700,
                        minWidth: 18,
                        height: 18,
                        display: "grid",
                        placeItems: "center",
                        padding: "0 4px"
                      }}
                    >
                      {unreadCount}
                    </span>
                  )}
                </button>
                {notifOpen && (
                  <div
                    className="kh-card no-print"
                    style={{
                      position: "absolute",
                      right: 0,
                      top: "calc(100% + 8px)",
                      width: 340,
                      maxWidth: "90vw",
                      maxHeight: 380,
                      overflowY: "auto",
                      zIndex: 65,
                      padding: 12,
                      boxShadow: "0 16px 32px rgba(15, 23, 42, 0.18)"
                    }}
                  >
                    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
                      <strong style={{ fontSize: 13 }}>Messages &amp; Alerts ({myNotifications.length})</strong>
                      <button
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        style={{ padding: "3px 8px", fontSize: 11 }}
                        onClick={() => {
                          void auth.api.listNotifications().then((r) => setNotifications(r.notifications || [])).catch(() => {});
                        }}
                      >
                        Refresh
                      </button>
                    </div>
                    {myNotifications.length === 0 ? (
                      <div style={{ fontSize: 12, color: "var(--brand-muted)", padding: "12px 0" }}>
                        No messages sent to your account yet.
                      </div>
                    ) : (
                      <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
                        {myNotifications.slice(0, 20).map((n) => (
                          <div
                            key={n.notification_id}
                            style={{
                              padding: "8px 10px",
                              borderRadius: 8,
                              border: "1px solid var(--brand-border)",
                              background: "var(--brand-surface)"
                            }}
                          >
                            <div style={{ display: "flex", justifyContent: "space-between", fontSize: 10, color: "var(--brand-muted)", marginBottom: 3 }}>
                              <span>{n.channel} • To: {n.recipient}</span>
                              <span>{new Date(n.sent_at).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}</span>
                            </div>
                            <div style={{ fontSize: 12, color: "var(--brand-text)", lineHeight: 1.4 }}>{n.message}</div>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </div>
            )}
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              title="Switch English / Hindi-Hinglish labels"
              style={{ padding: "7px 10px", fontSize: 12 }}
              onClick={() => {
                const cur = readCounterPrefs();
                const nextLocale: UiLocale = cur.uiLocale === "hi" ? "en" : "hi";
                writeCounterPrefs({ ...cur, uiLocale: nextLocale });
              }}
            >
              {uiLocale === "hi" ? "EN" : "हिं / EN"}
            </button>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              title="Quick Help & Keyboard Shortcuts"
              style={{ padding: "7px 10px", fontSize: 12, fontWeight: 700 }}
              onClick={() => setHelpOpen(true)}
            >
              ? Help
            </button>
            <Link href="/settings" className="kh-btn kh-btn-secondary" title="Account & Counter Settings" style={{ textDecoration: "none", padding: "7px 11px" }}>
              ⚙
            </Link>
            <span style={{ color: "var(--brand-primary)", fontWeight: 700, fontSize: 14 }}>
              {canSeeProfit
                ? `Today Profit: ${liveTodayProfit !== undefined ? formatPaiseINR(liveTodayProfit) : auth.session ? formatPaiseINR(0) : "Sample ₹2,500.00"}`
                : `My Today Sales: ${liveMyTodaySales !== undefined ? formatPaiseINR(liveMyTodaySales) : formatPaiseINR(0)}`}
            </span>
          </div>
        </header>
        {practiceBanner && (
          <div
            className="kh-card no-print"
            style={{
              marginBottom: 12,
              background: "#FFFBEB",
              borderColor: "#F59E0B",
              padding: "8px 14px",
              display: "flex",
              justifyContent: "space-between",
              alignItems: "center",
              gap: 10,
              flexWrap: "wrap",
              fontSize: 12
            }}
          >
            <span>
              <strong style={{ color: "#92400E" }}>TRAINING / PRACTICE COUNTER BANNER:</strong> Verify bills carefully before finalizing or switch off this indicator under Settings.
            </span>
            <Link href="/settings" style={{ color: "#B45309", fontWeight: 700 }}>
              Settings →
            </Link>
          </div>
        )}
        <ErrorBoundary>{children}</ErrorBoundary>

        {helpOpen && (
          <div className="no-print kh-modal-backdrop" onClick={() => setHelpOpen(false)}>
            <div
              role="dialog"
              aria-modal="true"
              aria-label={getUiDictionary(uiLocale).helpTitle}
              className="kh-card"
              onClick={(e) => e.stopPropagation()}
              style={{ width: "100%", maxWidth: 520, maxHeight: "88vh", overflowY: "auto", padding: 20 }}
            >
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
                <h3 style={{ margin: 0 }}>{getUiDictionary(uiLocale).helpTitle}</h3>
                <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setHelpOpen(false)}>
                  Close
                </button>
              </div>
              <div style={{ marginBottom: 14 }}>
                <div style={{ fontSize: 12, fontWeight: 700, color: "var(--brand-primary)", marginBottom: 6 }}>
                  {getUiDictionary(uiLocale).shortcutsTitle}
                </div>
                <div style={{ display: "grid", gap: 6, fontSize: 13 }}>
                  <div><span className="kh-badge">Ctrl + K</span> Jump to any page, SKU, or Khata customer</div>
                  <div><span className="kh-badge">F2</span> Focus Barcode / SKU search in POS</div>
                  <div><span className="kh-badge">F9</span> Finalize &amp; Issue GST Invoice in POS</div>
                  <div><span className="kh-badge">Esc</span> Close any active modal or search popup</div>
                </div>
              </div>
              <div>
                <div style={{ fontSize: 12, fontWeight: 700, color: "var(--brand-primary)", marginBottom: 6 }}>
                  {getUiDictionary(uiLocale).glossaryTitle}
                </div>
                <div style={{ display: "grid", gap: 8 }}>
                  {getUiDictionary(uiLocale).glossary.map((g) => (
                    <div key={g.term} style={{ padding: 10, borderRadius: 8, background: "var(--brand-surface)", border: "1px solid var(--brand-border)" }}>
                      <div style={{ fontWeight: 700, fontSize: 13 }}>{g.term}</div>
                      <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 2 }}>{g.explanation}</div>
                    </div>
                  ))}
                </div>
              </div>
            </div>
          </div>
        )}

        {auth.session?.role_name === "CASHIER" && auth.needsDailyBranchPick && auth.permittedBranches.length > 0 && (
          <div className="no-print kh-modal-backdrop">
            <div
              role="dialog"
              aria-modal="true"
              aria-label="Select Today's Store Branch"
              className="kh-card"
              style={{ width: "100%", maxWidth: 440, padding: 20, boxShadow: "0 20px 40px rgba(0,0,0,0.28)" }}
            >
              <h3 style={{ marginTop: 0 }}>Select Today&apos;s Store Branch</h3>
              <p style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 0 }}>
                Your previous branch selection expired (valid max 1 day). Pick the branch you are operating today so inventory &amp; POS bills stay scoped to your branch:
              </p>
              <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
                {auth.permittedBranches.map((b) => (
                  <button
                    key={b.branch_id}
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    style={{ textAlign: "left", display: "flex", justifyContent: "space-between", alignItems: "center", padding: "10px 12px" }}
                    onClick={() => auth.selectDailyBranch(b)}
                  >
                    <div>
                      <div style={{ fontWeight: 700, fontSize: 14 }}>{b.name}</div>
                      <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                        State {b.state_code}
                        {b.manager_name || b.manager_email ? ` • Manager: ${b.manager_name || b.manager_email}` : ""}
                      </div>
                    </div>
                    <span className="kh-badge" style={{ background: "#F0FDFA", color: "var(--brand-primary)" }}>
                      Select →
                    </span>
                  </button>
                ))}
              </div>
            </div>
          </div>
        )}

        {searchOpen && (
          <div
            className="no-print"
            onClick={() => setSearchOpen(false)}
            style={{
              position: "fixed",
              inset: 0,
              background: "rgba(15, 23, 42, 0.45)",
              display: "grid",
              placeItems: "start center",
              padding: "80px 16px 16px",
              zIndex: 70
            }}
          >
            <div
              role="dialog"
              aria-modal="true"
              aria-label="Quick search"
              className="kh-card"
              onClick={(e) => e.stopPropagation()}
              style={{ width: "100%", maxWidth: 540, padding: 16, boxShadow: "0 20px 40px rgba(0,0,0,0.22)" }}
            >
              <input
                className="kh-input"
                autoFocus
                placeholder="Jump to page, SKU, or customer..."
                value={quickQuery}
                onChange={(e) => setQuickQuery(e.target.value)}
                style={{ marginBottom: 12 }}
              />
              <div style={{ fontSize: 11, fontWeight: 700, color: "var(--brand-muted)", marginBottom: 4 }}>PAGES</div>
              <div style={{ display: "flex", flexWrap: "wrap", gap: 6, marginBottom: 10 }}>
                {visibleMenu
                  .filter((m) => !quickQuery || m.label.toLowerCase().includes(quickQuery.toLowerCase()))
                  .map((m) => (
                    <button
                      key={m.id}
                      type="button"
                      className="kh-btn kh-btn-secondary"
                      onClick={() => {
                        setSearchOpen(false);
                        router.push(m.route);
                      }}
                    >
                      {m.label}
                    </button>
                  ))}
              </div>
              {quickItems.length > 0 && (
                <>
                  <div style={{ fontSize: 11, fontWeight: 700, color: "var(--brand-muted)", marginBottom: 4 }}>INVENTORY SKUS</div>
                  <div style={{ display: "flex", flexDirection: "column", gap: 4, marginBottom: 10 }}>
                    {quickItems.map((it) => (
                      <button
                        key={it.item_id}
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        style={{ textAlign: "left", display: "flex", justifyContent: "space-between" }}
                        onClick={() => {
                          setSearchOpen(false);
                          router.push(`/inventory?q=${encodeURIComponent(it.sku || it.name)}`);
                        }}
                      >
                        <span>{it.name} ({it.sku})</span>
                        <span>{formatPaiseINR(it.selling_price_paise)}</span>
                      </button>
                    ))}
                  </div>
                </>
              )}
              {quickCustomers.length > 0 && (
                <>
                  <div style={{ fontSize: 11, fontWeight: 700, color: "var(--brand-muted)", marginBottom: 4 }}>KHATABOOK CUSTOMERS</div>
                  <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
                    {quickCustomers.map((c) => (
                      <button
                        key={c.customer_id}
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        style={{ textAlign: "left", display: "flex", justifyContent: "space-between" }}
                        onClick={() => {
                          setSearchOpen(false);
                          router.push(`/khatabook?customer_id=${encodeURIComponent(c.customer_id)}`);
                        }}
                      >
                        <span>{c.name} ({c.phone})</span>
                        <span>{formatPaiseINR(c.current_balance_paise)}</span>
                      </button>
                    ))}
                  </div>
                </>
              )}
            </div>
          </div>
        )}
      </main>
    </div>
  );
}
