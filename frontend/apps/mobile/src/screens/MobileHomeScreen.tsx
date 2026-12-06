import React from "react";
import { View, Text, SafeAreaView, TouchableOpacity } from "react-native";
import { formatPaiseINR, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export interface MobileHomeProps {
  branding: TenantBranding;
  todayProfitPaise?: number;
  pendingSyncCount?: number;
  conflictCount?: number;
  onSyncNow?: () => void;
  onNavigate?: (tab: "HOME" | "POS" | "KHATA" | "CONFLICTS") => void;
}

export function MobileHomeScreen({
  branding,
  todayProfitPaise = 250000,
  pendingSyncCount = 0,
  conflictCount = 0,
  onSyncNow,
  onNavigate
}: MobileHomeProps) {
  const theme = buildThemeTokens(branding);

  return (
    <SafeAreaView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <View style={{ backgroundColor: theme.secondary, padding: 16, borderRadius: 12, marginBottom: 16 }}>
        <Text style={{ color: "#FFFFFF", fontSize: 20, fontWeight: "700" }}>{branding.companyName}</Text>
        <Text style={{ color: "#CBD5E1", fontSize: 12 }}>Tenant: {branding.tenantCode}</Text>
      </View>

      <View style={{ backgroundColor: "#FFFFFF", padding: 16, borderRadius: 12, marginBottom: 14 }}>
        <Text style={{ color: theme.textPrimary, fontSize: 14 }}>Today&apos;s Profit</Text>
        <Text style={{ color: theme.primary, fontSize: 24, fontWeight: "700" }}>{formatPaiseINR(todayProfitPaise)}</Text>
      </View>

      <View style={{ backgroundColor: "#FFFFFF", padding: 16, borderRadius: 12, marginBottom: 14 }}>
        <Text style={{ color: theme.textPrimary, fontSize: 14, fontWeight: "600" }}>
          Offline Sync Status: {pendingSyncCount} pending / {conflictCount} conflicts
        </Text>
        {onSyncNow && (
          <TouchableOpacity
            onPress={onSyncNow}
            style={{ marginTop: 10, backgroundColor: theme.primary, padding: 10, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFFFFF", fontWeight: "700" }}>Sync Queued Entries Now</Text>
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
    </SafeAreaView>
  );
}
