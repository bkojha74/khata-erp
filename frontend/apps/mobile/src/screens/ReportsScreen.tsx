import React, { useCallback, useEffect, useState } from "react";
import { Alert, ScrollView, Share, Text, TextInput, TouchableOpacity, View } from "react-native";
import {
  formatPaiseINR,
  generateIdempotencyKey,
  type DailyEODSnapshot,
  type Expense,
  type GSTRSummary,
  type MonthlyGSTReport,
  type ProfitBreakdownReport,
  type TenantBranding
} from "@khata/shared-types";
import type { ErpApiClient } from "@khata/api-client";
import { buildThemeTokens } from "@khata/theme-tokens";

function getLocalDateStr(d = new Date()): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function shiftDate(dateStr: string, deltaDays: number): string {
  const [y, m, d] = dateStr.split("-").map(Number);
  const dt = new Date(y, (m || 1) - 1, (d || 1) + deltaDays);
  return getLocalDateStr(dt);
}

const EXPENSE_CATS = ["UTILITIES", "TRANSPORT", "WAGES", "RENT", "PACKAGING", "MISC"] as const;
const EXPENSE_MODES: ("CASH_DRAWER" | "PETTY_CASH" | "BANK_UPI")[] = ["CASH_DRAWER", "PETTY_CASH", "BANK_UPI"];

