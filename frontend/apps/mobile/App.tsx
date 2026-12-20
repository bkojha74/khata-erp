import React, { useCallback, useEffect, useMemo, useState } from "react";
import { SafeAreaView, Text, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import {
  generateIdempotencyKey,
  normalizeTenantBranding,
  type AuthSession,
  type Customer,
  type InventoryItem,
  type TenantBranding
} from "@khata/shared-types";
import type { CreateCustomerInput } from "./src/components/CustomerPickerModal";
import { OfflineSyncQueue, type QuarantinedConflict } from "./src/offline/offlineQueue";
import { ExpoSqliteStorageDriver } from "./src/offline/sqliteDb";
import { AuthScreen } from "./src/screens/AuthScreen";
import { MobileHomeScreen } from "./src/screens/MobileHomeScreen";
import { PosScreen } from "./src/screens/PosScreen";
import { KhatabookScreen } from "./src/screens/KhatabookScreen";
import { ConflictsScreen } from "./src/screens/ConflictsScreen";

const DEFAULT_GATEWAY_URL = process.env.EXPO_PUBLIC_GATEWAY_URL || "http://localhost:8080";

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

export default function App() {
  const [booted, setBooted] = useState(false);
  const [session, setSession] = useState<AuthSession | null>(null);
  const [branding, setBranding] = useState<TenantBranding>(DEFAULT_BRANDING);
  const [gatewayUrl, setGatewayUrl] = useState(DEFAULT_GATEWAY_URL);
  const [todayProfitPaise, setTodayProfitPaise] = useState(0);
  const [syncStatus, setSyncStatus] = useState("");
  const [tab, setTab] = useState<"HOME" | "POS" | "KHATA" | "CONFLICTS">("HOME");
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
        getTenantCode: () => session?.tenant_code ?? null,
        getBranchId: () => session?.branch_id ?? null,
        onTokensRefreshed: (refreshed) => {
          void persistSession(refreshed);
        },
        onUnauthorized: () => {
          void persistSession(null);
        }
      }),
    [gatewayUrl, session, persistSession]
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
      const [rawSess, rawBrd, rawGw] = await Promise.all([
        storage.getKv(KV_SESSION),
        storage.getKv(KV_BRANDING),
        storage.getKv(KV_GATEWAY)
      ]);
      if (rawGw) setGatewayUrl(rawGw);
      if (rawSess) {
        try {
          setSession(JSON.parse(rawSess) as AuthSession);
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
      await refreshLocal();
      setBooted(true);
    })();
  }, [storage, refreshLocal]);

  const syncWithClient = useCallback(
    async (client: ErpApiClient, activeSess: AuthSession | null): Promise<boolean> => {
      if (!activeSess?.access_token) {
        await refreshLocal();
        return false;
      }
      let ok = false;
      try {
        const flushed = await queue.flush(client);
        const pulled = await queue.syncCatalog(client);
        const today = new Date().toISOString().slice(0, 10);
        const [repRes, brdRes] = await Promise.allSettled([
          client.getProfitBreakdown(today),
          client.getTenant()
        ]);
        if (repRes.status === "fulfilled") {
          setTodayProfitPaise(repRes.value.summary?.net_profit_paise ?? 0);
        }
        if (brdRes.status === "fulfilled") {
          await persistBranding(normalizeTenantBranding(brdRes.value));
        }
        setSyncStatus(
          `Synced ${flushed.synced} queued, ${flushed.quarantined} conflicts; pulled ${pulled.items} SKUs & ${pulled.customers} customers.`
        );
        ok = true;
      } catch (err) {
        setSyncStatus(err instanceof Error ? `Offline mode (${err.message})` : "Offline mode — local SQLite active");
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

  async function syncNow() {
    await syncWithClient(api, session);
  }

  async function handleAuthenticated(nextSession: AuthSession, nextBranding: TenantBranding, nextGw: string) {
    await storage.setKv(KV_GATEWAY, nextGw);
    setGatewayUrl(nextGw);
    await persistSession(nextSession);
    await persistBranding(nextBranding);
    const authedClient = new ErpApiClient({
      baseUrl: nextGw,
      getToken: () => nextSession.access_token,
      getRefreshToken: () => nextSession.refresh_token,
      getTenantCode: () => nextSession.tenant_code,
      getBranchId: () => nextSession.branch_id
    });
    await syncWithClient(authedClient, nextSession);
    setTab("HOME");
  }

  async function handleSwitchWorkspace(targetTenantId: string) {
    const next = await api.switchWorkspace(targetTenantId);
    await storage.clearCatalogCache();
    setSelectedCustomerId("");
    await persistSession(next);
    setTab("HOME");
  }

  async function handleSignOut() {
    await storage.clearAllData();
    setSession(null);
    setBranding(DEFAULT_BRANDING);
    setItems([]);
    setCustomers([]);
    setSelectedCustomerId("");
    setPendingCount(0);
    setConflicts([]);
    setTodayProfitPaise(0);
    setSyncStatus("");
  }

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

  return (
    <SafeAreaView style={{ flex: 1 }}>
      <View style={{ flex: 1 }}>
        {tab === "HOME" && (
          <MobileHomeScreen
            branding={branding}
            userRole={session.role_name}
            workspaces={session.workspaces}
            activeTenantId={session.tenant_id}
            todayProfitPaise={todayProfitPaise}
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
        {tab === "CONFLICTS" && (
          <ConflictsScreen
            branding={branding}
            conflicts={conflicts}
            onDismiss={async (id) => {
              await queue.dismissConflict(id);
              await refreshLocal();
            }}
          />
        )}
      </View>

      <View style={{ flexDirection: "row", borderTopWidth: 1, borderColor: "#E2E8F0", backgroundColor: "#FFF" }}>
        {(["HOME", "POS", "KHATA", "CONFLICTS"] as const).map((t) => (
          <TouchableOpacity
            key={t}
            onPress={() => setTab(t)}
            style={{
              flex: 1,
              paddingVertical: 12,
              alignItems: "center",
              backgroundColor: tab === t ? branding.primaryHex : "#FFF"
            }}
          >
            <Text style={{ color: tab === t ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 12 }}>
              {t === "CONFLICTS" ? `CONFLICTS (${conflicts.length})` : t}
            </Text>
          </TouchableOpacity>
        ))}
      </View>
    </SafeAreaView>
  );
}
