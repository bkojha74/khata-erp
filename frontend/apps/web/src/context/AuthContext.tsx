"use client";

import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import { ErpApiClient } from "@khata/api-client";
import { resolveGatewayUrl } from "../lib/gatewayUrl";
import {
  decodeJwtClaims,
  normalizeTenantBranding,
  type AuthSession,
  type Branch,
  type TaxProfile,
  type TenantBranding
} from "@khata/shared-types";

const STORAGE_KEY = "khata_erp_session_v1";
const MAX_BRANCH_VALIDITY_MS = 24 * 60 * 60 * 1000;

export interface DailyBranchLock {
  branchId: string;
  branchName: string;
  dateKey: string;
  selectedAt: number;
  expiresAt: number;
}

function getLocalDateKey(nowMs = Date.now()): string {
  const d = new Date(nowMs);
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function getDailyBranchStorageKey(session: Pick<AuthSession, "user_id" | "tenant_id">): string {
  return `khata_daily_branch_${session.user_id}_${session.tenant_id}`;
}

export function filterPermittedBranches(allBranches: Branch[], session: AuthSession | null): Branch[] {
  if (!session?.access_token) return allBranches;
  const claims = decodeJwtClaims(session.access_token);
  const bids = Array.isArray(claims.bids) ? (claims.bids as string[]) : [];
  if (bids.length === 0 || bids.includes("*")) return allBranches;
  return allBranches.filter((b) => bids.includes(b.branch_id));
}

export function readValidDailyBranchLock(session: AuthSession | null, available: Branch[]): DailyBranchLock | null {
  if (!session || typeof window === "undefined") return null;
  try {
    const raw = window.localStorage.getItem(getDailyBranchStorageKey(session));
    if (!raw) return null;
    const lock = JSON.parse(raw) as DailyBranchLock;
    const now = Date.now();
    if (lock.dateKey !== getLocalDateKey(now) || now >= lock.expiresAt) {
      window.localStorage.removeItem(getDailyBranchStorageKey(session));
      return null;
    }
    if (available.length > 0 && !available.some((b) => b.branch_id === lock.branchId)) {
      return null;
    }
    return lock;
  } catch {
    return null;
  }
}

export function writeDailyBranchLock(session: AuthSession, branch: Branch): DailyBranchLock {
  const now = Date.now();
  const endOfDay = new Date(now);
  endOfDay.setHours(23, 59, 59, 999);
  const expiresAt = Math.min(endOfDay.getTime(), now + MAX_BRANCH_VALIDITY_MS);
  const lock: DailyBranchLock = {
    branchId: branch.branch_id,
    branchName: branch.name,
    dateKey: getLocalDateKey(now),
    selectedAt: now,
    expiresAt
  };
  if (typeof window !== "undefined") {
    try {
      window.localStorage.setItem(getDailyBranchStorageKey(session), JSON.stringify(lock));
    } catch {
      // ignore storage errors
    }
  }
  return lock;
}

const DEFAULT_BRANDING: TenantBranding = {
  companyName: "Sharma Traders",
  tenantCode: "sharma-traders-demo",
  primaryHex: "#0F766E",
  secondaryHex: "#1E293B",
  accentHex: "#F59E0B"
};

interface AuthContextValue {
  session: AuthSession | null;
  authReady: boolean;
  branding: TenantBranding;
  taxProfile: TaxProfile | null;
  branches: Branch[];
  permittedBranches: Branch[];
  activeBranchId: string;
  setActiveBranchId: (id: string) => void;
  dailyBranchLock: DailyBranchLock | null;
  needsDailyBranchPick: boolean;
  selectDailyBranch: (branch: Branch) => void;
  promptBranchSelection: () => void;
  api: ErpApiClient;
  setSession: (next: AuthSession | null) => void;
  setBranding: (next: TenantBranding) => void;
  refreshTenantContext: () => Promise<void>;
  logout: () => void;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [session, setSessionState] = useState<AuthSession | null>(null);
  const [authReady, setAuthReady] = useState<boolean>(false);
  const [branding, setBranding] = useState<TenantBranding>(DEFAULT_BRANDING);
  const [taxProfile, setTaxProfile] = useState<TaxProfile | null>(null);
  const [branches, setBranches] = useState<Branch[]>([]);
  const [activeBranchId, setActiveBranchId] = useState<string>("default");
  const [dailyBranchLock, setDailyBranchLock] = useState<DailyBranchLock | null>(null);
  const [needsDailyBranchPick, setNeedsDailyBranchPick] = useState<boolean>(false);

  useEffect(() => {
    try {
      const raw = window.localStorage.getItem(STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw) as AuthSession;
        setSessionState(parsed);
        if (parsed.role_name === "CASHIER") {
          const lock = readValidDailyBranchLock(parsed, []);
          if (lock) {
            setDailyBranchLock(lock);
            setActiveBranchId(lock.branchId);
            setNeedsDailyBranchPick(false);
          } else {
            setNeedsDailyBranchPick(true);
          }
        } else if (parsed.branch_id) {
          setActiveBranchId(parsed.branch_id);
        }
      }
    } catch {
      // ignore invalid storage
    } finally {
      setAuthReady(true);
    }
  }, []);

  const setSession = useCallback((next: AuthSession | null) => {
    setSessionState(next);
    try {
      if (next) {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
        if (next.role_name === "CASHIER") {
          const lock = readValidDailyBranchLock(next, []);
          setDailyBranchLock(lock);
          setNeedsDailyBranchPick(!lock);
          if (lock) {
            setActiveBranchId(lock.branchId);
          }
        } else {
          setDailyBranchLock(null);
          setNeedsDailyBranchPick(false);
          if (next.branch_id) setActiveBranchId(next.branch_id);
        }
      } else {
        window.localStorage.removeItem(STORAGE_KEY);
        setDailyBranchLock(null);
        setNeedsDailyBranchPick(false);
      }
    } catch {
      // ignore storage errors
    }
  }, []);

  const gatewayUrl = resolveGatewayUrl();

  const logout = useCallback(() => {
    const refreshTok = session?.refresh_token;
    const accessTok = session?.access_token;
    if (accessTok) {
      void fetch(`${gatewayUrl}/api/v1/auth/logout`, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          Authorization: `Bearer ${accessTok}`
        },
        body: JSON.stringify({ refresh_token: refreshTok || "" })
      }).catch(() => {});
    }
    if (typeof window !== "undefined") {
      try {
        if (session) {
          window.localStorage.removeItem(getDailyBranchStorageKey(session));
        }
        window.sessionStorage.removeItem("khata_platform_session_backup_v1");
      } catch {
        // ignore
      }
    }
    setSession(null);
    setBranches([]);
    setActiveBranchId("default");
  }, [gatewayUrl, session, setSession]);

  const api = useMemo(
    () =>
      new ErpApiClient({
        baseUrl: gatewayUrl,
        getToken: () => session?.access_token ?? null,
        getRefreshToken: () => session?.refresh_token ?? null,
        getDeviceId: () => session?.device_id ?? "web-browser",
        getTenantCode: () => session?.tenant_code ?? null,
        getBranchId: () => activeBranchId,
        onTokensRefreshed: (refreshed) => setSession({ ...refreshed, device_id: refreshed.device_id ?? session?.device_id ?? "web-browser" }),
        onUnauthorized: () => logout()
      }),
    [gatewayUrl, session, activeBranchId, setSession, logout]
  );

  const permittedBranches = useMemo(() => filterPermittedBranches(branches, session), [branches, session]);

  const selectDailyBranch = useCallback(
    (branch: Branch) => {
      if (session) {
        const lock = writeDailyBranchLock(session, branch);
        setDailyBranchLock(lock);
      }
      setActiveBranchId(branch.branch_id);
      setNeedsDailyBranchPick(false);
    },
    [session]
  );

  const promptBranchSelection = useCallback(() => {
    setNeedsDailyBranchPick(true);
  }, []);

  // Re-validate 1-day Cashier branch lock periodically while tab stays open
  useEffect(() => {
    if (!session || session.role_name !== "CASHIER") return;
    const timer = window.setInterval(() => {
      const valid = readValidDailyBranchLock(session, permittedBranches);
      if (!valid) {
        setDailyBranchLock(null);
        setNeedsDailyBranchPick(true);
      }
    }, 60_000);
    return () => window.clearInterval(timer);
  }, [session, permittedBranches]);

  const refreshTenantContext = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const [brRes, tenantInfo] = await Promise.allSettled([
        api.listBranches(),
        api.resolveTenant({ code: session.tenant_code })
      ]);
      if (brRes.status === "fulfilled" && brRes.value.branches) {
        const loaded = brRes.value.branches;
        setBranches(loaded);
        const allowed = filterPermittedBranches(loaded, session);
        if (session.role_name === "CASHIER") {
          const lock = readValidDailyBranchLock(session, allowed);
          if (lock) {
            setDailyBranchLock(lock);
            setActiveBranchId(lock.branchId);
            setNeedsDailyBranchPick(false);
          } else if (allowed.length === 1) {
            const lockNew = writeDailyBranchLock(session, allowed[0]);
            setDailyBranchLock(lockNew);
            setActiveBranchId(allowed[0].branch_id);
            setNeedsDailyBranchPick(false);
          } else {
            setDailyBranchLock(null);
            setNeedsDailyBranchPick(true);
          }
        } else {
          const def = allowed.find((b) => b.is_default) ?? allowed[0];
          if (def && (!activeBranchId || activeBranchId === "default")) {
            setActiveBranchId(def.branch_id);
          }
        }
      }
      if (tenantInfo.status === "fulfilled") {
        setBranding(normalizeTenantBranding(tenantInfo.value));
        if (tenantInfo.value.tax_profile) setTaxProfile(tenantInfo.value.tax_profile);
      } else {
        const b = await api.getBranding();
        setBranding(b);
      }
    } catch {
      // stay resilient if offline
    }
  }, [api, session, activeBranchId]);

  useEffect(() => {
    void refreshTenantContext();
  }, [refreshTenantContext]);

  return (
    <AuthContext.Provider
      value={{
        session,
        authReady,
        branding,
        taxProfile,
        branches,
        permittedBranches,
        activeBranchId,
        setActiveBranchId,
        dailyBranchLock,
        needsDailyBranchPick,
        selectDailyBranch,
        promptBranchSelection,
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
  const safeName = (filename || "download")
    .trim()
    .replace(/[^a-zA-Z0-9._-]/g, "_")
    .slice(0, 120) || "download";
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = safeName;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(url);
}