export function ReportsScreen({
  api,
  branding,
  canCloseEod = false,
  canCreateExpense = true,
  onChanged
}: {
  api: ErpApiClient;
  branding: TenantBranding;
  canCloseEod?: boolean;
  canCreateExpense?: boolean;
  onChanged?: () => void;
}) {
  const theme = buildThemeTokens(branding);
  const [date, setDate] = useState(() => getLocalDateStr());
  const [month, setMonth] = useState(() => getLocalDateStr().slice(0, 7));
  const [profit, setProfit] = useState<ProfitBreakdownReport | null>(null);
  const [gstr, setGstr] = useState<GSTRSummary | null>(null);
  const [monthlyGst, setMonthlyGst] = useState<MonthlyGSTReport | null>(null);
  const [eod, setEod] = useState<DailyEODSnapshot | null>(null);
  const [expenses, setExpenses] = useState<Expense[]>([]);
  const [damageRs, setDamageRs] = useState("0");

  const [cat, setCat] = useState("UTILITIES");
  const [desc, setDesc] = useState("");
  const [amountRs, setAmountRs] = useState("");
  const [mode, setMode] = useState<"CASH_DRAWER" | "PETTY_CASH" | "BANK_UPI">("CASH_DRAWER");
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");

  const load = useCallback(async () => {
    setBusy(true);
    try {
      const [pRes, gRes, mgRes, eodRes, expRes] = await Promise.allSettled([
        api.getProfitBreakdown(date),
        api.getGstrSummary(date),
        api.getMonthlyGstReport(month),
        api.getEodSnapshot(date),
        api.listExpenses({ business_date: date, limit: 50 })
      ]);
      if (pRes.status === "fulfilled") setProfit(pRes.value);
      if (gRes.status === "fulfilled") setGstr(gRes.value);
      if (mgRes.status === "fulfilled") setMonthlyGst(mgRes.value);
      if (eodRes.status === "fulfilled") setEod(eodRes.value);
      else setEod(null);
      if (expRes.status === "fulfilled") setExpenses(expRes.value.expenses || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to load reports");
    } finally {
      setBusy(false);
    }
  }, [api, date, month]);

  useEffect(() => {
    void load();
  }, [load]);

  async function executeSealEod() {
    setBusy(true);
    setMsg("");
    try {
      await api.closeDayEod(
        {
          business_date: date,
          damage_write_off_paise: Math.round(Math.max(0, Number(damageRs || 0)) * 100),
          inventory_snapshot: []
        },
        generateIdempotencyKey("meod")
      );
      setMsg(`Sealed Day EOD for ${date}.`);
      await load();
      onChanged?.();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "EOD close failed");
    } finally {
      setBusy(false);
    }
  }

  function confirmSealEod() {
    Alert.alert("Seal Daily EOD", `Lock daily sales, cash drawer variance & inventory snapshot for ${date}?`, [
      { text: "Cancel", style: "cancel" },
      { text: "Seal EOD", onPress: () => void executeSealEod() }
    ]);
  }

  async function handleAddExpense() {
    const val = Number(amountRs);
    if (!desc.trim() || !Number.isFinite(val) || val <= 0) {
      setMsg("Enter expense description and positive amount.");
      return;
    }
    setBusy(true);
    setMsg("");
    try {
      await api.recordExpense(
        {
          business_date: date,
          category: cat.trim() || "MISC",
          description: desc.trim(),
          amount_paise: Math.round(val * 100),
          payment_mode: mode
        },
        generateIdempotencyKey("mexp")
      );
      setDesc("");
      setAmountRs("");
      setMsg(`Recorded ${formatPaiseINR(Math.round(val * 100))} (${mode}) expense.`);
      await load();
      onChanged?.();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to record expense");
    } finally {
      setBusy(false);
    }
  }

  async function shareSummary() {
    const lines = [
      `${branding.companyName} — Daily & GST Report (${date})`,
      `Net Taxable Sales: ${formatPaiseINR(profit?.summary.net_taxable_revenue_paise ?? 0)}`,
      `Gross Profit: ${formatPaiseINR(profit?.summary.gross_profit_paise ?? 0)} | Net Profit: ${formatPaiseINR(profit?.summary.net_profit_paise ?? 0)}`,
      `Cash Collected: ${formatPaiseINR(profit?.cash_collected_paise ?? 0)} | OpEx: ${formatPaiseINR(profit?.summary.operating_expense_paise ?? 0)}`,
      `EOD Status: ${eod ? `SEALED (${eod.snapshot_id})` : "OPEN"}`,
      monthlyGst
        ? `Monthly GST (${monthlyGst.month}): Output ${formatPaiseINR(monthlyGst.output_tax.total_tax_paise)} - ITC ${formatPaiseINR(monthlyGst.input_tax_credit.total_tax_paise)} = Net Payable ${formatPaiseINR(monthlyGst.total_net_payable_paise)} (${monthlyGst.status})`
        : "",
      gstr
        ? `Daily GST (${date}): ${gstr.b2b_count + gstr.b2c_count} inv | Taxable ${formatPaiseINR(gstr.total_taxable_paise)}`
        : ""
    ].filter(Boolean);
    await Share.share({ message: lines.join("\n") });
  }

  return (
    <ScrollView keyboardShouldPersistTaps="handled" style={{ flex: 1, backgroundColor: theme.surface, padding: 14 }}>
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
        <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>Reports, GST &amp; EOD</Text>
        <View style={{ flexDirection: "row", gap: 6 }}>
          <TouchableOpacity onPress={() => void shareSummary()} style={{ backgroundColor: theme.primary, paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}>
            <Text style={{ color: "#FFF", fontWeight: "700", fontSize: 12 }}>Share Report</Text>
          </TouchableOpacity>
          <TouchableOpacity onPress={() => void load()} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}>
            <Text style={{ color: "#1E293B", fontWeight: "700", fontSize: 12 }}>Refresh</Text>
          </TouchableOpacity>
        </View>
      </View>

      {/* 1-Tap Date Stepper */}
      <View style={{ flexDirection: "row", gap: 6, alignItems: "center", marginBottom: 10 }}>
        <TouchableOpacity onPress={() => setDate((d) => shiftDate(d, -1))} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 7, borderRadius: 6 }}>
          <Text style={{ fontWeight: "700", fontSize: 12 }}>‹ Prev</Text>
        </TouchableOpacity>
        <TextInput
          value={date}
          onChangeText={(v) => {
            setDate(v);
            if (/^\d{4}-\d{2}/.test(v)) setMonth(v.slice(0, 7));
          }}
          placeholder="YYYY-MM-DD"
          style={{ flex: 1, backgroundColor: "#FFF", borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 7, textAlign: "center", fontWeight: "700" }}
        />
        <TouchableOpacity onPress={() => { const t = getLocalDateStr(); setDate(t); setMonth(t.slice(0, 7)); }} style={{ backgroundColor: "#F0FDFA", paddingHorizontal: 10, paddingVertical: 7, borderRadius: 6, borderWidth: 1, borderColor: theme.primary }}>
          <Text style={{ fontWeight: "700", fontSize: 12, color: theme.primary }}>Today</Text>
        </TouchableOpacity>
        <TouchableOpacity onPress={() => setDate((d) => shiftDate(d, 1))} style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 7, borderRadius: 6 }}>
          <Text style={{ fontWeight: "700", fontSize: 12 }}>Next ›</Text>
        </TouchableOpacity>
      </View>

      {msg ? (
        <View style={{ backgroundColor: "#F0FDF4", borderWidth: 1, borderColor: "#BBF7D0", padding: 10, borderRadius: 8, marginBottom: 10 }}>
          <Text style={{ color: "#166534", fontSize: 12, fontWeight: "600" }}>{msg}</Text>
        </View>
      ) : null}

      {/* Daily Profit & Cash Split */}
      <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, marginBottom: 12, borderWidth: 1, borderColor: "#E2E8F0", gap: 6 }}>
        <Text style={{ fontWeight: "700", fontSize: 14, color: theme.textPrimary }}>Daily Profit &amp; Cash ({date})</Text>
        <View style={{ flexDirection: "row", gap: 8 }}>
          <View style={{ flex: 1, backgroundColor: "#F8FAFC", padding: 8, borderRadius: 8 }}>
            <Text style={{ fontSize: 11, color: "#64748B" }}>Net Revenue</Text>
            <Text style={{ fontSize: 15, fontWeight: "800", color: "#0F172A" }}>
              {formatPaiseINR(profit?.summary.net_taxable_revenue_paise ?? 0)}
            </Text>
          </View>
          <View style={{ flex: 1, backgroundColor: "#F0FDFA", padding: 8, borderRadius: 8 }}>
            <Text style={{ fontSize: 11, color: "#64748B" }}>Net Profit</Text>
            <Text style={{ fontSize: 15, fontWeight: "800", color: theme.primary }}>
              {formatPaiseINR(profit?.summary.net_profit_paise ?? 0)}
            </Text>
          </View>
        </View>
        <Text style={{ fontSize: 12, color: "#475569" }}>
          Gross Profit: {formatPaiseINR(profit?.summary.gross_profit_paise ?? 0)} • COGS: {formatPaiseINR(profit?.summary.cogs_paise ?? 0)} • OpEx:{" "}
          {formatPaiseINR(profit?.summary.operating_expense_paise ?? 0)}
        </Text>
        <Text style={{ fontSize: 12, color: "#475569" }}>
          Cash/UPI Collected: {formatPaiseINR(profit?.cash_collected_paise ?? 0)} • Credit Issued: {formatPaiseINR(profit?.credit_issued_paise ?? 0)}
        </Text>
      </View>

      {/* EOD Status & 1-Tap Seal */}
      <View style={{ backgroundColor: eod ? "#F0FDFA" : "#FFF", padding: 12, borderRadius: 10, marginBottom: 12, borderWidth: 1, borderColor: eod ? "#14B8A6" : "#E2E8F0", gap: 6 }}>
        <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
          <Text style={{ fontWeight: "700", fontSize: 14, color: theme.textPrimary }}>End-of-Day (EOD) Close</Text>
          <Text style={{ fontSize: 11, fontWeight: "800", color: eod ? "#15803D" : "#B45309" }}>{eod ? "SEALED" : "OPEN"}</Text>
        </View>
        {eod ? (
          <>
            <Text style={{ fontSize: 12, color: "#0F172A" }}>
              Invoices: {eod.sales_summary.invoice_count} • Net Sales: {formatPaiseINR(eod.sales_summary.net_sales_paise)}
            </Text>
            <Text style={{ fontSize: 12, color: "#475569" }}>
              Cash {formatPaiseINR(eod.sales_summary.cash_paise)} • Digital {formatPaiseINR(eod.sales_summary.digital_paise)} • Khata{" "}
              {formatPaiseINR(eod.sales_summary.credit_to_khata_paise)}
            </Text>
          </>
        ) : canCloseEod ? (
          <View style={{ flexDirection: "row", gap: 8, alignItems: "center" }}>
            <TextInput
              value={damageRs}
              onChangeText={setDamageRs}
              keyboardType="numeric"
              placeholder="Damage Rs (0)"
              style={{ width: 110, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8, backgroundColor: "#FFF" }}
            />
            <TouchableOpacity
              disabled={busy}
              onPress={confirmSealEod}
              style={{ flex: 1, backgroundColor: theme.primary, padding: 10, borderRadius: 8, alignItems: "center" }}
            >
              <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Sealing..." : `Seal EOD (${date})`}</Text>
            </TouchableOpacity>
          </View>
        ) : (
          <Text style={{ fontSize: 12, color: "#64748B" }}>EOD snapshot for {date} has not been sealed yet.</Text>
        )}
      </View>

      {/* Monthly GST Liability & ITC (GSTR-3B) */}
      <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, marginBottom: 12, borderWidth: 1, borderColor: "#E2E8F0", gap: 6 }}>
        <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center" }}>
          <Text style={{ fontWeight: "700", fontSize: 14, color: theme.textPrimary }}>Monthly GST (GSTR-3B • {month})</Text>
          {monthlyGst && (
            <Text style={{ fontSize: 11, fontWeight: "800", color: monthlyGst.status === "TAX_DUE" ? "#B91C1C" : "#15803D" }}>
              {monthlyGst.status.replace(/_/g, " ")}
            </Text>
          )}
        </View>
        {monthlyGst ? (
          <>
            <Text style={{ fontSize: 12, color: "#475569" }}>
              Output GST ({monthlyGst.invoice_count} inv): {formatPaiseINR(monthlyGst.output_tax.total_tax_paise)} • Eligible ITC ({monthlyGst.purchase_bill_count} bills):{" "}
              {formatPaiseINR(monthlyGst.input_tax_credit.total_tax_paise)}
            </Text>
            <Text style={{ fontSize: 16, fontWeight: "800", color: monthlyGst.total_net_payable_paise > 0 ? "#B91C1C" : "#15803D" }}>
              Net GST Payable: {formatPaiseINR(monthlyGst.total_net_payable_paise)}
            </Text>
          </>
        ) : (
          <Text style={{ fontSize: 12, color: "#64748B" }}>Loading monthly GST calculation...</Text>
        )}
        {gstr && (
          <Text style={{ fontSize: 11, color: "#64748B" }}>
            Daily GSTR-1 ({date}): {gstr.b2b_count + gstr.b2c_count} invoice(s), Taxable {formatPaiseINR(gstr.total_taxable_paise)}, Tax{" "}
            {formatPaiseINR(gstr.total_tax_paise)}
          </Text>
        )}
      </View>

      {/* Operating Expenses (Quick Entry + Today List) */}
      <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, marginBottom: 24, borderWidth: 1, borderColor: "#E2E8F0", gap: 8 }}>
        <Text style={{ fontWeight: "700", fontSize: 14, color: theme.textPrimary }}>Operating Expenses ({expenses.length})</Text>
        {canCreateExpense && (
          <>
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
              {EXPENSE_CATS.map((c) => (
                <TouchableOpacity
                  key={c}
                  onPress={() => setCat(c)}
                  style={{ paddingHorizontal: 9, paddingVertical: 5, borderRadius: 6, backgroundColor: cat === c ? theme.primary : "#E2E8F0" }}
                >
                  <Text style={{ fontSize: 11, fontWeight: "700", color: cat === c ? "#FFF" : "#1E293B" }}>{c}</Text>
                </TouchableOpacity>
              ))}
            </View>
            <View style={{ flexDirection: "row", gap: 6 }}>
              {EXPENSE_MODES.map((m) => (
                <TouchableOpacity
                  key={m}
                  onPress={() => setMode(m)}
                  style={{ flex: 1, paddingVertical: 6, borderRadius: 6, alignItems: "center", backgroundColor: mode === m ? theme.secondary : "#F1F5F9" }}
                >
                  <Text style={{ fontSize: 11, fontWeight: "700", color: mode === m ? "#FFF" : "#334155" }}>{m.replace(/_/g, " ")}</Text>
                </TouchableOpacity>
              ))}
            </View>
            <View style={{ flexDirection: "row", gap: 8 }}>
              <TextInput
                value={desc}
                onChangeText={setDesc}
                placeholder="Description *"
                style={{ flex: 2, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
              <TextInput
                value={amountRs}
                onChangeText={setAmountRs}
                keyboardType="numeric"
                placeholder="Amount Rs *"
                style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
            </View>
            <TouchableOpacity
              disabled={busy}
              onPress={() => void handleAddExpense()}
              style={{ backgroundColor: theme.primary, padding: 10, borderRadius: 8, alignItems: "center" }}
            >
              <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Saving..." : "Record Expense"}</Text>
            </TouchableOpacity>
          </>
        )}

        {expenses.map((ex) => (
          <View key={ex.expense_id} style={{ flexDirection: "row", justifyContent: "space-between", paddingVertical: 6, borderTopWidth: 1, borderTopColor: "#F1F5F9" }}>
            <Text style={{ fontSize: 12, color: "#0F172A", flex: 1 }}>
              {ex.category}: {ex.description} ({ex.payment_mode})
            </Text>
            <Text style={{ fontSize: 12, fontWeight: "700", color: "#B91C1C" }}>{formatPaiseINR(ex.amount_paise)}</Text>
          </View>
        ))}
      </View>
    </ScrollView>
  );
}
