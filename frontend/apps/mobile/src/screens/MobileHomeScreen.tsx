import React from "react";
import { ScrollView, Text, TouchableOpacity, View } from "react-native";
import { formatPaiseINR, type TenantBranding, type WorkspaceMembership } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export interface MobileHomeProps {
  branding: TenantBranding;
  userRole?: string;
  workspaces?: WorkspaceMembership[];
  activeTenantId?: string;
  todayProfitPaise?: number;
  cachedItemsCount?: number;
  cachedCustomersCount?: number;
  pendingSyncCount?: number;
  conflictCount?: number;
  syncStatus?: string;
  onSyncNow?: () => void;
  onSwitchWorkspace?: (tenantId: string) => void;
  onSignOut?: () => void;
  onNavigate?: (tab: "HOME" | "POS" | "KHATA" | "CONFLICTS") => void;
}

export function MobileHomeScreen({
  branding,
  userRole,
  workspaces = [],
  activeTenantId,
  todayProfitPaise = 0,
  cachedItemsCount = 0,
  cachedCustomersCount = 0,
  pendingSyncCount = 0,
  conflictCount = 0,
  syncStatus,
  onSyncNow,
  onSwitchWorkspace,
  onSignOut,
  onNavigate
}: MobileHomeProps) {
  const theme = buildThemeTokens(branding);

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <View style={{ backgroundColor: theme.secondary, padding: 16, borderRadius: 12, marginBottom: 16 }}>
        <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
          <View style={{ flex: 1 }}>
            <Text style={{ color: "#FFFFFF", fontSize: 20, fontWeight: "700" }}>{branding.companyName}</Text>
            <Text style={{ color: "#CBD5E1", fontSize: 12 }}>
              Workspace: {branding.tenantCode} {userRole ? `• ${userRole}` : ""}
            </Text>
          </View>
          {onSignOut && (
            <TouchableOpacity onPress={onSignOut} style={{ backgroundColor: "rgba(255,255,255,0.16)", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}>
              <Text style={{ color: "#FFF", fontSize: 12, fontWeight: "600" }}>Sign Out</Text>
            </TouchableOpacity>
          )}
        </View>
      </View>

      {workspaces.length > 1 && onSwitchWorkspace && (
        <View style={{ backgroundColor: "#FFFFFF", padding: 14, borderRadius: 12, marginBottom: 14 }}>
          <Text style={{ color: theme.textPrimary, fontSize: 13, fontWeight: "700", marginBottom: 8 }}>Switch Workspace</Text>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
            {workspaces.map((ws) => {
              const active = ws.tenant_id === activeTenantId;
              return (
                <TouchableOpacity
                  key={ws.tenant_id}
                  onPress={() => !active && onSwitchWorkspace(ws.tenant_id)}
                  style={{
                    paddingHorizontal: 10,
                    paddingVertical: 6,
                    borderRadius: 6,
                    backgroundColor: active ? theme.primary : "#E2E8F0"
                  }}
                >
                  <Text style={{ color: active ? "#FFF" : "#1E293B", fontSize: 12, fontWeight: "600" }}>
                    {ws.company_name} ({ws.role_name})
                  </Text>
                </TouchableOpacity>
              );
            })}
          </View>
        </View>
      )}

      <View style={{ backgroundColor: "#FFFFFF", padding: 16, borderRadius: 12, marginBottom: 14 }}>
        <Text style={{ color: theme.textPrimary, fontSize: 14 }}>Today&apos;s Net Profit</Text>
        <Text style={{ color: theme.primary, fontSize: 24, fontWeight: "700" }}>{formatPaiseINR(todayProfitPaise)}</Text>
      </View>

      <View style={{ backgroundColor: "#FFFFFF", padding: 16, borderRadius: 12, marginBottom: 14 }}>
        <Text style={{ color: theme.textPrimary, fontSize: 14, fontWeight: "600" }}>
          Offline Sync: {pendingSyncCount} queued / {conflictCount} conflicts
        </Text>
        <Text style={{ color: "#64748B", fontSize: 12, marginTop: 4 }}>
          Local SQLite Cache: {cachedItemsCount} SKUs • {cachedCustomersCount} Customers
        </Text>
        {syncStatus ? <Text style={{ color: theme.primary, fontSize: 12, marginTop: 6 }}>{syncStatus}</Text> : null}
        {onSyncNow && (
          <TouchableOpacity
            onPress={onSyncNow}
            style={{ marginTop: 10, backgroundColor: theme.primary, padding: 10, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFFFFF", fontWeight: "700" }}>Sync Queue &amp; Pull Catalog</Text>
          </TouchableOpacity>
        )}
      </View>

      {onNavigate && (
        <View style={{ flexDirection: "row", gap: 8 }}>
          <TouchableOpacity
            onPress={() => onNavigate("POS")}
            style={{ flex: 1, backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Quick POS</Text>
          </TouchableOpacity>
          <TouchableOpacity
            onPress={() => onNavigate("KHATA")}
            style={{ flex: 1, backgroundColor: theme.secondary, padding: 12, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Khatabook</Text>
          </TouchableOpacity>
        </View>
      )}
    </ScrollView>
  );
}
