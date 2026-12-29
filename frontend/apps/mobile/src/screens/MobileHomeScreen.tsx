import React from "react";
import { ScrollView, Text, TouchableOpacity, View } from "react-native";
import { formatPaiseINR, type Branch, type TenantBranding, type WorkspaceMembership } from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";

export type MobileTab = "HOME" | "POS" | "ORDERS" | "SALES" | "KHATA" | "STOCK" | "REPORTS" | "ADMIN" | "CONFLICTS";

export interface MobileHomeProps {
  branding: TenantBranding;
  userRole?: string;
  canSeeProfit?: boolean;
  canViewReports?: boolean;
  canManageOrders?: boolean;
  canManageInventory?: boolean;
  canManageAdmin?: boolean;
  workspaces?: WorkspaceMembership[];
  activeTenantId?: string;
  branches?: Branch[];
  activeBranchId?: string;
  needsDailyBranchPick?: boolean;
  onSelectBranch?: (branch: Branch) => void;
  todayProfitPaise?: number;
  todaySalesPaise?: number;
  todayOrdersCount?: number;
  monthSalesPaise?: number;
  monthOrdersCount?: number;
  cachedItemsCount?: number;
  cachedCustomersCount?: number;
  pendingSyncCount?: number;
  conflictCount?: number;
  syncStatus?: string;
  onSyncNow?: () => void;
  onSwitchWorkspace?: (tenantId: string) => void;
  onSignOut?: () => void;
  onNavigate?: (tab: MobileTab) => void;
}

