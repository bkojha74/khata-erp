import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ActivityIndicator, Alert, ScrollView, Text, TextInput, TouchableOpacity, View } from "react-native";
import { ErpApiClient } from "@khata/api-client";
import {
  generateIdempotencyKey,
  type AuthSession,
  type Branch,
  type RoleDefinition,
  type Tenant,
  type TenantBranding,
  type UserMember
} from "@khata/shared-types";
import { buildThemeTokens } from "@khata/theme-tokens";
import { MobileImagePickerField } from "../components/MobileImagePickerField";

export function MobileAdminScreen({
  api,
  session,
  branding,
  branches: initialBranches,
  onRefreshWorkspace
}: {
  api: ErpApiClient;
  session: AuthSession;
  branding: TenantBranding;
  branches: Branch[];
  onRefreshWorkspace?: () => Promise<void>;
}) {
  const theme = buildThemeTokens(branding);
  const [section, setSection] = useState<"TEAM" | "BRANCHES" | "BRANDING" | "EOD">("TEAM");
  const [tenant, setTenant] = useState<Tenant | null>(null);
  const [members, setMembers] = useState<UserMember[]>([]);
  const [roles, setRoles] = useState<RoleDefinition[]>([]);
  const [branches, setBranches] = useState<Branch[]>(initialBranches);

  // Add/assign staff form
  const [staffEmail, setStaffEmail] = useState("");
  const [staffPhone, setStaffPhone] = useState("");
  const [staffPassword, setStaffPassword] = useState("");
  const [staffRole, setStaffRole] = useState("CASHIER");
  const [staffBranchId, setStaffBranchId] = useState("*");

  // Branding state
  const [companyName, setCompanyName] = useState(branding.companyName);
  const [shopImageUrl, setShopImageUrl] = useState(branding.shopImageUrl || "");
  const [logoLightUrl, setLogoLightUrl] = useState(branding.logoLightUrl || "");
  const [invoiceFooter, setInvoiceFooter] = useState(branding.invoiceFooter || "");

  // Add branch form
  const [branchName, setBranchName] = useState("");
  const [branchState, setBranchState] = useState("27");
  const [branchMgrId, setBranchMgrId] = useState("");

  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState("");

  const isPlatformOwner = Boolean(
    session.is_platform_manager || session.role_name === "SOFTWARE_MANAGER" || session.role_name === "PLATFORM_MANAGER"
  );

  const load = useCallback(async () => {
    try {
      const [tRes, mRes, rRes, bRes] = await Promise.allSettled([
        api.getTenant(),
        api.listMembers(),
        api.listRoles(),
        api.listBranches()
      ]);
      if (tRes.status === "fulfilled") {
        setTenant(tRes.value);
        if (tRes.value.tax_profile?.state_code) setBranchState(tRes.value.tax_profile.state_code);
        setCompanyName(tRes.value.company_name || branding.companyName);
        if (tRes.value.branding?.shop_image_url !== undefined) setShopImageUrl(tRes.value.branding.shop_image_url || "");
        if (tRes.value.branding?.logo_light_url !== undefined) setLogoLightUrl(tRes.value.branding.logo_light_url || "");
        if (tRes.value.branding?.invoice_footer !== undefined) setInvoiceFooter(tRes.value.branding.invoice_footer || "");
      }
      if (mRes.status === "fulfilled") setMembers(mRes.value.members || []);
      if (rRes.status === "fulfilled") setRoles(rRes.value.roles || []);
      if (bRes.status === "fulfilled") setBranches(bRes.value.branches || []);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to load admin data");
    }
  }, [api]);

  useEffect(() => {
    void load();
  }, [load]);

  const assignableRoles = useMemo(
    () =>
      Array.from(
        new Set([
          ...(isPlatformOwner ? ["TENANT_ADMIN"] : []),
          "CASHIER",
          "INVENTORY_MANAGER",
          "ACCOUNTANT",
          ...roles.map((r) => r.name).filter((rn) => rn !== "TENANT_ADMIN")
        ])
      ),
    [roles, isPlatformOwner]
  );

  async function handleAddStaff() {
    if (!staffEmail.trim()) {
      setMsg("Staff email is required.");
      return;
    }
    setBusy(true);
    setMsg("");
    try {
      const saved = await api.inviteMember(
        {
          email: staffEmail.trim(),
          phone: staffPhone.trim() || undefined,
          password: staffPassword || undefined,
          role_name: staffRole,
          branch_ids: [staffBranchId || "*"]
        },
        generateIdempotencyKey("mmem")
      );
      setStaffEmail("");
      setStaffPhone("");
      setStaffPassword("");
      setStaffBranchId("*");
      setMsg(`Assigned ${saved.email || saved.user_id} as ${saved.role_name}.`);
      void load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to add staff user");
    } finally {
      setBusy(false);
    }
  }

  async function handleToggleMemberStatus(m: UserMember) {
    setBusy(true);
    setMsg("");
    try {
      const next = m.status === "ACTIVE" ? "SUSPENDED" : "ACTIVE";
      await api.setMemberStatus(m.user_id, next, generateIdempotencyKey("mmst"));
      setMsg(`${m.email || m.user_id} marked ${next}.`);
      void load();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to update member status");
    } finally {
      setBusy(false);
    }
  }

  async function handleCreateBranch() {
    if (!branchName.trim()) {
      setMsg("Branch name is required.");
      return;
    }
    setBusy(true);
    setMsg("");
    try {
      const mgr = members.find((m) => m.user_id === branchMgrId);
      const created = await api.createBranch(
        {
          name: branchName.trim(),
          state_code: branchState.trim() || "27",
          manager_user_id: mgr?.user_id,
          manager_name: mgr?.email || mgr?.phone,
          manager_email: mgr?.email
        },
        generateIdempotencyKey("mbr")
      );
      setBranchName("");
      setBranchMgrId("");
      setMsg(`Created branch "${created.name}" (${created.state_code}).`);
      await load();
      await onRefreshWorkspace?.();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to create branch");
    } finally {
      setBusy(false);
    }
  }

  async function handleSaveBranding() {
    setBusy(true);
    setMsg("");
    try {
      await api.updateBranding(
        {
          ...(tenant?.branding || {}),
          company_name: companyName.trim() || branding.companyName,
          shop_image_url: shopImageUrl.trim(),
          logo_light_url: logoLightUrl.trim(),
          invoice_footer: invoiceFooter.trim()
        },
        generateIdempotencyKey("mbrd")
      );
      setMsg("Saved shop branding & images.");
      await onRefreshWorkspace?.();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to save branding");
    } finally {
      setBusy(false);
    }
  }

  async function handleSealEod() {
    const today = new Date().toISOString().slice(0, 10);
    setBusy(true);
    setMsg("");
    try {
      await api.closeDayEod({ business_date: today, damage_write_off_paise: 0 }, generateIdempotencyKey("meod"));
      setMsg(`Sealed Daily EOD for ${today}.`);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to seal EOD");
    } finally {
      setBusy(false);
    }
  }

  const maxBranches = tenant?.plan?.max_branches ?? tenant?.quota?.max_branches ?? 0;
  const maxUsers = tenant?.plan?.max_users ?? tenant?.quota?.max_users ?? 0;

  return (
    <ScrollView keyboardShouldPersistTaps="handled" style={{ flex: 1, backgroundColor: theme.surface, padding: 14 }}>
      {busy && (
        <View style={{ flexDirection: "row", alignItems: "center", gap: 8, marginBottom: 8 }}>
          <ActivityIndicator size="small" color={theme.primary} />
          <Text style={{ fontSize: 12, color: theme.primary, fontWeight: "600" }}>Syncing changes...</Text>
        </View>
      )}
      <View style={{ flexDirection: "row", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
        <View>
          <Text style={{ fontSize: 18, fontWeight: "700", color: theme.textPrimary }}>Store Admin</Text>
          <Text style={{ fontSize: 12, color: "#64748B" }}>
            {tenant?.plan?.tier || "STANDARD"} Plan • {branches.length}/{maxBranches || "∞"} Branches • {members.length}/
            {maxUsers || "∞"} Staff
          </Text>
        </View>
        <TouchableOpacity
          onPress={() => void load()}
          style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 6, borderRadius: 6 }}
        >
          <Text style={{ fontWeight: "700", fontSize: 12, color: "#1E293B" }}>Refresh</Text>
        </TouchableOpacity>
      </View>

      <View style={{ flexDirection: "row", gap: 6, marginBottom: 12 }}>
        {(["TEAM", "BRANCHES", "BRANDING", "EOD"] as const).map((s) => (
          <TouchableOpacity
            key={s}
            onPress={() => setSection(s)}
            style={{
              flex: 1,
              paddingVertical: 9,
              borderRadius: 8,
              alignItems: "center",
              backgroundColor: section === s ? theme.primary : "#E2E8F0"
            }}
          >
            <Text style={{ color: section === s ? "#FFF" : "#1E293B", fontWeight: "700", fontSize: 11 }}>
              {s === "TEAM"
                ? `Staff (${members.length})`
                : s === "BRANCHES"
                  ? `Branches (${branches.length})`
                  : s === "BRANDING"
                    ? "Branding"
                    : "EOD"}
            </Text>
          </TouchableOpacity>
        ))}
      </View>

      {msg ? (
        <View style={{ backgroundColor: "#F0FDF4", borderWidth: 1, borderColor: "#BBF7D0", padding: 10, borderRadius: 8, marginBottom: 12 }}>
          <Text style={{ color: "#166534", fontSize: 12, fontWeight: "600" }}>{msg}</Text>
        </View>
      ) : null}

      {section === "TEAM" && (
        <View style={{ gap: 12, paddingBottom: 24 }}>
          <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, gap: 8, borderWidth: 1, borderColor: "#E2E8F0" }}>
            <Text style={{ fontWeight: "700", fontSize: 14 }}>Add / Assign Staff User</Text>
            <TextInput
              value={staffEmail}
              onChangeText={setStaffEmail}
              autoCapitalize="none"
              placeholder="Staff Email *"
              style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
            />
            <View style={{ flexDirection: "row", gap: 8 }}>
              <TextInput
                value={staffPhone}
                onChangeText={setStaffPhone}
                keyboardType="phone-pad"
                placeholder="Phone (optional)"
                style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
              <TextInput
                value={staffPassword}
                onChangeText={setStaffPassword}
                secureTextEntry
                placeholder="Password (8+ if new)"
                style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
            </View>
            <Text style={{ fontSize: 11, fontWeight: "700", color: "#64748B" }}>Select Role</Text>
            <ScrollView horizontal showsHorizontalScrollIndicator={false}>
              {assignableRoles.map((rn) => (
                <TouchableOpacity
                  key={rn}
                  onPress={() => setStaffRole(rn)}
                  style={{
                    paddingHorizontal: 10,
                    paddingVertical: 6,
                    borderRadius: 6,
                    marginRight: 6,
                    backgroundColor: staffRole === rn ? theme.primary : "#E2E8F0"
                  }}
                >
                  <Text style={{ color: staffRole === rn ? "#FFF" : "#1E293B", fontSize: 12, fontWeight: "600" }}>{rn}</Text>
                </TouchableOpacity>
              ))}
            </ScrollView>
            <Text style={{ fontSize: 11, fontWeight: "700", color: "#64748B" }}>Branch Scope</Text>
            <ScrollView horizontal showsHorizontalScrollIndicator={false}>
              <TouchableOpacity
                onPress={() => setStaffBranchId("*")}
                style={{
                  paddingHorizontal: 10,
                  paddingVertical: 6,
                  borderRadius: 6,
                  marginRight: 6,
                  backgroundColor: staffBranchId === "*" ? theme.primary : "#E2E8F0"
                }}
              >
                <Text style={{ color: staffBranchId === "*" ? "#FFF" : "#1E293B", fontSize: 12 }}>All Branches (*)</Text>
              </TouchableOpacity>
              {branches.map((b) => (
                <TouchableOpacity
                  key={b.branch_id}
                  onPress={() => setStaffBranchId(b.branch_id)}
                  style={{
                    paddingHorizontal: 10,
                    paddingVertical: 6,
                    borderRadius: 6,
                    marginRight: 6,
                    backgroundColor: staffBranchId === b.branch_id ? theme.primary : "#E2E8F0"
                  }}
                >
                  <Text style={{ color: staffBranchId === b.branch_id ? "#FFF" : "#1E293B", fontSize: 12 }}>{b.name}</Text>
                </TouchableOpacity>
              ))}
            </ScrollView>
            <TouchableOpacity
              disabled={busy}
              onPress={() => void handleAddStaff()}
              style={{ backgroundColor: theme.primary, padding: 11, borderRadius: 8, alignItems: "center", marginTop: 4 }}
            >
              <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Saving..." : "Create / Assign Staff"}</Text>
            </TouchableOpacity>
          </View>

          {members.map((m) => (
            <View
              key={m.user_id}
              style={{
                backgroundColor: "#FFF",
                padding: 12,
                borderRadius: 8,
                flexDirection: "row",
                justifyContent: "space-between",
                alignItems: "center"
              }}
            >
              <View style={{ flex: 1, paddingRight: 8 }}>
                <Text style={{ fontWeight: "700", color: theme.textPrimary }}>{m.email || m.phone || m.user_id}</Text>
                <Text style={{ fontSize: 12, color: "#64748B" }}>
                  {m.role_name} • Status:{" "}
                  <Text style={{ fontWeight: "700", color: m.status === "ACTIVE" ? "#15803D" : m.status === "PENDING" ? "#B45309" : "#DC2626" }}>
                    {m.status}
                  </Text>
                </Text>
              </View>
              {m.role_name === "TENANT_ADMIN" && !isPlatformOwner ? (
                <Text style={{ fontSize: 11, color: "#64748B" }}>Protected</Text>
              ) : (
                <View style={{ flexDirection: "row", gap: 6 }}>
                  <TouchableOpacity
                    disabled={busy}
                    onPress={() => {
                      if (m.status === "ACTIVE") {
                        Alert.alert(
                          "Suspend Staff Member?",
                          `Suspend ${m.email || m.phone || m.user_id}? Active sessions will be revoked.`,
                          [
                            { text: "Cancel", style: "cancel" },
                            { text: "Suspend", style: "destructive", onPress: () => void handleToggleMemberStatus(m) }
                          ]
                        );
                      } else {
                        void handleToggleMemberStatus(m);
                      }
                    }}
                    style={{
                      backgroundColor: m.status === "ACTIVE" ? "#FEE2E2" : "#DCFCE7",
                      paddingHorizontal: 10,
                      paddingVertical: 7,
                      borderRadius: 6
                    }}
                  >
                    <Text style={{ color: m.status === "ACTIVE" ? "#991B1B" : "#166534", fontWeight: "700", fontSize: 12 }}>
                      {m.status === "ACTIVE" ? "Suspend" : m.status === "PENDING" ? "Approve" : "Activate"}
                    </Text>
                  </TouchableOpacity>
                  <TouchableOpacity
                    disabled={busy}
                    onPress={() => {
                      Alert.alert(
                        "Revoke Active Sessions?",
                        `Force sign-out for ${m.email || m.phone || m.user_id} across all devices?`,
                        [
                          { text: "Cancel", style: "cancel" },
                          {
                            text: "Revoke",
                            style: "destructive",
                            onPress: async () => {
                              setBusy(true);
                              try {
                                await api.revokeUserSessions(m.user_id, generateIdempotencyKey("mrevk"));
                                setMsg(`Revoked active sessions for ${m.email || m.user_id}.`);
                              } catch (err) {
                                setMsg(err instanceof Error ? err.message : "Revoke failed");
                              } finally {
                                setBusy(false);
                              }
                            }
                          }
                        ]
                      );
                    }}
                    style={{ backgroundColor: "#E2E8F0", paddingHorizontal: 10, paddingVertical: 7, borderRadius: 6 }}
                  >
                    <Text style={{ color: "#1E293B", fontWeight: "700", fontSize: 12 }}>Revoke</Text>
                  </TouchableOpacity>
                </View>
              )}
            </View>
          ))}
        </View>
      )}

      {section === "BRANCHES" && (
        <View style={{ gap: 12, paddingBottom: 24 }}>
          <View style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 10, gap: 8, borderWidth: 1, borderColor: "#E2E8F0" }}>
            <Text style={{ fontWeight: "700", fontSize: 14 }}>Add Store Branch</Text>
            <View style={{ flexDirection: "row", gap: 8 }}>
              <TextInput
                value={branchName}
                onChangeText={setBranchName}
                placeholder="Branch Name *"
                style={{ flex: 2, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
              <TextInput
                value={branchState}
                onChangeText={setBranchState}
                placeholder="State (27)"
                style={{ flex: 1, borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
              />
            </View>
            <Text style={{ fontSize: 11, fontWeight: "700", color: "#64748B" }}>Branch Manager (optional)</Text>
            <ScrollView horizontal showsHorizontalScrollIndicator={false}>
              <TouchableOpacity
                onPress={() => setBranchMgrId("")}
                style={{
                  paddingHorizontal: 10,
                  paddingVertical: 6,
                  borderRadius: 6,
                  marginRight: 6,
                  backgroundColor: branchMgrId === "" ? theme.primary : "#E2E8F0"
                }}
              >
                <Text style={{ color: branchMgrId === "" ? "#FFF" : "#1E293B", fontSize: 12 }}>Unassigned</Text>
              </TouchableOpacity>
              {members.map((m) => (
                <TouchableOpacity
                  key={m.user_id}
                  onPress={() => setBranchMgrId(m.user_id)}
                  style={{
                    paddingHorizontal: 10,
                    paddingVertical: 6,
                    borderRadius: 6,
                    marginRight: 6,
                    backgroundColor: branchMgrId === m.user_id ? theme.primary : "#E2E8F0"
                  }}
                >
                  <Text style={{ color: branchMgrId === m.user_id ? "#FFF" : "#1E293B", fontSize: 12 }}>
                    {m.email || m.phone}
                  </Text>
                </TouchableOpacity>
              ))}
            </ScrollView>
            <TouchableOpacity
              disabled={busy}
              onPress={() => void handleCreateBranch()}
              style={{ backgroundColor: theme.primary, padding: 11, borderRadius: 8, alignItems: "center", marginTop: 4 }}
            >
              <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Creating..." : "+ Add Branch"}</Text>
            </TouchableOpacity>
          </View>

          {branches.map((b) => (
            <View key={b.branch_id} style={{ backgroundColor: "#FFF", padding: 12, borderRadius: 8 }}>
              <Text style={{ fontWeight: "700", color: theme.textPrimary }}>
                {b.name} (State {b.state_code}) {b.is_default ? "• MAIN" : ""}
              </Text>
              <Text style={{ fontSize: 12, color: "#64748B", marginTop: 2 }}>
                Manager: {b.manager_name || b.manager_email || "Unassigned"}
              </Text>
            </View>
          ))}
        </View>
      )}

      {section === "BRANDING" && (
        <View style={{ backgroundColor: "#FFF", padding: 14, borderRadius: 10, gap: 10, marginBottom: 24 }}>
          <Text style={{ fontWeight: "700", fontSize: 15 }}>Shop Photo &amp; Branding</Text>
          <TextInput
            value={companyName}
            onChangeText={setCompanyName}
            placeholder="Company / Store Name"
            style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
          />
          <MobileImagePickerField
            label="Shop / Storefront Photo (CDN)"
            value={shopImageUrl}
            onChange={setShopImageUrl}
            onUpload={(blob) => api.uploadMedia(blob, "shop")}
          />
          <MobileImagePickerField
            label="Invoice Header Logo (CDN)"
            value={logoLightUrl}
            onChange={setLogoLightUrl}
            onUpload={(blob) => api.uploadMedia(blob, "shop")}
          />
          <TextInput
            value={invoiceFooter}
            onChangeText={setInvoiceFooter}
            placeholder="Thermal Receipt Footer Note"
            style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8 }}
          />
          <TouchableOpacity
            disabled={busy}
            onPress={() => void handleSaveBranding()}
            style={{ backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFF", fontWeight: "700" }}>{busy ? "Saving..." : "Save Branding"}</Text>
          </TouchableOpacity>
        </View>
      )}

      {section === "EOD" && (
        <View style={{ backgroundColor: "#FFF", padding: 14, borderRadius: 10, gap: 10 }}>
          <Text style={{ fontWeight: "700", fontSize: 15 }}>End-of-Day Close</Text>
          <Text style={{ fontSize: 12, color: "#64748B" }}>
            Seal today&apos;s branch ledger and snapshot inventory closing stock for audit reporting.
          </Text>
          <TouchableOpacity
            disabled={busy}
            onPress={() => void handleSealEod()}
            style={{ backgroundColor: theme.primary, padding: 12, borderRadius: 8, alignItems: "center" }}
          >
            <Text style={{ color: "#FFF", fontWeight: "700" }}>Seal Today&apos;s EOD</Text>
          </TouchableOpacity>
        </View>
      )}
    </ScrollView>
  );
}
