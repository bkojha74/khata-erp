import React, { useEffect, useMemo, useState } from "react";
import { Linking, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { formatPaiseINR, generateIdempotencyKey, type Customer, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";
import { CustomerPickerModal, type CreateCustomerInput } from "../components/CustomerPickerModal";

export interface KhatabookScreenProps {
  branding: TenantBranding;
  customers: Customer[];
  selectedCustomerId?: string;
  onSelectCustomer?: (customerId: string) => void;
  onCreateCustomer?: (input: CreateCustomerInput) => Promise<Customer>;
  onRefresh?: () => Promise<void>;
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

export function KhatabookScreen({
  branding,
  customers,
  selectedCustomerId: controlledCustomerId,
  onSelectCustomer,
  onCreateCustomer,
  onRefresh,
  onRecordEntry
}: KhatabookScreenProps) {
  const theme = buildThemeTokens(branding);
  const [localId, setLocalId] = useState(customers[0]?.customer_id ?? "");
  const [showCustomerModal, setShowCustomerModal] = useState(false);
  const [mode, setMode] = useState<"GOT" | "GAVE">("GOT");
  const [payMode, setPayMode] = useState<"CASH" | "UPI" | "BANK_TRANSFER">("CASH");
  const [searchQ, setSearchQ] = useState("");
  const [dueOnly, setDueOnly] = useState(false);
  const [amountRs, setAmountRs] = useState("");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [status, setStatus] = useState("");

  const selectedId =
    controlledCustomerId && customers.some((c) => c.customer_id === controlledCustomerId)
      ? controlledCustomerId
      : localId && customers.some((c) => c.customer_id === localId)
        ? localId
        : customers[0]?.customer_id ?? "";

  useEffect(() => {
    if (controlledCustomerId) {
      setLocalId(controlledCustomerId);
    } else if (!localId && customers[0]?.customer_id) {
      setLocalId(customers[0].customer_id);
    }
  }, [controlledCustomerId, customers, localId]);

  const setSelectedId = (cid: string) => {
    setLocalId(cid);
    onSelectCustomer?.(cid);
  };

  const totalCreditPaise = useMemo(
    () => customers.reduce((sum, c) => sum + (c.current_balance_paise || 0), 0),
    [customers]
  );
  const selectedCustomer = customers.find((c) => c.customer_id === selectedId);

  async function submitPayment() {
    if (busy) return;
    if (!selectedId) {
      setStatus("Select or add a customer first.");
      return;
    }
    const parsedRs = Number(amountRs);
    const amountPaise = Math.round(parsedRs * 100);
    if (!Number.isFinite(parsedRs) || !Number.isFinite(amountPaise) || amountPaise <= 0) {
      setStatus("Enter a valid amount greater than ₹0.");
      return;
    }
    setBusy(true);
    const key = generateIdempotencyKey("mkha");
    const isGot = mode === "GOT";
    try {
      await onRecordEntry(
        {
          customer_id: selectedId,
          txn_id: key,
          direction: isGot ? "CREDIT" : "DEBIT",
          source_type: isGot ? "PAYMENT_GOT" : "MANUAL_GAVE",
          amount_paise: amountPaise,
          payment_mode: isGot ? payMode : undefined,
          notes: note.trim() || (isGot ? "Mobile Payment Collection" : "Mobile Khata Udhaar")
        },
        key
      );
      setAmountRs("");
      setNote("");
      setStatus(
        `${isGot ? "Payment Got (-Due)" : "Udhaar Given (+Due)"}: ${formatPaiseINR(amountPaise)} for ${selectedCustomer?.name || "customer"}`
      );
    } catch (err) {
      setStatus(err instanceof Error ? err.message : "Failed to save Khata entry");
    } finally {
      setBusy(false);
    }
  }

  return (
    <ScrollView keyboardShouldPersistTaps="handled" style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
        <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>Khatabook Due Collections</Text>
        <View style={{ flexDirection: "row", gap: 6 }}>
          {onRefresh && (
            <TouchableOpacity
              onPress={() => {
                setStatus("Refreshing balances...");
                void onRefresh().then(() => setStatus("Balances refreshed."));
              }}
              style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 8, paddingVertical: 6, borderRadius: 6 }}
            >
              <Text style={{ color: "#1E293B", fontSize: 11, fontWeight: "700" }}>Refresh</Text>
            </TouchableOpacity>
          )}
          <TouchableOpacity
            onPress={() => setShowCustomerModal(true)}
            style={{ backgroundColor: theme.primary, paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
          >
            <Text style={{ color: "#FFF", fontSize: 11, fontWeight: "700" }}>+ Customer</Text>
          </TouchableOpacity>
        </View>
      </View>

      <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 8, marginBottom: 12, borderWidth: 1, borderColor: "#E2E8F0" }}>
        <Text style={{ fontSize: 12, color: "#64748B" }}>Total Khata Credit Receivable ({customers.length} customers)</Text>
        <Text style={{ fontSize: 22, fontWeight: "800", color: totalCreditPaise > 0 ? "#DC2626" : theme.primary, marginTop: 2 }}>
          {formatPaiseINR(totalCreditPaise)}
        </Text>
        {selectedCustomer && (
          <Text style={{ fontSize: 12, color: "#334155", marginTop: 6 }}>
            Active: <Text style={{ fontWeight: "700" }}>{selectedCustomer.name}</Text> • Due:{" "}
            <Text style={{ fontWeight: "700" }}>{formatPaiseINR(selectedCustomer.current_balance_paise)}</Text> / Limit:{" "}
            {formatPaiseINR(selectedCustomer.credit_limit_paise)}
          </Text>
        )}
      </View>

      {status ? <Text style={{ color: theme.primary, marginBottom: 8, fontWeight: "600" }}>{status}</Text> : null}

      <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 8, marginBottom: 14 }}>
        <View style={{ flexDirection: "row", gap: 8, marginBottom: 8 }}>
          <TouchableOpacity
            onPress={() => setMode("GOT")}
            style={{ flex: 1, padding: 8, borderRadius: 6, alignItems: "center", backgroundColor: mode === "GOT" ? "#16A34A" : "#E2E8F0" }}
          >
            <Text style={{ color: mode === "GOT" ? "#FFF" : "#1E293B", fontWeight: "700" }}>You Got (-Due)</Text>
          </TouchableOpacity>
          <TouchableOpacity
            onPress={() => setMode("GAVE")}
            style={{ flex: 1, padding: 8, borderRadius: 6, alignItems: "center", backgroundColor: mode === "GAVE" ? "#DC2626" : "#E2E8F0" }}
          >
            <Text style={{ color: mode === "GAVE" ? "#FFF" : "#1E293B", fontWeight: "700" }}>You Gave (+Udhaar)</Text>
          </TouchableOpacity>
        </View>
        {selectedCustomer && mode === "GOT" && selectedCustomer.current_balance_paise > 0 && (
          <TouchableOpacity
            onPress={() => setAmountRs((selectedCustomer.current_balance_paise / 100).toFixed(2))}
            style={{ backgroundColor: "#F0FDFA", borderWidth: 1, borderColor: theme.primary, padding: 8, borderRadius: 6, marginBottom: 8, alignItems: "center" }}
          >
            <Text style={{ color: theme.primary, fontSize: 12, fontWeight: "700" }}>
              1-Tap Settle Full Due ({formatPaiseINR(selectedCustomer.current_balance_paise)})
            </Text>
          </TouchableOpacity>
        )}
        {mode === "GOT" && (
          <View style={{ flexDirection: "row", gap: 6, marginBottom: 8 }}>
            {(["CASH", "UPI", "BANK_TRANSFER"] as const).map((pm) => (
              <TouchableOpacity
                key={pm}
                onPress={() => setPayMode(pm)}
                style={{ flex: 1, paddingVertical: 6, borderRadius: 6, alignItems: "center", backgroundColor: payMode === pm ? theme.secondary : "#F1F5F9" }}
              >
                <Text style={{ color: payMode === pm ? "#FFF" : "#334155", fontSize: 11, fontWeight: "700" }}>
                  {pm === "BANK_TRANSFER" ? "BANK" : pm}
                </Text>
              </TouchableOpacity>
            ))}
          </View>
        )}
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
          disabled={busy}
          onPress={() => void submitPayment()}
          style={{ backgroundColor: theme.primary, padding: 10, borderRadius: 6, alignItems: "center", opacity: busy ? 0.6 : 1 }}
        >
          <Text style={{ color: "#FFF", fontWeight: "700" }}>
            {busy ? "Saving..." : mode === "GOT" ? "Record Payment Got" : "Record Udhaar Given"}
          </Text>
        </TouchableOpacity>
      </View>

      <View style={{ flexDirection: "row", gap: 8, marginBottom: 8 }}>
        <TextInput
          value={searchQ}
          onChangeText={setSearchQ}
          placeholder="Filter customers by name or phone..."
          style={{ flex: 1, backgroundColor: "#FFF", borderWidth: 1, borderColor: "#E2E8F0", padding: 8, borderRadius: 6 }}
        />
        <TouchableOpacity
          onPress={() => setDueOnly((v) => !v)}
          style={{ paddingHorizontal: 10, justifyContent: "center", borderRadius: 6, backgroundColor: dueOnly ? "#DC2626" : "#E2E8F0" }}
        >
          <Text style={{ color: dueOnly ? "#FFF" : "#1E293B", fontSize: 11, fontWeight: "700" }}>Due &gt; 0</Text>
        </TouchableOpacity>
      </View>

      {customers
        .filter((c) => {
          if (dueOnly && c.current_balance_paise <= 0) return false;
          const q = searchQ.trim().toLowerCase();
          return !q || c.name.toLowerCase().includes(q) || (c.phone || "").toLowerCase().includes(q);
        })
        .map((c) => (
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
          <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
            <Text style={{ fontWeight: "700", color: "#0F172A" }}>{c.name}</Text>
            <Text style={{ fontWeight: "700", color: c.current_balance_paise > 0 ? "#DC2626" : theme.primary }}>
              Due: {formatPaiseINR(c.current_balance_paise)}
            </Text>
          </View>
          <Text style={{ fontSize: 12, color: "#64748B", marginTop: 2 }}>
            {c.phone} • Credit Limit: {formatPaiseINR(c.credit_limit_paise)}
          </Text>
          <TouchableOpacity
            onPress={() => {
              const msg = encodeURIComponent(`Reminder from ${branding.companyName}: Due balance ${formatPaiseINR(c.current_balance_paise)}`);
              const digits = c.phone.replace(/\D/g, "");
              const waPhone = digits.length === 10 ? `91${digits}` : digits;
              void Linking.openURL(`https://wa.me/${waPhone}?text=${msg}`);
            }}
            style={{ marginTop: 6 }}
          >
            <Text style={{ color: theme.primary, fontSize: 12, fontWeight: "600" }}>Send WhatsApp Reminder →</Text>
          </TouchableOpacity>
        </TouchableOpacity>
      ))}

      <CustomerPickerModal
        visible={showCustomerModal}
        branding={branding}
        customers={customers}
        selectedCustomerId={selectedId}
        onClose={() => setShowCustomerModal(false)}
        onSelectCustomer={(cid) => setSelectedId(cid)}
        onCreateCustomer={
          onCreateCustomer
            ? async (input) => {
                const created = await onCreateCustomer(input);
                setStatus(`Added customer: ${created.name}`);
                return created;
              }
            : undefined
        }
      />
    </ScrollView>
  );
}
