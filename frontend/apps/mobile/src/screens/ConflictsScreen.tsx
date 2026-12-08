import React from "react";
import { ScrollView, Text, TouchableOpacity, View } from "react-native";
import type { TenantBranding } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";
import type { QuarantinedConflict } from "../offline/sqliteDb";

export interface ConflictsScreenProps {
  branding: TenantBranding;
  conflicts: QuarantinedConflict[];
  onDismiss: (conflictId: string) => Promise<void>;
}

export function ConflictsScreen({ branding, conflicts, onDismiss }: ConflictsScreenProps) {
  const theme = buildThemeTokens(branding);

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary, marginBottom: 10 }}>
        Offline Sync Quarantine ({conflicts.length})
      </Text>
      {conflicts.length === 0 ? (
        <Text style={{ color: "#64748B" }}>All offline mutations synced cleanly without conflicts.</Text>
      ) : (
        conflicts.map((c) => (
          <View key={c.conflictId} style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 8, marginBottom: 10 }}>
            <Text style={{ fontWeight: "700" }}>{c.offlineReceiptRef || c.idempotencyKey}</Text>
            <Text style={{ fontSize: 12, color: "#DC2626", marginVertical: 4 }}>
              HTTP {c.statusCode}: {c.reason}
            </Text>
            <TouchableOpacity onPress={() => void onDismiss(c.conflictId)}>
              <Text style={{ color: theme.primary, fontWeight: "600" }}>Dismiss Conflict</Text>
            </TouchableOpacity>
          </View>
        ))
      )}
    </ScrollView>
  );
}