export function MobileHomeScreen({
  branding,
  userRole,
  canSeeProfit = true,
  canViewReports = false,
  canManageOrders = false,
  canManageInventory = false,
  canManageAdmin = false,
  workspaces = [],
  activeTenantId,
  branches = [],
  activeBranchId = "default",
  needsDailyBranchPick = false,
  onSelectBranch,
  todayProfitPaise = 0,
  todaySalesPaise = 0,
  todayOrdersCount = 0,
  monthSalesPaise = 0,
  monthOrdersCount = 0,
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
  const isCashier = userRole === "CASHIER";
  const activeBranch = branches.find((b) => b.branch_id === activeBranchId);

  return (
    <ScrollView style={{ flex: 1, backgroundColor: theme.surface, padding: 16 }}>
      <View style={{ backgroundColor: theme.secondary, padding: 16, borderRadius: 12, marginBottom: 16 }}>
        <Text style={{ color: "#FFFFFF", fontSize: 20, fontWeight: "700" }}>{branding.companyName}</Text>
        <Text style={{ color: "#CBD5E1", fontSize: 12 }}>
          Workspace: {branding.tenantCode} {userRole ? `• ${userRole}` : ""}
          {activeBranch ? ` • ${activeBranch.name}` : ""}
        </Text>
      </View>

      {isCashier && needsDailyBranchPick && branches.length > 0 && onSelectBranch && (
        <View style={{ backgroundColor: "#FEF3C7", borderWidth: 1, borderColor: "#F59E0B", padding: 14, borderRadius: 12, marginBottom: 14 }}>
          <Text style={{ color: "#92400E", fontSize: 14, fontWeight: "700", marginBottom: 4 }}>
            Select Today&apos;s Counter Branch
          </Text>
          <Text style={{ color: "#78350F", fontSize: 12, marginBottom: 8 }}>
            Your cashier counter selection stays active for max 1 day (until midnight).
          </Text>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
            {branches.map((br) => (
              <TouchableOpacity
                key={br.branch_id}
                onPress={() => onSelectBranch(br)}
                style={{ paddingHorizontal: 12, paddingVertical: 8, borderRadius: 8, backgroundColor: theme.primary }}
              >
                <Text style={{ color: "#FFF", fontSize: 12, fontWeight: "700" }}>
                  {br.name} ({br.state_code})
                </Text>
              </TouchableOpacity>
            ))}
          </View>
        </View>
      )}

      {!isCashier && branches.length > 1 && onSelectBranch && (
        <View style={{ backgroundColor: "#FFFFFF", padding: 14, borderRadius: 12, marginBottom: 14 }}>
          <Text style={{ color: theme.textPrimary, fontSize: 13, fontWeight: "700", marginBottom: 8 }}>Active Branch</Text>
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 6 }}>
            {branches.map((br) => {
              const active = br.branch_id === activeBranchId;
              return (
                <TouchableOpacity
                  key={br.branch_id}
                  onPress={() => !active && onSelectBranch(br)}
                  style={{
                    paddingHorizontal: 10,
                    paddingVertical: 6,
                    borderRadius: 6,
                    backgroundColor: active ? theme.primary : "#E2E8F0"
                  }}
                >
                  <Text style={{ color: active ? "#FFF" : "#1E293B", fontSize: 12, fontWeight: "600" }}>
                    {br.name} ({br.state_code})
                  </Text>
                </TouchableOpacity>
              );
            })}
          </View>
        </View>
      )}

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

      {canSeeProfit ? (
        <View style={{ flexDirection: "row", gap: 10, marginBottom: 14 }}>
          <TouchableOpacity
            onPress={() => onNavigate?.("REPORTS")}
            style={{ flex: 1, backgroundColor: "#FFFFFF", padding: 14, borderRadius: 12 }}
          >
            <Text style={{ color: "#64748B", fontSize: 12, fontWeight: "600" }}>Today&apos;s Net Profit</Text>
            <Text style={{ color: theme.primary, fontSize: 20, fontWeight: "700", marginTop: 4 }}>{formatPaiseINR(todayProfitPaise)}</Text>
            <Text style={{ color: theme.primary, fontSize: 11, marginTop: 2 }}>Tap for GST &amp; EOD →</Text>
          </TouchableOpacity>
          <TouchableOpacity
            onPress={() => onNavigate?.("SALES")}
            style={{ flex: 1, backgroundColor: "#FFFFFF", padding: 14, borderRadius: 12 }}
          >
            <Text style={{ color: "#64748B", fontSize: 12, fontWeight: "600" }}>Today&apos;s Sales</Text>
            <Text style={{ color: theme.secondary, fontSize: 20, fontWeight: "700", marginTop: 4 }}>{formatPaiseINR(todaySalesPaise)}</Text>
            <Text style={{ color: "#15803D", fontSize: 11, marginTop: 2 }}>{todayOrdersCount} invoice(s) today</Text>
          </TouchableOpacity>
        </View>
      ) : (
        <View style={{ flexDirection: "row", gap: 10, marginBottom: 14 }}>
          <TouchableOpacity
            onPress={() => onNavigate?.("SALES")}
            style={{ flex: 1, backgroundColor: "#FFFFFF", padding: 14, borderRadius: 12 }}
          >
            <Text style={{ color: "#64748B", fontSize: 12, fontWeight: "600" }}>My Today&apos;s Sales</Text>
            <Text style={{ color: theme.primary, fontSize: 20, fontWeight: "700", marginTop: 4 }}>
              {formatPaiseINR(todaySalesPaise)}
            </Text>
            <Text style={{ color: "#15803D", fontSize: 11, marginTop: 2 }}>{todayOrdersCount} order(s) today</Text>
          </TouchableOpacity>
          <TouchableOpacity
            onPress={() => onNavigate?.("SALES")}
            style={{ flex: 1, backgroundColor: "#FFFFFF", padding: 14, borderRadius: 12 }}
          >
            <Text style={{ color: "#64748B", fontSize: 12, fontWeight: "600" }}>This Month&apos;s Sales</Text>
            <Text style={{ color: theme.secondary, fontSize: 20, fontWeight: "700", marginTop: 4 }}>
              {formatPaiseINR(monthSalesPaise)}
            </Text>
            <Text style={{ color: "#64748B", fontSize: 11, marginTop: 2 }}>{monthOrdersCount} order(s) month</Text>
          </TouchableOpacity>
        </View>
      )}

      <View style={{ backgroundColor: "#FFFFFF", padding: 16, borderRadius: 12, marginBottom: 14 }}>
        <Text style={{ color: theme.textPrimary, fontSize: 14, fontWeight: "600" }}>
          Store Catalog: {cachedItemsCount} Item(s) • {cachedCustomersCount} Customer(s)
        </Text>
        {(pendingSyncCount > 0 || conflictCount > 0) && (
          <Text style={{ color: "#B45309", fontSize: 12, marginTop: 4, fontWeight: "600" }}>
            {pendingSyncCount > 0 ? `${pendingSyncCount} offline bill(s) waiting to sync` : ""}
            {pendingSyncCount > 0 && conflictCount > 0 ? " • " : ""}
            {conflictCount > 0 ? `${conflictCount} conflict(s) need review` : ""}
          </Text>
        )}
        {syncStatus ? <Text style={{ color: theme.primary, fontSize: 12, marginTop: 6 }}>{syncStatus}</Text> : null}
        {onSyncNow && (
          <TouchableOpacity
            onPress={onSyncNow}
            style={{ marginTop: 10, backgroundColor: theme.primary, padding: 10, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFFFFF", fontWeight: "700" }}>Refresh Catalog &amp; Sync</Text>
          </TouchableOpacity>
        )}
      </View>

      {onNavigate && (
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8, paddingBottom: 24 }}>
          <TouchableOpacity
            onPress={() => onNavigate("POS")}
            style={{ minWidth: "47%", flex: 1, backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Quick POS</Text>
          </TouchableOpacity>
          <TouchableOpacity
            onPress={() => onNavigate("KHATA")}
            style={{ minWidth: "47%", flex: 1, backgroundColor: theme.secondary, padding: 12, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Khatabook</Text>
          </TouchableOpacity>
          {canManageOrders && (
            <>
              <TouchableOpacity
                onPress={() => onNavigate("ORDERS")}
                style={{ minWidth: "47%", flex: 1, backgroundColor: "#1D4ED8", padding: 12, borderRadius: 8, alignItems: "center" }}
              >
                <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Online Orders</Text>
              </TouchableOpacity>
              <TouchableOpacity
                onPress={() => onNavigate("SALES")}
                style={{ minWidth: "47%", flex: 1, backgroundColor: "#0F766E", padding: 12, borderRadius: 8, alignItems: "center" }}
              >
                <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Sales &amp; Shifts</Text>
              </TouchableOpacity>
            </>
          )}
          {canManageInventory && (
            <TouchableOpacity
              onPress={() => onNavigate("STOCK")}
              style={{ minWidth: "47%", flex: 1, backgroundColor: "#0369A1", padding: 12, borderRadius: 8, alignItems: "center" }}
            >
              <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Inventory / Stock</Text>
            </TouchableOpacity>
          )}
          {canViewReports && (
            <TouchableOpacity
              onPress={() => onNavigate("REPORTS")}
              style={{ minWidth: "47%", flex: 1, backgroundColor: "#047857", padding: 12, borderRadius: 8, alignItems: "center" }}
            >
              <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Reports, GST &amp; EOD</Text>
            </TouchableOpacity>
          )}
          {canManageAdmin && (
            <TouchableOpacity
              onPress={() => onNavigate("ADMIN")}
              style={{ minWidth: "100%", flex: 1, backgroundColor: "#475569", padding: 12, borderRadius: 8, alignItems: "center" }}
            >
              <Text style={{ color: "#FFFFFF", fontWeight: "600" }}>Admin: Add Staff, Branches &amp; EOD</Text>
            </TouchableOpacity>
          )}
        </View>
      )}
    </ScrollView>
  );
}
