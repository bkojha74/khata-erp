import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Alert, AppState, BackHandler, KeyboardAvoidingView, Platform, SafeAreaView, ScrollView, Text, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import {
  generateIdempotencyKey,
  hasPermission,
  normalizeTenantBranding,
  type AuthSession,
  type Branch,
  type Customer,
  type InventoryItem,
  type TaxProfile,
  type TenantBranding
} from "@khata/shared-types";
import type { CreateCustomerInput } from "./src/components/CustomerPickerModal";
import { OfflineSyncQueue, type QuarantinedConflict } from "./src/offline/offlineQueue";
import { ExpoSqliteStorageDriver } from "./src/offline/sqliteDb";
import { AuthScreen } from "./src/screens/AuthScreen";
import { CustomerShopScreen } from "./src/screens/CustomerShopScreen";
import { MobileAdminScreen } from "./src/screens/MobileAdminScreen";
import { MobileHomeScreen, type MobileTab } from "./src/screens/MobileHomeScreen";
import { MobileInventoryScreen } from "./src/screens/MobileInventoryScreen";
import { MobileSalesScreen } from "./src/screens/MobileSalesScreen";
import { PosScreen } from "./src/screens/PosScreen";
import { KhatabookScreen } from "./src/screens/KhatabookScreen";
import { ConflictsScreen } from "./src/screens/ConflictsScreen";
import { StoreOrdersScreen } from "./src/screens/StoreOrdersScreen";
import { ReportsScreen } from "./src/screens/ReportsScreen";

const DEFAULT_GATEWAY_URL = process.env.EXPO_PUBLIC_GATEWAY_URL || "http://localhost:8080";

class MobileErrorBoundary extends React.Component<{ children: React.ReactNode }, { hasError: boolean; message: string }> {
  constructor(props: { children: React.ReactNode }) {
    super(props);
    this.state = { hasError: false, message: "" };
  }
  static getDerivedStateFromError(error: unknown) {
    return { hasError: true, message: error instanceof Error ? error.message : "Unexpected UI error" };
  }
  render() {
    if (this.state.hasError) {
      return (
        <SafeAreaView style={{ flex: 1, justifyContent: "center", alignItems: "center", padding: 24, backgroundColor: "#F8FAFC" }}>
          <Text style={{ fontSize: 18, fontWeight: "700", color: "#991B1B", marginBottom: 8 }}>Something went wrong</Text>
          <Text style={{ fontSize: 13, color: "#475569", textAlign: "center", marginBottom: 16 }}>{this.state.message}</Text>
          <TouchableOpacity
            onPress={() => this.setState({ hasError: false, message: "" })}
            style={{ backgroundColor: "#0F766E", paddingHorizontal: 18, paddingVertical: 10, borderRadius: 8 }}
          >
            <Text style={{ color: "#FFF", fontWeight: "700" }}>Reload App View</Text>
          </TouchableOpacity>
        </SafeAreaView>
      );
    }
    return this.props.children;
  }
}

const DEFAULT_BRANDING: TenantBranding = {
  companyName: "Khata ERP",
  tenantCode: "default",
  primaryHex: "#0F766E",
  secondaryHex: "#1E293B",
  accentHex: "#F59E0B"
};

const KV_SESSION = "auth_session_v1";
const KV_BRANDING = "tenant_branding_v1";
const KV_GATEWAY = "gateway_url_v1";
const KV_TAX_PROFILE = "tenant_tax_profile_v1";
const MAX_BRANCH_VALIDITY_MS = 24 * 60 * 60 * 1000;

interface DailyBranchLock {
  branchId: string;
  dateKey: string;
  expiresAt: number;
}

