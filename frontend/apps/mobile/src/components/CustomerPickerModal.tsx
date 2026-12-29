import React, { useMemo, useState } from "react";
import { Modal, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { formatPaiseINR, type Customer, type TenantBranding } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export interface CreateCustomerInput {
  name: string;
  phone: string;
  credit_limit_paise: number;
  gstin?: string;
  state_code?: string;
}

export interface CustomerPickerModalProps {
  visible: boolean;
  branding: TenantBranding;
  customers: Customer[];
  selectedCustomerId: string;
  onClose: () => void;
  onSelectCustomer: (customerId: string) => void;
  onCreateCustomer?: (input: CreateCustomerInput) => Promise<Customer>;
}

/** Popup modal for searching existing customers or onboarding a new Khata customer in-flow. */
export function CustomerPickerModal({
  visible,
  branding,
  customers,
  selectedCustomerId,
  onClose,
  onSelectCustomer,
  onCreateCustomer
}: CustomerPickerModalProps) {
  const theme = buildThemeTokens(branding);
  const [search, setSearch] = useState("");
  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [creditLimitRs, setCreditLimitRs] = useState("5000");
  const [gstin, setGstin] = useState("");
  const [stateCode, setStateCode] = useState("27");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return customers;
    return customers.filter(
      (c) => c.name.toLowerCase().includes(q) || (c.phone || "").toLowerCase().includes(q)
    );
  }, [customers, search]);

  async function handleCreate() {
    if (!onCreateCustomer) return;
    if (!name.trim() || !phone.trim()) {
      setErr("Customer name and phone are required.");
      return;
    }
    setErr("");
    setBusy(true);
    try {
      const created = await onCreateCustomer({
        name: name.trim(),
        phone: phone.trim(),
        credit_limit_paise: Math.round(Number(creditLimitRs || 0) * 100),
        gstin: gstin.trim() || undefined,
        state_code: stateCode.trim() || "27"
      });
      setName("");
      setPhone("");
      setGstin("");
      setSearch("");
      onSelectCustomer(created.customer_id);
      onClose();
    } catch (e) {
      setErr(e instanceof Error ? e.message : "Failed to create customer");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal visible={visible} animationType="slide" transparent onRequestClose={onClose}>
      <View style={{ flex: 1, backgroundColor: "rgba(15, 23, 42, 0.5)", justifyContent: "center", padding: 16 }}>
        <View style={{ backgroundColor: "#FFF", borderRadius: 12, padding: 16, maxHeight: "88%" }}>
          <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
            <Text style={{ fontSize: 16, fontWeight: "700", color: theme.textPrimary }}>
              Search or Add Customer
            </Text>
            <TouchableOpacity onPress={onClose} style={{ paddingHorizontal: 10, paddingVertical: 4, backgroundColor: "#E2E8F0", borderRadius: 6 }}>
              <Text style={{ fontWeight: "700", color: "#1E293B" }}>Close</Text>
            </TouchableOpacity>
          </View>

          <ScrollView keyboardShouldPersistTaps="handled">
            <Text style={{ fontSize: 12, fontWeight: "700", color: "#475569", marginBottom: 6 }}>
              Search Existing Customers ({customers.length})
            </Text>
            <TextInput
              value={search}
              onChangeText={(txt) => {
                setSearch(txt);
                const t = txt.trim();
                if (/^\d{3,}$/.test(t) && !phone) setPhone(t);
                else if (t && !/^\d+$/.test(t) && !name) setName(t);
              }}
              placeholder="Search by customer name or phone..."
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 8, padding: 8, marginBottom: 8 }}
            />

            {filtered.length === 0 ? (
              <Text style={{ fontSize: 12, color: "#64748B", marginBottom: 12 }}>
                {customers.length === 0 ? "No customers yet. Add one below." : "No matching customers found."}
              </Text>
            ) : (
              <View style={{ marginBottom: 12 }}>
                {filtered.slice(0, 8).map((c) => {
                  const isSelected = c.customer_id === selectedCustomerId;
                  return (
                    <TouchableOpacity
                      key={c.customer_id}
                      onPress={() => {
                        onSelectCustomer(c.customer_id);
                        onClose();
                      }}
                      style={{
                        padding: 10,
                        borderRadius: 8,
                        marginBottom: 6,
                        backgroundColor: isSelected ? "#F0FDFA" : "#F8FAFC",
                        borderWidth: 1,
                        borderColor: isSelected ? theme.primary : "#E2E8F0",
                        flexDirection: "row",
                        justifyContent: "space-between",
                        alignItems: "center"
                      }}
                    >
                      <View style={{ flex: 1 }}>
                        <Text style={{ fontWeight: "700", color: "#0F172A" }}>{c.name}</Text>
                        <Text style={{ fontSize: 11, color: "#64748B" }}>
                          {c.phone} • Limit: {formatPaiseINR(c.credit_limit_paise)}
                        </Text>
                      </View>
                      <Text style={{ fontSize: 12, fontWeight: "700", color: c.current_balance_paise > 0 ? "#DC2626" : theme.primary }}>
                        Due: {formatPaiseINR(c.current_balance_paise)}
                      </Text>
                    </TouchableOpacity>
                  );
                })}
              </View>
            )}

            {onCreateCustomer && (
              <View style={{ borderTopWidth: 1, borderColor: "#E2E8F0", paddingTop: 12 }}>
                <Text style={{ fontSize: 13, fontWeight: "700", color: theme.textPrimary, marginBottom: 8 }}>
                  + Add New Customer
                </Text>
                {err ? <Text style={{ color: "#DC2626", fontSize: 12, marginBottom: 8 }}>{err}</Text> : null}

                <Text style={{ fontSize: 11, fontWeight: "600", color: "#475569", marginBottom: 2 }}>Customer Name *</Text>
                <TextInput
                  value={name}
                  onChangeText={setName}
                  placeholder="e.g. Rahul Sharma"
                  style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 8, padding: 8, marginBottom: 8 }}
                />

                <Text style={{ fontSize: 11, fontWeight: "600", color: "#475569", marginBottom: 2 }}>Phone *</Text>
                <TextInput
                  value={phone}
                  onChangeText={setPhone}
                  keyboardType="phone-pad"
                  placeholder="10-digit mobile number"
                  style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 8, padding: 8, marginBottom: 8 }}
                />

                <View style={{ flexDirection: "row", gap: 8, marginBottom: 8 }}>
                  <View style={{ flex: 1 }}>
                    <Text style={{ fontSize: 11, fontWeight: "600", color: "#475569", marginBottom: 2 }}>Credit Limit (INR)</Text>
                    <TextInput
                      value={creditLimitRs}
                      onChangeText={setCreditLimitRs}
                      keyboardType="numeric"
                      placeholder="5000"
                      style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 8, padding: 8 }}
                    />
                  </View>
                  <View style={{ width: 90 }}>
                    <Text style={{ fontSize: 11, fontWeight: "600", color: "#475569", marginBottom: 2 }}>State Code</Text>
                    <TextInput
                      value={stateCode}
                      onChangeText={setStateCode}
                      placeholder="27"
                      style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 8, padding: 8 }}
                    />
                  </View>
                </View>

                <Text style={{ fontSize: 11, fontWeight: "600", color: "#475569", marginBottom: 2 }}>GSTIN (optional)</Text>
                <TextInput
                  value={gstin}
                  onChangeText={setGstin}
                  placeholder="e.g. 27ABCDE1234F1Z5"
                  style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 8, padding: 8, marginBottom: 12 }}
                />

                <TouchableOpacity
                  disabled={busy}
                  onPress={() => void handleCreate()}
                  style={{ backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center" }}
                >
                  <Text style={{ color: "#FFF", fontWeight: "700" }}>
                    {busy ? "Creating..." : "Create & Select Customer"}
                  </Text>
                </TouchableOpacity>
              </View>
            )}
          </ScrollView>
        </View>
      </View>
    </Modal>
  );
}
