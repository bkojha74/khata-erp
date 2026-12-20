"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  WORLD_STANDARD_MENU,
  hasPermission,
  formatPaiseINR,
  type Customer,
  type InventoryItem,
  type TenantBranding
} from "@khata/shared-types";
import { buildThemeTokens, toWebCssVariables } from "@khata/theme-tokens";
import { useAuth } from "../context/AuthContext";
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
  const [searchOpen, setSearchOpen] = useState(false);
  const [quickQuery, setQuickQuery] = useState("");
  const [quickItems, setQuickItems] = useState<InventoryItem[]>([]);
  const [quickCustomers, setQuickCustomers] = useState<Customer[]>([]);
  const [navOpen, setNavOpen] = useState(false);

  useEffect(() => {
    setNavOpen(false);
  }, [pathname]);

  useEffect(() => {
    setLiveTodayProfit(todayProfitPaise);
  }, [todayProfitPaise]);

  useEffect(() => {
    if (todayProfitPaise !== undefined || !auth.session?.access_token) return;
    const today = new Date().toISOString().slice(0, 10);
    void auth.api
      .getProfitBreakdown(today)
      .then((rep) => setLiveTodayProfit(rep.summary?.net_profit_paise ?? 0))
      .catch(() => {
        // ignore if user lacks reports:profit:read permission
      });
  }, [todayProfitPaise, auth.session, auth.api]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setSearchOpen((v) => !v);
      } else if (e.key === "Escape") {
        setSearchOpen(false);
        setNavOpen(false);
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

  const branding = propBranding ?? auth.branding;
  const userPermissions = propPerms ?? auth.session?.permissions ?? ["*"];
  const isPlatformManager =
    propPlatform ??
    Boolean(
      auth.session?.is_platform_manager ||
        auth.session?.role_name === "SOFTWARE_MANAGER" ||
        auth.session?.role_name === "PLATFORM_MANAGER"
    );

  const tokens = buildThemeTokens(branding);
  const cssVars = toWebCssVariables(tokens) as React.CSSProperties;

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

        {auth.branches.length > 0 && (
          <div style={{ marginBottom: 16 }}>
            <label style={{ display: "block", fontSize: 11, opacity: 0.75, marginBottom: 4 }}>Branch</label>
            <select
              className="kh-select"
              value={auth.activeBranchId}
              onChange={(e) => auth.setActiveBranchId(e.target.value)}
              style={{ background: "#0F172A", color: "#fff", borderColor: "#334155" }}
            >
              {auth.branches.map((b) => (
                <option key={b.branch_id} value={b.branch_id}>
                  {b.name} ({b.state_code})
                </option>
              ))}
            </select>
          </div>
        )}

        <nav style={{ display: "flex", flexDirection: "column", gap: 6, flex: 1 }}>
          {visibleMenu.map((m) => {
            const active = pathname === m.route;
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
                {m.label}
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
            style={{
              background: "#FEF3C7",
              border: "1px solid #F59E0B",
              color: "#92400E",
              padding: "8px 14px",
              borderRadius: 8,
              marginBottom: 14,
              fontSize: 13,
              fontWeight: 600
            }}
          >
            READ-ONLY SUPPORT SESSION — Impersonating {auth.session.tenant_code} (Actor: {auth.session.impersonator_id})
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
          <div className="kh-header-actions">
            <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setSearchOpen(true)}>
              Quick Search (Ctrl+K)
            </button>
            <span style={{ color: "var(--brand-primary)", fontWeight: 700, fontSize: 14 }}>
              Today Profit:{" "}
              {liveTodayProfit !== undefined ? formatPaiseINR(liveTodayProfit) : auth.session ? formatPaiseINR(0) : "Sample ₹2,500.00"}
            </span>
          </div>
        </header>
        {children}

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
                          router.push("/inventory");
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
                          router.push("/khatabook");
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
