import React, { useState } from "react";
import { Linking, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { formatPaiseINR, generateIdempotencyKey, type Customer, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export interface KhatabookScreenProps {
  branding: TenantBranding;
  customers: Customer[];
  onRecordEntry: (
    payload: {
      customer_id: string;
      txn_id: string;
      direction: "CREDIT" | "DEBIT";
      source_type: string;
      amount_paise: number;
      payment_mode?: string;
      notes?: string;
    },
    key: string
  ) => Promise<void>;
}

export function KhatabookScreen({ branding, customers, onRecordEntry }: KhatabookScreenProps) {
  const theme = buildThemeTokens(branding);
  const [selectedId, setSelectedId] = useState(customers[0]?.customer_id ?? "");
  const [mode, setMode] = useState<"GOT" | "GAVE">("GOT");
  const [amountRs, setAmountRs] = useState("");
  const [note, setNote] = useState("");
  const [status, setStatus] = useState("");

  async function submitPayment() {
    if (!selectedId || !amountRs) return;
    const key = generateIdempotencyKey("mkha");
    const isGot = mode === "GOT";
    await onRecordEntry(
      {
        customer_id: selectedId,
        txn_id: key,
        direction: isGot ? "CREDIT" : "DEBIT",
        source_type: isGot ? "PAYMENT_GOT" : "MANUAL_GAVE",
        amount_paise: Math.round(Number(amountRs) * 100),
        payment_mode: isGot ? "CASH" : undefined,
        notes: note.trim() || (isGot ? "Mobile Payment Collection" : "Mobile Khata Udhaar")
      },
      key
    );
    setAmountRs("");
    setNote("");
    setStatus(`Queued ${isGot ? "You Got (Credit)" : "You Gave (Debit)"} (${key})`);
  }

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary, marginBottom: 10 }}>Khatabook Due Collections</Text>
      {status ? <Text style={{ color: theme.primary, marginBottom: 8 }}>{status}</Text> : null}

      <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 8, marginBottom: 14 }}>
        <View style={{ flexDirection: "row", gap: 8, marginBottom: 8 }}>
          <TouchableOpacity
            onPress={() => setMode("GOT")}
            style={{ flex: 1, padding: 8, borderRadius: 6, alignItems: "center", backgroundColor: mode === "GOT" ? "#16A34A" : "#E2E8F0" }}
          >
            <Text style={{ color: mode === "GOT" ? "#FFF" : "#1E293B", fontWeight: "700" }}>You Got (Payment)</Text>
          </TouchableOpacity>
          <TouchableOpacity
            onPress={() => setMode("GAVE")}
            style={{ flex: 1, padding: 8, borderRadius: 6, alignItems: "center", backgroundColor: mode === "GAVE" ? "#DC2626" : "#E2E8F0" }}
          >
            <Text style={{ color: mode === "GAVE" ? "#FFF" : "#1E293B", fontWeight: "700" }}>You Gave (Udhaar)</Text>
          </TouchableOpacity>
        </View>
        <TextInput
          value={amountRs}
          onChangeText={setAmountRs}
          keyboardType="numeric"
          placeholder="Amount (INR)"
          style={{ borderWidth: 1, borderColor: "#E2E8F0", padding: 8, borderRadius: 6, marginBottom: 8 }}
        />
        <TextInput
          value={note}
          onChangeText={setNote}
          placeholder="Note (optional)"
          style={{ borderWidth: 1, borderColor: "#E2E8F0", padding: 8, borderRadius: 6, marginBottom: 8 }}
        />
        <TouchableOpacity
          onPress={() => void submitPayment()}
          style={{ backgroundColor: theme.primary, padding: 10, borderRadius: 6, alignItems: "center" }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700" }}>
            {mode === "GOT" ? "Record Payment Got" : "Record Udhaar Given"}
          </Text>
        </TouchableOpacity>
      </View>

      {customers.map((c) => (
        <TouchableOpacity
          key={c.customer_id}
          onPress={() => setSelectedId(c.customer_id)}
          style={{
            backgroundColor: "#FFF",
            padding: 12,
            borderRadius: 8,
            marginBottom: 8,
            borderWidth: selectedId === c.customer_id ? 2 : 0,
            borderColor: theme.primary
          }}
        >
          <Text style={{ fontWeight: "700" }}>{c.name}</Text>
          <Text style={{ fontSize: 12, color: "#64748B" }}>Due: {formatPaiseINR(c.current_balance_paise)}</Text>
          <TouchableOpacity
            onPress={() => {
              const msg = encodeURIComponent(`Reminder from ${branding.companyName}: Due balance ${formatPaiseINR(c.current_balance_paise)}`);
              void Linking.openURL(`https://wa.me/91${c.phone}?text=${msg}`);
            }}
            style={{ marginTop: 6 }}
          >
            <Text style={{ color: theme.primary, fontSize: 12, fontWeight: "600" }}>Send WhatsApp Reminder →</Text>
          </TouchableOpacity>
        </TouchableOpacity>
      ))}
    </ScrollView>
  );
}