function getLocalDateKey(now = Date.now()): string {
  const d = new Date(now);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function dailyBranchKey(s: AuthSession): string {
  return `daily_branch_lock_v1:${s.tenant_id}:${s.user_id}`;
}

export default function App() {
  const [booted, setBooted] = useState(false);
  const [session, setSession] = useState<AuthSession | null>(null);
  const [branding, setBranding] = useState<TenantBranding>(DEFAULT_BRANDING);
  const [taxProfile, setTaxProfile] = useState<TaxProfile | null>(null);
  const [gatewayUrl, setGatewayUrl] = useState(DEFAULT_GATEWAY_URL);
  const [todayProfitPaise, setTodayProfitPaise] = useState(0);
  const [todaySalesPaise, setTodaySalesPaise] = useState(0);
  const [todayOrdersCount, setTodayOrdersCount] = useState(0);
  const [monthSalesPaise, setMonthSalesPaise] = useState(0);
  const [monthOrdersCount, setMonthOrdersCount] = useState(0);
  const [branches, setBranches] = useState<Branch[]>([]);
  const [activeBranchId, setActiveBranchId] = useState("default");
  const [needsDailyBranchPick, setNeedsDailyBranchPick] = useState(false);
  const [sellerStateCode, setSellerStateCode] = useState("27");
  const [syncStatus, setSyncStatus] = useState("");
  const [tab, setTab] = useState<MobileTab>("HOME");
  const [items, setItems] = useState<InventoryItem[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [selectedCustomerId, setSelectedCustomerId] = useState("");
  const [pendingCount, setPendingCount] = useState(0);
  const [conflicts, setConflicts] = useState<QuarantinedConflict[]>([]);

  const storage = useMemo(() => new ExpoSqliteStorageDriver(), []);
  const queue = useMemo(() => new OfflineSyncQueue(storage), [storage]);

  const persistSession = useCallback(
    async (next: AuthSession | null) => {
      setSession(next);
      await storage.setKv(KV_SESSION, next ? JSON.stringify(next) : null);
    },
    [storage]
  );

  const persistBranding = useCallback(
    async (next: TenantBranding) => {
      setBranding(next);
      await storage.setKv(KV_BRANDING, JSON.stringify(next));
    },
    [storage]
  );

  const api = useMemo(
    () =>
      new ErpApiClient({
        baseUrl: gatewayUrl,
        getToken: () => session?.access_token ?? null,
        getRefreshToken: () => session?.refresh_token ?? null,
        getDeviceId: () => session?.device_id ?? "mobile-expo",
        getTenantCode: () => session?.tenant_code ?? null,
        getBranchId: () => activeBranchId || session?.branch_id || null,
        onTokensRefreshed: (refreshed) => {
          void persistSession({ ...refreshed, device_id: refreshed.device_id ?? session?.device_id ?? "mobile-expo" });
        },
        onUnauthorized: () => {
          void persistSession(null);
        }
      }),
    [gatewayUrl, session, activeBranchId, persistSession]
  );

  const refreshLocal = useCallback(async () => {
    await storage.init();
    setItems(await storage.listItems());
    setCustomers(await storage.listCustomers());
    setPendingCount(await queue.pendingCount());
    setConflicts(await queue.listConflicts());
  }, [storage, queue]);

  useEffect(() => {
    void (async () => {
      await storage.init();
      const [rawSess, rawBrd, rawGw, rawTax] = await Promise.all([
        storage.getKv(KV_SESSION),
        storage.getKv(KV_BRANDING),
        storage.getKv(KV_GATEWAY),
        storage.getKv(KV_TAX_PROFILE)
      ]);
      if (rawGw) setGatewayUrl(rawGw);
      if (rawSess) {
        try {
          const parsed = JSON.parse(rawSess) as AuthSession;
          setSession(parsed);
          if (parsed.role_name === "CASHIER") {
            const rawLock = await storage.getKv(dailyBranchKey(parsed));
            let validLock: DailyBranchLock | null = null;
            if (rawLock) {
              try {
                const lock = JSON.parse(rawLock) as DailyBranchLock;
                if (lock.dateKey === getLocalDateKey() && Date.now() < lock.expiresAt) {
                  validLock = lock;
                }
              } catch {
                // ignore
              }
            }
            if (validLock) {
              setActiveBranchId(validLock.branchId);
              setNeedsDailyBranchPick(false);
            } else {
              setActiveBranchId(parsed.branch_id || "default");
              setNeedsDailyBranchPick(true);
            }
          } else if (parsed.branch_id) {
            setActiveBranchId(parsed.branch_id);
          }
        } catch {
          // ignore
        }
      }
      if (rawBrd) {
        try {
          setBranding(JSON.parse(rawBrd) as TenantBranding);
        } catch {
          // ignore
        }
      }
      if (rawTax) {
        try {
          const parsedTax = JSON.parse(rawTax) as TaxProfile;
          setTaxProfile(parsedTax);
          if (parsedTax.state_code) setSellerStateCode(parsedTax.state_code);
        } catch {
          // ignore
        }
      }
      await refreshLocal();
      setBooted(true);
    })();
  }, [storage, refreshLocal]);

  const syncWithClient = useCallback(
    async (client: ErpApiClient, activeSess: AuthSession | null): Promise<boolean> => {
      if (!activeSess?.access_token || activeSess.role_name === "CUSTOMER") {
        await refreshLocal();
        return false;
      }
      let ok = false;
      try {
        const flushed = await queue.flush(client);
        const pulled = await queue.syncCatalog(client);
        const today = getLocalDateKey();
        const monthPrefix = today.slice(0, 7);
        const canProfit = hasPermission(activeSess.permissions || [], "reports:profit:read");
        const [brdRes, brListRes, profitRes, salesRes] = await Promise.allSettled([
          client.getTenant(),
          client.listBranches(),
          canProfit ? client.getProfitBreakdown(today) : Promise.resolve(null),
          client.listSales()
        ]);
        if (brdRes.status === "fulfilled") {
          await persistBranding(normalizeTenantBranding(brdRes.value));
          if (brdRes.value.tax_profile) {
            setTaxProfile(brdRes.value.tax_profile);
            await storage.setKv(KV_TAX_PROFILE, JSON.stringify(brdRes.value.tax_profile));
            if (brdRes.value.tax_profile.state_code) {
              setSellerStateCode(brdRes.value.tax_profile.state_code);
            }
          }
        }
        if (brListRes.status === "fulfilled" && brListRes.value.branches) {
          const loadedBr = brListRes.value.branches;
          setBranches(loadedBr);
          if (activeSess.role_name === "CASHIER" && loadedBr.length === 1) {
            const single = loadedBr[0];
            setActiveBranchId(single.branch_id);
            setNeedsDailyBranchPick(false);
            const now = Date.now();
            const endOfDay = new Date(now);
            endOfDay.setHours(23, 59, 59, 999);
            await storage.setKv(
              dailyBranchKey(activeSess),
              JSON.stringify({ branchId: single.branch_id, dateKey: getLocalDateKey(now), expiresAt: Math.min(endOfDay.getTime(), now + MAX_BRANCH_VALIDITY_MS) })
            );
          }
        }
        if (profitRes.status === "fulfilled" && profitRes.value) {
          const rep = profitRes.value as { summary?: { net_profit_paise?: number } };
          setTodayProfitPaise(rep.summary?.net_profit_paise ?? 0);
        }
        if (salesRes.status === "fulfilled") {
          const sRes = salesRes.value as { sales?: { cashier_id?: string; status?: string; business_date?: string; created_at?: string; grand_total_paise?: number }[] };
          const uid = activeSess.user_id;
          const activeSales = (sRes.sales || []).filter(
            (s) => s.status !== "VOIDED" && s.status !== "FULL_RETURN" && (canProfit || !uid || s.cashier_id === uid)
          );
          const todayList = activeSales.filter((s) => (s.business_date || s.created_at || "").startsWith(today));
          const monthList = activeSales.filter((s) => (s.business_date || s.created_at || "").startsWith(monthPrefix));
          setTodaySalesPaise(todayList.reduce((acc, s) => acc + (s.grand_total_paise || 0), 0));
          setTodayOrdersCount(todayList.length);
          setMonthSalesPaise(monthList.reduce((acc, s) => acc + (s.grand_total_paise || 0), 0));
          setMonthOrdersCount(monthList.length);
        }
        if (flushed.remaining > 0) {
          setSyncStatus(`Offline mode: ${flushed.remaining} queued item(s) waiting to sync.`);
          ok = false;
        } else {
          if (flushed.synced > 0 || flushed.quarantined > 0) {
            setSyncStatus(`Synced ${flushed.synced} queued bill(s), ${flushed.quarantined} conflict(s).`);
          } else {
            setSyncStatus("");
          }
          ok = true;
        }
      } catch {
        setSyncStatus("Offline mode active — bills will sync automatically when back online.");
      }
      await refreshLocal();
      return ok;
    },
    [queue, refreshLocal, persistBranding]
  );

  const applyOfflineCreditDelta = useCallback(
    async (customerId: string | undefined, deltaPaise: number) => {
      if (!customerId || !deltaPaise) return;
      const cached = await storage.listCustomers();
      const target = cached.find((c) => c.customer_id === customerId);
      if (!target) return;
      await storage.upsertCustomers([
        {
          ...target,
          current_balance_paise: target.current_balance_paise + deltaPaise
        }
      ]);
      setCustomers(await storage.listCustomers());
    },
    [storage]
  );

  const applyOfflineStockDelta = useCallback(
    async (lines: { item_id?: string; qty_milli?: number }[] | undefined) => {
      if (!lines?.length) return;
      const cached = await storage.listItems();
      const qtyByItem = new Map<string, number>();
      for (const l of lines) {
        if (l.item_id && l.qty_milli) {
          qtyByItem.set(l.item_id, (qtyByItem.get(l.item_id) ?? 0) + l.qty_milli);
        }
      }
      const updates: InventoryItem[] = [];
      for (const it of cached) {
        const delta = qtyByItem.get(it.item_id);
        if (delta) {
          updates.push({ ...it, current_stock_milli: it.current_stock_milli - delta });
        }
      }
      if (updates.length > 0) {
        await storage.upsertItems(updates);
        setItems(await storage.listItems());
      }
    },
    [storage]
  );

  async function handleCreateCustomer(input: CreateCustomerInput): Promise<Customer> {
    const created = await api.createCustomer(input, generateIdempotencyKey("mcust"));
    await storage.upsertCustomers([created]);
    setCustomers(await storage.listCustomers());
    setSelectedCustomerId(created.customer_id);
    return created;
  }

  useEffect(() => {
    if (booted && session?.access_token) {
      void syncWithClient(api, session);
    }
  }, [booted, session?.tenant_id]);

  async function handleSelectBranch(branch: Branch) {
    setActiveBranchId(branch.branch_id);
    if (session?.role_name === "CASHIER") {
      const now = Date.now();
      const endOfDay = new Date(now);
      endOfDay.setHours(23, 59, 59, 999);
      const lock: DailyBranchLock = {
        branchId: branch.branch_id,
        dateKey: getLocalDateKey(now),
        expiresAt: Math.min(endOfDay.getTime(), now + MAX_BRANCH_VALIDITY_MS)
      };
      await storage.setKv(dailyBranchKey(session), JSON.stringify(lock));
      setNeedsDailyBranchPick(false);
    }
    if (session?.access_token) {
      await syncWithClient(api, { ...session, branch_id: branch.branch_id });
    }
  }

  async function syncNow() {
    const ok = await syncWithClient(api, session);
    if (ok) {
      setSyncStatus("Catalog and sales synced.");
    }
  }

  async function handleAuthenticated(nextSession: AuthSession, nextBranding: TenantBranding, nextGw: string) {
    await storage.setKv(KV_GATEWAY, nextGw);
    setGatewayUrl(nextGw);
    await persistSession(nextSession);
    await persistBranding(nextBranding);
    let initBranch = nextSession.branch_id || "default";
    if (nextSession.role_name === "CASHIER") {
      const rawLock = await storage.getKv(dailyBranchKey(nextSession));
      let locked = false;
      if (rawLock) {
        try {
          const parsedLock = JSON.parse(rawLock) as DailyBranchLock;
          if (parsedLock.dateKey === getLocalDateKey() && Date.now() < parsedLock.expiresAt) {
            initBranch = parsedLock.branchId;
            locked = true;
          }
        } catch {
          // ignore
        }
      }
      setNeedsDailyBranchPick(!locked);
    } else {
      setNeedsDailyBranchPick(false);
    }
    setActiveBranchId(initBranch);
    const authedClient = new ErpApiClient({
      baseUrl: nextGw,
      getToken: () => nextSession.access_token,
      getRefreshToken: () => nextSession.refresh_token,
      getDeviceId: () => nextSession.device_id ?? "mobile-expo",
      getTenantCode: () => nextSession.tenant_code,
      getBranchId: () => initBranch
    });
    await syncWithClient(authedClient, { ...nextSession, branch_id: initBranch });
    setTab("HOME");
  }

  async function handleSwitchWorkspace(targetTenantId: string) {
    const next = await api.switchWorkspace(targetTenantId);
    await storage.clearCatalogCache();
    setSelectedCustomerId("");
    await persistSession(next);
    setTab("HOME");
  }

  async function executeSignOutReset() {
    await storage.clearAllData();
    setSession(null);
    setBranding(DEFAULT_BRANDING);
    setTaxProfile(null);
    setBranches([]);
    setSellerStateCode("27");
    setItems([]);
    setCustomers([]);
    setSelectedCustomerId("");
    setPendingCount(0);
    setConflicts([]);
    setTodayProfitPaise(0);
    setTodaySalesPaise(0);
    setTodayOrdersCount(0);
    setMonthSalesPaise(0);
    setMonthOrdersCount(0);
    setSyncStatus("");
    setTab("HOME");
  }

  async function handleSignOut() {
    const curPending = await queue.pendingCount();
    if (curPending > 0 && session?.access_token) {
      await syncWithClient(api, session);
    }
    const remaining = await queue.pendingCount();
    if (remaining > 0) {
      Alert.alert(
        "Unsynced Offline Bills",
        `${remaining} queued bill(s)/entry(s) are still pending sync. Signing out now will clear local offline data.`,
        [
          { text: "Cancel", style: "cancel" },
          { text: "Discard & Sign Out", style: "destructive", onPress: () => void executeSignOutReset() }
        ]
      );
      return;
    }
    await executeSignOutReset();
  }

  useEffect(() => {
    const sub = AppState.addEventListener("change", (nextState) => {
      if (nextState === "active" && session?.access_token && session.role_name !== "CUSTOMER") {
        void syncWithClient(api, session);
      }
    });
    return () => sub.remove();
  }, [api, session, syncWithClient]);

  useEffect(() => {
    const sub = BackHandler.addEventListener("hardwareBackPress", () => {
      if (tab !== "HOME") {
        setTab("HOME");
        return true;
      }
      return false;
    });
    return () => sub.remove();
  }, [tab]);

  if (!booted) {
    return (
      <SafeAreaView style={{ flex: 1, justifyContent: "center", alignItems: "center" }}>
        <Text>Loading Khata ERP...</Text>
      </SafeAreaView>
    );
  }

  if (!session?.access_token) {
    return (
      <SafeAreaView style={{ flex: 1 }}>
        <AuthScreen initialGatewayUrl={gatewayUrl} onAuthenticated={handleAuthenticated} />
      </SafeAreaView>
    );
  }

  if (session.role_name === "CUSTOMER") {
    return (
      <SafeAreaView style={{ flex: 1 }}>
        <CustomerShopScreen api={api} session={session} onSignOut={() => void handleSignOut()} />
      </SafeAreaView>
    );
  }

  const perms = session.permissions || [];
  const canPos = hasPermission(perms, "sales:invoice:create");
  const canOrders = hasPermission(perms, "sales:invoice:read");
  const canKhata = hasPermission(perms, "khatabook:customer:read");
  const canStock = hasPermission(perms, "inventory:item:create") || hasPermission(perms, "inventory:stock:adjust");
  const canReports =
    hasPermission(perms, "reports:sales:read") ||
    hasPermission(perms, "reports:profit:read") ||
    hasPermission(perms, "expenses:entry:read") ||
    hasPermission(perms, "tenant:admin:manage");
  const canAdmin = hasPermission(perms, "tenant:admin:manage");
  const activeWs = session.workspaces?.find((w) => w.tenant_id === session.tenant_id);
  const allowedBranchIds = activeWs?.branch_ids || ["*"];
  const permittedBranches =
    allowedBranchIds.includes("*") || branches.length === 0
      ? branches
      : branches.filter((b) => allowedBranchIds.includes(b.branch_id));

  const visibleTabs: { key: MobileTab; icon: string; label: string }[] = [
    { key: "HOME", icon: "🏠", label: "Home" },
    ...(canPos ? [{ key: "POS" as const, icon: "🧾", label: "POS" }] : []),
    ...(canOrders ? [{ key: "ORDERS" as const, icon: "📦", label: "Orders" }] : []),
    ...(canOrders ? [{ key: "SALES" as const, icon: "📄", label: "Bills" }] : []),
    ...(canKhata ? [{ key: "KHATA" as const, icon: "📒", label: "Khata" }] : []),
    ...(canStock ? [{ key: "STOCK" as const, icon: "🏷", label: "Stock" }] : []),
    ...(canReports ? [{ key: "REPORTS" as const, icon: "📊", label: "Reports" }] : []),
    ...(canAdmin ? [{ key: "ADMIN" as const, icon: "⚙", label: "Admin" }] : []),
    { key: "CONFLICTS", icon: "⚠", label: conflicts.length > 0 ? `Sync(${conflicts.length})` : "Sync" }
  ];

  return (
    <MobileErrorBoundary>
      <SafeAreaView style={{ flex: 1 }}>
        <KeyboardAvoidingView style={{ flex: 1 }} behavior={Platform.OS === "ios" ? "padding" : undefined}>
          <View style={{ flex: 1 }}>
        {tab === "HOME" && (
          <MobileHomeScreen
            branding={branding}
            userRole={session.role_name}
            canSeeProfit={hasPermission(perms, "reports:profit:read")}
            canViewReports={canReports}
            canManageOrders={canOrders}
            canManageInventory={canStock}
            canManageAdmin={canAdmin}
            workspaces={session.workspaces}
            activeTenantId={session.tenant_id}
            branches={permittedBranches}
            activeBranchId={activeBranchId}
            needsDailyBranchPick={session.role_name === "CASHIER" && needsDailyBranchPick && permittedBranches.length > 1}
            onSelectBranch={(br) => void handleSelectBranch(br)}
            todayProfitPaise={todayProfitPaise}
            todaySalesPaise={todaySalesPaise}
            todayOrdersCount={todayOrdersCount}
            monthSalesPaise={monthSalesPaise}
            monthOrdersCount={monthOrdersCount}
            cachedItemsCount={items.length}
            cachedCustomersCount={customers.length}
            pendingSyncCount={pendingCount}
            conflictCount={conflicts.length}
            syncStatus={syncStatus}
            onSyncNow={() => void syncNow()}
            onSwitchWorkspace={(tid) => void handleSwitchWorkspace(tid)}
            onSignOut={() => void handleSignOut()}
            onNavigate={setTab}
          />
        )}
        {tab === "POS" && (
          <PosScreen
            branding={branding}
            items={items}
            branches={branches}
            sellerStateCode={sellerStateCode}
            taxProfile={taxProfile}
            customers={customers}
            selectedCustomerId={selectedCustomerId}
            onSelectCustomer={setSelectedCustomerId}
            onCreateCustomer={handleCreateCustomer}
            onRefresh={syncNow}
            onCheckoutSale={async (payload, key, ref) => {
              await queue.enqueue("/api/v1/sales", payload, key, ref);
              const syncedOnline = await syncWithClient(api, session);
              if (!syncedOnline) {
                const payments = payload.payments as { credit_to_khata_paise?: number } | undefined;
                await applyOfflineCreditDelta(
                  typeof payload.customer_id === "string" ? payload.customer_id : undefined,
                  payments?.credit_to_khata_paise ?? 0
                );
                await applyOfflineStockDelta(payload.lines as { item_id?: string; qty_milli?: number }[] | undefined);
              }
            }}
          />
        )}
        {tab === "KHATA" && (
          <KhatabookScreen
            branding={branding}
            customers={customers}
            selectedCustomerId={selectedCustomerId}
            onSelectCustomer={setSelectedCustomerId}
            onCreateCustomer={handleCreateCustomer}
            onRefresh={syncNow}
            onRecordEntry={async (payload, key) => {
              await queue.enqueue("/api/v1/khatabook/entries", payload, key);
              const syncedOnline = await syncWithClient(api, session);
              if (!syncedOnline) {
                const delta = payload.direction === "DEBIT" ? payload.amount_paise : -payload.amount_paise;
                await applyOfflineCreditDelta(payload.customer_id, delta);
              }
            }}
          />
        )}
        {tab === "ORDERS" && (
          <StoreOrdersScreen
            api={api}
            branding={branding}
            onOrderInvoiced={() => {
              void syncNow();
            }}
          />
        )}
        {tab === "SALES" && (
          <MobileSalesScreen
            api={api}
            branding={branding}
            canManageShift={hasPermission(perms, "sales:shift:manage")}
            canCreateReturn={hasPermission(perms, "sales:return:create")}
            onChanged={() => {
              void syncNow();
            }}
          />
        )}
        {tab === "STOCK" && (
          <MobileInventoryScreen
            api={api}
            branding={branding}
            items={items}
            branches={branches}
            onSynced={syncNow}
          />
        )}
        {tab === "REPORTS" && (
          <ReportsScreen
            api={api}
            branding={branding}
            canCloseEod={hasPermission(perms, "reports:eod:close") || canAdmin}
            canCreateExpense={hasPermission(perms, "expenses:entry:create") || canAdmin}
            onChanged={() => {
              void syncNow();
            }}
          />
        )}
        {tab === "ADMIN" && (
          <MobileAdminScreen
            api={api}
            session={session}
            branding={branding}
            branches={branches}
            onRefreshWorkspace={syncNow}
          />
        )}
        {tab === "CONFLICTS" && (
          <ConflictsScreen
            api={api}
            branding={branding}
            conflicts={conflicts}
            canResolveServer={hasPermission(perms, "offline:conflict:resolve")}
            onDismiss={async (id) => {
              await queue.dismissConflict(id);
              await refreshLocal();
            }}
          />
        )}
      </View>

      <View style={{ borderTopWidth: 1, borderColor: "#E2E8F0", backgroundColor: "#FFF" }}>
        <ScrollView
          horizontal={visibleTabs.length > 4}
          showsHorizontalScrollIndicator={false}
          contentContainerStyle={visibleTabs.length <= 4 ? { flex: 1, flexDirection: "row" } : { flexDirection: "row" }}
        >
          {visibleTabs.map((t) => {
            const active = tab === t.key;
            return (
              <TouchableOpacity
                key={t.key}
                onPress={() => setTab(t.key)}
                style={{
                  flex: visibleTabs.length <= 4 ? 1 : undefined,
                  minWidth: visibleTabs.length > 4 ? 68 : undefined,
                  paddingHorizontal: 8,
                  paddingVertical: 8,
                  alignItems: "center",
                  justifyContent: "center",
                  backgroundColor: active ? branding.primaryHex : "#FFF"
                }}
              >
                <Text style={{ fontSize: 13 }}>{t.icon}</Text>
                <Text
                  numberOfLines={1}
                  style={{ color: active ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 11, marginTop: 2 }}
                >
                  {t.label}
                </Text>
              </TouchableOpacity>
            );
          })}
          <TouchableOpacity
            onPress={() => void handleSignOut()}
            style={{
              flex: visibleTabs.length <= 4 ? 1 : undefined,
              minWidth: visibleTabs.length > 4 ? 68 : undefined,
              paddingHorizontal: 8,
              paddingVertical: 8,
              alignItems: "center",
              justifyContent: "center",
              backgroundColor: "#FEF2F2",
              borderLeftWidth: 1,
              borderColor: "#E2E8F0"
            }}
          >
            <Text style={{ fontSize: 13 }}>🚪</Text>
            <Text numberOfLines={1} style={{ color: "#DC2626", fontWeight: "700", fontSize: 11, marginTop: 2 }}>
              Sign Out
            </Text>
          </TouchableOpacity>
        </ScrollView>
      </View>
        </KeyboardAvoidingView>
      </SafeAreaView>
    </MobileErrorBoundary>
  );
}
