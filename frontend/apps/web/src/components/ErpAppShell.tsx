import React from "react";
import { WORLD_STANDARD_MENU, hasPermission, formatPaiseINR, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens, toWebCssVariables } from "@khata/theme-tokens";

interface AppShellProps {
  branding: TenantBranding;
  userPermissions: string[];
  isPlatformManager?: boolean;
  children?: React.ReactNode;
}

export function ErpAppShell({ branding, userPermissions, isPlatformManager = false, children }: AppShellProps) {
  const tokens = buildThemeTokens(branding);
  const cssVars = toWebCssVariables(tokens) as React.CSSProperties;

  const visibleMenu = WORLD_STANDARD_MENU.filter((item) => {
    if (item.platformOnly) return isPlatformManager;
    return hasPermission(userPermissions, item.requiredPermission);
  });

  return (
    <div style={{ ...cssVars, display: "flex", minHeight: "100vh", background: "var(--brand-surface)" }}>
      <aside style={{ width: 260, background: "var(--brand-secondary)", color: "#fff", padding: 20 }}>
        <div style={{ fontWeight: 700, fontSize: 18, marginBottom: 4 }}>{branding.companyName}</div>
        <div style={{ fontSize: 12, opacity: 0.75, marginBottom: 24 }}>Workspace: {branding.tenantCode}</div>
        <nav style={{ display: "flex", flexDirection: "column", gap: 10 }}>
          {visibleMenu.map((m) => (
            <a key={m.id} href={m.route} style={{ color: "#E2E8F0", textDecoration: "none", padding: "8px 10px", borderRadius: 6 }}>
              {m.label}
            </a>
          ))}
        </nav>
      </aside>
      <main style={{ flex: 1, padding: 24 }}>
        <header style={{ display: "flex", justifyContent: "space-between", marginBottom: 24 }}>
          <h1 style={{ margin: 0, color: "var(--brand-text)" }}>Daily Pulse &amp; Khatabook ERP</h1>
          <span style={{ color: "var(--brand-primary)", fontWeight: 600 }}>Today Profit: {formatPaiseINR(250000)}</span>
        </header>
        {children}
      </main>
    </div>
  );
}
