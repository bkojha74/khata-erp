import React, { useCallback, useEffect, useState } from "react";
import { ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import type { ErpApiClient } from "@khata/api-client";
import { generateIdempotencyKey, type OfflineConflict, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";
import type { QuarantinedConflict } from "../offline/sqliteDb";

export interface ConflictsScreenProps {
  api: ErpApiClient;
  branding: TenantBranding;
  conflicts: QuarantinedConflict[];
  canResolveServer: boolean;
  onDismiss: (conflictId: string) => Promise<void>;
}

export function ConflictsScreen({ api, branding, conflicts, canResolveServer, onDismiss }: ConflictsScreenProps) {
  const theme = buildThemeTokens(branding);
  const [serverConflicts, setServerConflicts] = useState<OfflineConflict[]>([]);
  const [noteById, setNoteById] = useState<Record<string, string>>({});
  const [msg, setMsg] = useState("");
  const [busyId, setBusyId] = useState("");

  const loadServer = useCallback(async () => {
    if (!canResolveServer) return;
    try {
      const res = await api.listOfflineConflicts();
      setServerConflicts(res.conflicts || []);
    } catch {
      // ignore while offline
    }
  }, [api, canResolveServer]);

  useEffect(() => {
    void loadServer();
  }, [loadServer]);

  async function resolveServer(c: OfflineConflict) {
    setBusyId(c.conflict_id);
    setMsg("");
    try {
      const note = (noteById[c.conflict_id] || "").trim() || "Resolved via mobile supervisor";
      await api.resolveOfflineConflict(c.conflict_id, note, generateIdempotencyKey("mcres"));
      setMsg(`Resolved server conflict ${c.conflict_id}`);
      await loadServer();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to resolve conflict");
    } finally {
      setBusyId("");
    }
  }

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
        <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>
          Offline Sync Quarantine ({conflicts.length})
        </Text>
        {canResolveServer && (
          <TouchableOpacity onPress={() => void loadServer()} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}>
            <Text style={{ fontWeight: "700", fontSize: 12 }}>Refresh Server</Text>
          </TouchableOpacity>
        )}
      </View>
      {msg ? <Text style={{ color: "#15803D", fontSize: 12, fontWeight: "600", marginBottom: 8 }}>{msg}</Text> : null}

      {conflicts.length === 0 ? (
        <Text style={{ color: "#64748B", marginBottom: 14 }}>All local offline mutations synced cleanly without conflicts.</Text>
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

      {canResolveServer && (
        <View style={{ marginTop: 10, paddingBottom: 24 }}>
          <Text style={{ fontSize: 16, fontWeight: "700", color: theme.textPrimary, marginBottom: 8 }}>
            Server Reconciliation Queue ({serverConflicts.length})
          </Text>
          {serverConflicts.length === 0 ? (
            <Text style={{ color: "#64748B", fontSize: 13 }}>No server-side offline conflicts queued.</Text>
          ) : (
            serverConflicts.map((c) => (
              <View key={c.conflict_id} style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 8, marginBottom: 10, gap: 6 }}>
                <View style={{ flexDirection: "row", justifyContent: "space-between" }}>
                  <Text style={{ fontWeight: "700" }}>{c.idempotency_key || c.txn_id}</Text>
                  <Text style={{ fontSize: 11, fontWeight: "700", color: c.status === "OPEN" ? "#DC2626" : "#15803D" }}>{c.status}</Text>
                </View>
                <Text style={{ fontSize: 12, color: "#475569" }}>{c.conflict_reason}</Text>
                {c.status === "OPEN" && (
                  <View style={{ flexDirection: "row", gap: 8 }}>
                    <TextInput
                      value={noteById[c.conflict_id] ?? "Reconciled after stock/credit check"}
                      onChangeText={(v) => setNoteById((prev) => ({ ...prev, [c.conflict_id]: v }))}
                      style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 6, fontSize: 12 }}
                    />
                    <TouchableOpacity
                      disabled={busyId === c.conflict_id}
                      onPress={() => void resolveServer(c)}
                      style={{ backgroundColor: theme.primary, paddingHorizontal: 12, justifyContent: "center", borderRadius: 6 }}
                    >
                      <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>Resolve</Text>
                    </TouchableOpacity>
                  </View>
                )}
              </View>
            ))
          )}
        </View>
      )}
    </ScrollView>
  );
}
