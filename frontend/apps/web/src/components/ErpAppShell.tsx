"use client";

import React from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { WORLD_STANDARD_MENU, hasPermission, formatPaiseINR, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens, toWebCssVariables } from "@khata/theme-tokens";
import { useAuth } from "../context/AuthContext";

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
    <div style={{ ...cssVars, display: "flex", minHeight: "100vh", background: "var(--brand-surface)" }}>
      <aside style={{ width: 256, background: "var(--brand-secondary)", color: "#fff", padding: 20, display: "flex", flexDirection: "column" }}>
        {branding.logoLightUrl ? (
          <img src={branding.logoLightUrl} alt={branding.companyName} style={{ maxHeight: 34, marginBottom: 8, objectFit: "contain" }} />
        ) : null}
        <div style={{ fontWeight: 700, fontSize: 18, marginBottom: 4 }}>{branding.companyName}</div>
        <div style={{ fontSize: 12, opacity: 0.75, marginBottom: 16 }}>
          Workspace: {auth.session?.tenant_code || branding.tenantCode}
        </div>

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

      <main style={{ flex: 1, padding: 24, overflowX: "auto" }}>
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

        <header style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 20 }}>
          <div>
            <h1 style={{ margin: 0, fontSize: 22, color: "var(--brand-text)" }}>Daily Pulse &amp; Khatabook ERP</h1>
            <div style={{ fontSize: 11, color: auth.session ? "var(--brand-success)" : "var(--brand-muted)", marginTop: 2 }}>
              {auth.session
                ? `Connected to Gateway (${process.env.NEXT_PUBLIC_GATEWAY_URL || "http://localhost:8080"})`
                : "Not signed in — showing preview layout (Sign In for live backend data)"}
            </div>
          </div>
          <span style={{ color: "var(--brand-primary)", fontWeight: 700, fontSize: 14 }}>
            Today Profit: {todayProfitPaise !== undefined ? formatPaiseINR(todayProfitPaise) : auth.session ? formatPaiseINR(0) : "Sample ₹2,500.00"}
          </span>
        </header>
        {children}
      </main>
    </div>
  );
}
