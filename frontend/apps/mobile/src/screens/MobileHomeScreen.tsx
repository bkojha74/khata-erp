import React from "react";
import { View, Text, SafeAreaView } from "react-native";
import { formatPaiseINR, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export function MobileHomeScreen({ branding }: { branding: TenantBranding }) {
  const theme = buildThemeTokens(branding);

  return (
    <SafeAreaView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <View style={{ backgroundColor: theme.secondary, padding: 16, borderRadius: 12, marginBottom: 16 }}>
        <Text style={{ color: "#FFFFFF", fontSize: 20, fontWeight: "700" }}>{branding.companyName}</Text>
        <Text style={{ color: "#CBD5E1", fontSize: 12 }}>Tenant: {branding.tenantCode}</Text>
      </View>
      <View style={{ backgroundColor: "#FFFFFF", padding: 16, borderRadius: 12 }}>
        <Text style={{ color: theme.textPrimary, fontSize: 14 }}>Today&apos;s Profit</Text>
        <Text style={{ color: theme.primary, fontSize: 24, fontWeight: "700" }}>{formatPaiseINR(250000)}</Text>
      </View>
    </SafeAreaView>
  );
}
