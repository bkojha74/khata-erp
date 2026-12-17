"use client";

import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { ErpApiClient } from "@khata/api-client";
import { resolveGatewayUrl } from "../lib/gatewayUrl";
import {
  normalizeTenantBranding,
  type AuthSession,
  type Branch,
  type TenantBranding
} from "@khata/shared-types";

const STORAGE_KEY = "khata_erp_session_v1";

const DEFAULT_BRANDING: TenantBranding = {
  companyName: "Sharma Traders",
  tenantCode: "sharma-traders-demo",
  primaryHex: "#0F766E",
  secondaryHex: "#1E293B",
  accentHex: "#F59E0B"
};

interface AuthContextValue {
  session: AuthSession | null;
  branding: TenantBranding;
  branches: Branch[];
  activeBranchId: string;
  setActiveBranchId: (id: string) => void;
  api: ErpApiClient;
  setSession: (next: AuthSession | null) => void;
  setBranding: (next: TenantBranding) => void;
  refreshTenantContext: () => Promise<void>;
  logout: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [session, setSessionState] = useState<AuthSession | null>(null);
  const [branding, setBranding] = useState<TenantBranding>(DEFAULT_BRANDING);
  const [branches, setBranches] = useState<Branch[]>([]);
  const [activeBranchId, setActiveBranchId] = useState<string>("default");

  useEffect(() => {
    try {
      const raw = window.localStorage.getItem(STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw) as AuthSession;
        setSessionState(parsed);
        if (parsed.branch_id) setActiveBranchId(parsed.branch_id);
      }
    } catch {
      // ignore invalid storage
    }
  }, []);

  const setSession = useCallback((next: AuthSession | null) => {
    setSessionState(next);
    try {
      if (next) {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
        if (next.branch_id) setActiveBranchId(next.branch_id);
      } else {
        window.localStorage.removeItem(STORAGE_KEY);
      }
    } catch {
      // ignore storage errors
    }
  }, []);

  const logout = useCallback(() => {
    setSession(null);
    setBranches([]);
  }, [setSession]);

  const gatewayUrl = resolveGatewayUrl();

  const api = useMemo(
    () =>
      new ErpApiClient({
        baseUrl: gatewayUrl,
        getToken: () => session?.access_token ?? null,
        getRefreshToken: () => session?.refresh_token ?? null,
        getTenantCode: () => session?.tenant_code ?? null,
        getBranchId: () => activeBranchId,
        onTokensRefreshed: (refreshed) => setSession(refreshed),
        onUnauthorized: () => logout()
      }),
    [gatewayUrl, session, activeBranchId, setSession, logout]
  );

  const refreshTenantContext = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const [brRes, tenantInfo] = await Promise.allSettled([
        api.listBranches(),
        api.resolveTenant({ code: session.tenant_code })
      ]);
      if (brRes.status === "fulfilled" && brRes.value.branches) {
        setBranches(brRes.value.branches);
        const def = brRes.value.branches.find((b) => b.is_default) ?? brRes.value.branches[0];
        if (def && (!activeBranchId || activeBranchId === "default")) {
          setActiveBranchId(def.branch_id);
        }
      }
      if (tenantInfo.status === "fulfilled") {
        setBranding(normalizeTenantBranding(tenantInfo.value));
      } else {
        const b = await api.getBranding();
        setBranding(b);
      }
    } catch {
      // stay resilient if offline
    }
  }, [api, session]);

  useEffect(() => {
    void refreshTenantContext();
  }, [refreshTenantContext]);

  return (
    <AuthContext.Provider
      value={{
        session,
        branding,
        branches,
        activeBranchId,
        setActiveBranchId,
        api,
        setSession,
        setBranding,
        refreshTenantContext,
        logout
      }}
    >
      {children}
    </AuthContext.Provider>
  );
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used inside AuthProvider");
  }
  return ctx;
}

export function downloadBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}
