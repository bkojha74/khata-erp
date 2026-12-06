import React, { useCallback, useEffect, useMemo, useState } from "react";
import { SafeAreaView, Text, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import type { Customer, InventoryItem, TenantBranding } from "@khata/shared-types";
import { OfflineSyncQueue, type QuarantinedConflict } from "./src/offline/offlineQueue";
import { ExpoSqliteStorageDriver } from "./src/offline/sqliteDb";
import { MobileHomeScreen } from "./src/screens/MobileHomeScreen";
import { PosScreen } from "./src/screens/PosScreen";
import { KhatabookScreen } from "./src/screens/KhatabookScreen";
import { ConflictsScreen } from "./src/screens/ConflictsScreen";

const DEMO_BRANDING: TenantBranding = {
  companyName: "Sharma Traders",
  tenantCode: "sharma-traders-demo",
  primaryHex: "#0F766E",
  secondaryHex: "#1E293B",
  accentHex: "#F59E0B"
};

export default function App() {
  const [tab, setTab] = useState<"HOME" | "POS" | "KHATA" | "CONFLICTS">("HOME");
  const [items, setItems] = useState<InventoryItem[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [pendingCount, setPendingCount] = useState(0);
  const [conflicts, setConflicts] = useState<QuarantinedConflict[]>([]);

  const storage = useMemo(() => new ExpoSqliteStorageDriver(), []);
  const queue = useMemo(() => new OfflineSyncQueue(storage), [storage]);
  const api = useMemo(
    () =>
      new ErpApiClient({
        baseUrl: process.env.EXPO_PUBLIC_GATEWAY_URL || "http://localhost:8080",
        getToken: () => null
      }),
    []
  );

  const refreshLocal = useCallback(async () => {
    await storage.init();
    setItems(await storage.listItems());
    setCustomers(await storage.listCustomers());
    setPendingCount(await queue.pendingCount());
    setConflicts(await queue.listConflicts());
  }, [storage, queue]);

  useEffect(() => {
    void refreshLocal();
  }, [refreshLocal]);

  async function syncNow() {
    await queue.flush(api);
    await refreshLocal();
  }

  return (
    <SafeAreaView style={{ flex: 1 }}>
      <View style={{ flex: 1 }}>
        {tab === "HOME" && (
          <MobileHomeScreen
            branding={DEMO_BRANDING}
            pendingSyncCount={pendingCount}
            conflictCount={conflicts.length}
            onSyncNow={() => void syncNow()}
            onNavigate={setTab}
          />
        )}
        {tab === "POS" && (
          <PosScreen
            branding={DEMO_BRANDING}
            items={items}
            onCheckoutSale={async (payload, key, ref) => {
              await queue.enqueue("/api/v1/sales", payload, key, ref);
              await syncNow();
            }}
          />
        )}
        {tab === "KHATA" && (
          <KhatabookScreen
            branding={DEMO_BRANDING}
            customers={customers}
            onRecordEntry={async (payload, key) => {
              await queue.enqueue("/api/v1/khatabook/entries", payload, key);
              await syncNow();
            }}
          />
        )}
        {tab === "CONFLICTS" && (
          <ConflictsScreen
            branding={DEMO_BRANDING}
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
          <TouchableOpacity key={t} onPress={() => setTab(t)} style={{ flex: 1, paddingVertical: 12, alignItems: "center" }}>
            <Text style={{ fontWeight: tab === t ? "700" : "400" }}>{t}</Text>
          </TouchableOpacity>
        ))}
      </View>
    </SafeAreaView>
  );
}
