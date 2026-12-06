import React, { useState } from "react";
import { Linking, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { formatPaiseINR, generateIdempotencyKey, type Customer, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export interface KhatabookScreenProps {
  branding: TenantBranding;
  customers: Customer[];
  onRecordEntry: (payload: { customer_id: string; entry_type: string; amount_paise: number; note?: string }, key: string) => Promise<void>;
}

export function KhatabookScreen({ branding, customers, onRecordEntry }: KhatabookScreenProps) {
  const theme = buildThemeTokens(branding);
  const [selectedId, setSelectedId] = useState(customers[0]?.customer_id ?? "");
  const [amountRs, setAmountRs] = useState("");
  const [status, setStatus] = useState("");

  async function submitPayment() {
    if (!selectedId || !amountRs) return;
    const key = generateIdempotencyKey("mkha");
    await onRecordEntry(
      {
        customer_id: selectedId,
        entry_type: "PAYMENT_IN",
        amount_paise: Math.round(Number(amountRs) * 100),
        note: "Mobile Payment Collection"
      },
      key
    );
    setAmountRs("");
    setStatus(`Queued PAYMENT_IN (${key})`);
  }

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary, marginBottom: 10 }}>Khatabook Due Collections</Text>
      {status ? <Text style={{ color: theme.primary, marginBottom: 8 }}>{status}</Text> : null}

      <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 8, marginBottom: 14 }}>
        <TextInput
          value={amountRs}
          onChangeText={setAmountRs}
          keyboardType="numeric"
          placeholder="Received Amount (INR)"
          style={{ borderWidth: 1, borderColor: "#E2E8F0", padding: 8, borderRadius: 6, marginBottom: 8 }}
        />
        <TouchableOpacity
          onPress={() => void submitPayment()}
          style={{ backgroundColor: theme.primary, padding: 10, borderRadius: 6, alignItems: "center" }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700" }}>Record Payment In</Text>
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
