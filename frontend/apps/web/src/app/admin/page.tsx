"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  generateIdempotencyKey,
  type Branch,
  type RoleDefinition,
  type UserMember
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

const ALL_PERMISSIONS = [
  "inventory:item:read",
  "inventory:item:create",
  "inventory:item:update",
  "inventory:stock:adjust",
  "inventory:purchase:create",
  "inventory:supplier:manage",
  "sales:invoice:create",
  "sales:invoice:read",
  "sales:shift:manage",
  "sales:return:create",
  "offline:conflict:resolve",
  "khatabook:customer:read",
  "khatabook:entry:create",
  "expenses:entry:read",
  "expenses:entry:create",
  "reports:sales:read",
  "reports:profit:read",
  "audit:log:read",
  "tenant:admin:manage"
];

export default function AdminPage() {
  const { api, session, branding, setBranding, branches, refreshTenantContext } = useAuth();
  const [members, setMembers] = useState<UserMember[]>([]);
  const [roles, setRoles] = useState<RoleDefinition[]>([]);
  const [companyName, setCompanyName] = useState(branding.companyName);
  const [primaryHex, setPrimaryHex] = useState(branding.primaryHex);
  const [secondaryHex, setSecondaryHex] = useState(branding.secondaryHex);
  const [accentHex, setAccentHex] = useState(branding.accentHex);

  // Tax & operational settings
  const [gstRegime, setGstRegime] = useState("REGULAR");
  const [gstin, setGstin] = useState("");
  const [legalName, setLegalName] = useState("");
  const [taxStateCode, setTaxStateCode] = useState("27");
  const [gstEnabled, setGstEnabled] = useState(true);
  const [taxInclusiveRetail, setTaxInclusiveRetail] = useState(false);
  const [enableRoundOff, setEnableRoundOff] = useState(true);
  const [negStockPolicy, setNegStockPolicy] = useState("ALLOW_AND_FLAG_RECONCILIATION");
  const [refundPrecedence, setRefundPrecedence] = useState("KHATA_FIRST");
  const [eodCutoffHour, setEodCutoffHour] = useState("23");

  // Custom role creation
  const [newRoleName, setNewRoleName] = useState("");
  const [newRolePerms, setNewRolePerms] = useState<string[]>(["inventory:item:read", "sales:invoice:read"]);

  // MFA Enrollment
  const [mfaSecret, setMfaSecret] = useState("");
  const [mfaUri, setMfaUri] = useState("");
  const [mfaCode, setMfaCode] = useState("");

  const [branchName, setBranchName] = useState("");
  const [branchState, setBranchState] = useState("27");

  const [inviteEmail, setInviteEmail] = useState("");
  const [invitePhone, setInvitePhone] = useState("");
  const [invitePassword, setInvitePassword] = useState("");
  const [inviteRole, setInviteRole] = useState("CASHIER");
  const [supportReason, setSupportReason] = useState("");
  const [msg, setMsg] = useState("");

  useEffect(() => {
    setCompanyName(branding.companyName);
    setPrimaryHex(branding.primaryHex);
    setSecondaryHex(branding.secondaryHex);
    setAccentHex(branding.accentHex);
  }, [branding]);

  const loadAdminData = useCallback(async () => {
    if (!session?.access_token) return;
    const [mRes, rRes, tRes] = await Promise.allSettled([
      api.listMembers(),
      api.listRoles(),
      api.getTenant()
    ]);
    if (mRes.status === "fulfilled") setMembers(mRes.value.members || []);
    if (rRes.status === "fulfilled") setRoles(rRes.value.roles || []);
    if (tRes.status === "fulfilled") {
      const t = tRes.value;
      if (t.tax_profile) {
        setGstRegime(t.tax_profile.gst_regime || "REGULAR");
        setGstin(t.tax_profile.gstin || "");
        setLegalName(t.tax_profile.legal_name || t.company_name || "");
        setTaxStateCode(t.tax_profile.state_code || "27");
        setGstEnabled(Boolean(t.tax_profile.gst_enabled));
        setTaxInclusiveRetail(Boolean(t.tax_profile.tax_inclusive_retail));
        setEnableRoundOff(Boolean(t.tax_profile.enable_round_off));
      }
      if (t.settings) {
        setNegStockPolicy(t.settings.negative_stock_policy || "ALLOW_AND_FLAG_RECONCILIATION");
        setRefundPrecedence(t.settings.split_refund_precedence || "KHATA_FIRST");
        if (t.settings.eod_cutoff_hour !== undefined) setEodCutoffHour(String(t.settings.eod_cutoff_hour));
      }
    }
  }, [api, session]);

  useEffect(() => {
    void loadAdminData();
  }, [loadAdminData]);

  return (
    <ErpAppShell>
      {msg && <div className="kh-card" style={{ marginBottom: 14 }}>{msg}</div>}

      <div className="kh-grid-2" style={{ marginBottom: 16 }}>
        <form
          className="kh-card"
          onSubmit={async (e) => {
            e.preventDefault();
            await api.updateBranding(
              {
                company_name: companyName,
                primary_hex: primaryHex,
                secondary_hex: secondaryHex,
                accent_hex: accentHex
              },
              generateIdempotencyKey("brd")
            );
            setBranding({ ...branding, companyName, primaryHex, secondaryHex, accentHex });
            setMsg("White-label branding updated.");
          }}
        >
          <h3 style={{ marginTop: 0 }}>White-Label Theme &amp; Branding</h3>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8, marginBottom: 10 }}>
            <input className="kh-input" value={companyName} onChange={(e) => setCompanyName(e.target.value)} placeholder="Company Name" />
            <input className="kh-input" value={primaryHex} onChange={(e) => setPrimaryHex(e.target.value)} placeholder="Primary Hex" />
            <input className="kh-input" value={secondaryHex} onChange={(e) => setSecondaryHex(e.target.value)} placeholder="Secondary Hex" />
            <input className="kh-input" value={accentHex} onChange={(e) => setAccentHex(e.target.value)} placeholder="Accent Hex" />
          </div>
          <button className="kh-btn" type="submit">
            Save Theme
          </button>
        </form>

        <form
          className="kh-card"
          onSubmit={async (e) => {
            e.preventDefault();
            await api.createBranch({ name: branchName, state_code: branchState }, generateIdempotencyKey("br"));
            setBranchName("");
            await refreshTenantContext();
            setMsg("Branch added.");
          }}
        >
          <h3 style={{ marginTop: 0 }}>Branches ({branches.length})</h3>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 90px auto", gap: 8, marginBottom: 10 }}>
            <input className="kh-input" placeholder="Branch Name" value={branchName} onChange={(e) => setBranchName(e.target.value)} required />
            <input className="kh-input" placeholder="State" value={branchState} onChange={(e) => setBranchState(e.target.value)} required />
            <button className="kh-btn" type="submit">
              Add
            </button>
          </div>
          <div style={{ fontSize: 12, color: "var(--brand-muted)" }}>
            {branches.map((b: Branch) => `${b.name} (${b.state_code})`).join(" • ")}
          </div>
        </form>
      </div>

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <h3 style={{ marginTop: 0 }}>Team Members &amp; RBAC ({members.length})</h3>
        <p style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 0 }}>
          Enter Email + Password (8+ chars) to create a new staff account and assign a role, or enter an existing user&apos;s Email (leave Password blank) to assign/update their role.
        </p>
        <form
          style={{ display: "grid", gridTemplateColumns: "1.3fr 1fr 1.1fr 180px auto", gap: 8, marginBottom: 12 }}
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              const saved = await api.inviteMember(
                {
                  email: inviteEmail.trim(),
                  phone: invitePhone.trim() || undefined,
                  password: invitePassword || undefined,
                  role_name: inviteRole,
                  branch_ids: ["*"]
                },
                generateIdempotencyKey("mem")
              );
              setInviteEmail("");
              setInvitePhone("");
              setInvitePassword("");
              setMsg(`Assigned ${saved.email || saved.user_id} as ${saved.role_name}.`);
              void loadAdminData();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Failed to create or assign member");
            }
          }}
        >
          <input className="kh-input" type="email" placeholder="Staff Email *" value={inviteEmail} onChange={(e) => setInviteEmail(e.target.value)} required />
          <input className="kh-input" placeholder="Phone (optional)" value={invitePhone} onChange={(e) => setInvitePhone(e.target.value)} />
          <input className="kh-input" type="password" placeholder="Password (8+ for new user)" value={invitePassword} onChange={(e) => setInvitePassword(e.target.value)} />
          <select className="kh-select" value={inviteRole} onChange={(e) => setInviteRole(e.target.value)}>
            {Array.from(new Set(["TENANT_ADMIN", "INVENTORY_MANAGER", "CASHIER", "ACCOUNTANT", ...roles.map((r) => r.name)])).map((rn) => (
              <option key={rn} value={rn}>
                {rn}
              </option>
            ))}
          </select>
          <button className="kh-btn" type="submit">
            Create / Assign
          </button>
        </form>

        <table className="kh-table">
          <thead>
            <tr>
              <th>User</th>
              <th>Role</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {members.map((m) => (
              <tr key={m.user_id}>
                <td>
                  <div>{m.email || m.user_id}</div>
                  {m.phone && <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{m.phone}</div>}
                </td>
                <td>
                  <select
                    className="kh-select"
                    style={{ maxWidth: 200 }}
                    value={m.role_name}
                    onChange={async (e) => {
                      const nextRole = e.target.value;
                      try {
                        await api.inviteMember(
                          { user_id: m.user_id, email: m.email, role_name: nextRole, branch_ids: m.branch_ids || ["*"] },
                          generateIdempotencyKey("mrole")
                        );
                        setMsg(`Updated ${m.email || m.user_id} role to ${nextRole}.`);
                        void loadAdminData();
                      } catch (err) {
                        setMsg(err instanceof Error ? err.message : "Failed to update role");
                      }
                    }}
                  >
                    {Array.from(new Set(["TENANT_ADMIN", "INVENTORY_MANAGER", "CASHIER", "ACCOUNTANT", m.role_name, ...roles.map((r) => r.name)])).map((rn) => (
                      <option key={rn} value={rn}>
                        {rn}
                      </option>
                    ))}
                  </select>
                </td>
                <td>
                  <span className="kh-badge">{m.status}</span>
                </td>
                <td>
                  <button
                    className="kh-btn kh-btn-secondary"
                    onClick={async () => {
                      try {
                        const next = m.status === "ACTIVE" ? "SUSPENDED" : "ACTIVE";
                        await api.setMemberStatus(m.user_id, next, generateIdempotencyKey("mst"));
                        void loadAdminData();
                      } catch (err) {
                        setMsg(err instanceof Error ? err.message : "Failed to update member status");
                      }
                    }}
                  >
                    {m.status === "ACTIVE" ? "Suspend" : "Activate"}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="kh-grid-2" style={{ marginBottom: 16 }}>
        <form
          className="kh-card"
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              await api.updateTenantSettings(
                {
                  tax_profile: {
                    gst_regime: gstRegime,
                    gstin: gstin.trim(),
                    legal_name: legalName.trim(),
                    state_code: taxStateCode.trim() || "27",
                    gst_enabled: gstEnabled,
                    tax_inclusive_retail: taxInclusiveRetail,
                    enable_round_off: enableRoundOff
                  },
                  settings: {
                    negative_stock_policy: negStockPolicy,
                    split_refund_precedence: refundPrecedence,
                    eod_cutoff_hour: Number(eodCutoffHour) || 23
                  }
                },
                generateIdempotencyKey("set")
              );
              setMsg("Tax profile and operational settings updated.");
              void loadAdminData();
            } catch (err) {
              setMsg(err instanceof Error ? err.message : "Failed to save settings");
            }
          }}
        >
          <h3 style={{ marginTop: 0 }}>Tax Profile &amp; Operational Settings</h3>
          <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 8, marginBottom: 10 }}>
            <select className="kh-select" value={gstRegime} onChange={(e) => setGstRegime(e.target.value)}>
              <option value="REGULAR">GST REGULAR</option>
              <option value="COMPOSITION">COMPOSITION</option>
              <option value="UNREGISTERED">UNREGISTERED</option>
            </select>
            <input className="kh-input" placeholder="GSTIN" value={gstin} onChange={(e) => setGstin(e.target.value)} />
            <input className="kh-input" placeholder="Legal Business Name" value={legalName} onChange={(e) => setLegalName(e.target.value)} />
            <input className="kh-input" placeholder="Home State Code (e.g. 27)" value={taxStateCode} onChange={(e) => setTaxStateCode(e.target.value)} />
            <select className="kh-select" value={negStockPolicy} onChange={(e) => setNegStockPolicy(e.target.value)}>
              <option value="ALLOW_AND_FLAG_RECONCILIATION">Negative Stock: Allow &amp; Flag</option>
              <option value="WARN">Negative Stock: Warn</option>
              <option value="BLOCK">Negative Stock: Block</option>
            </select>
            <select className="kh-select" value={refundPrecedence} onChange={(e) => setRefundPrecedence(e.target.value)}>
              <option value="KHATA_FIRST">Refund Precedence: Khata First</option>
              <option value="CASH_FIRST">Refund Precedence: Cash First</option>
            </select>
            <input
              type="number"
              min="0"
              max="23"
              className="kh-input"
              placeholder="EOD Cutoff Hour (0-23)"
              value={eodCutoffHour}
              onChange={(e) => setEodCutoffHour(e.target.value)}
            />
          </div>
          <div style={{ display: "flex", gap: 14, flexWrap: "wrap", fontSize: 12, marginBottom: 10 }}>
            <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
              <input type="checkbox" checked={gstEnabled} onChange={(e) => setGstEnabled(e.target.checked)} />
              GST Enabled
            </label>
            <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
              <input type="checkbox" checked={taxInclusiveRetail} onChange={(e) => setTaxInclusiveRetail(e.target.checked)} />
              Tax-Inclusive Retail Default
            </label>
            <label style={{ display: "flex", gap: 6, alignItems: "center" }}>
              <input type="checkbox" checked={enableRoundOff} onChange={(e) => setEnableRoundOff(e.target.checked)} />
              Auto Invoice Round-Off
            </label>
          </div>
          <button className="kh-btn" type="submit">
            Save Tax &amp; Policy Settings
          </button>
        </form>

        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>Custom Roles ({roles.length}) &amp; TOTP MFA</h3>
          <form
            style={{ marginBottom: 14 }}
            onSubmit={async (e) => {
              e.preventDefault();
              try {
                await api.createRole({ name: newRoleName.trim().toUpperCase(), permissions: newRolePerms }, generateIdempotencyKey("rol"));
                setNewRoleName("");
                setMsg("Custom role created.");
                void loadAdminData();
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "Failed to create role");
              }
            }}
          >
            <div style={{ display: "flex", gap: 8, marginBottom: 8 }}>
              <input
                className="kh-input"
                placeholder="Custom Role Name (e.g. SHIFT_SUPERVISOR)"
                value={newRoleName}
                onChange={(e) => setNewRoleName(e.target.value)}
                required
              />
              <button className="kh-btn" type="submit">
                Create Role
              </button>
            </div>
            <div style={{ display: "flex", flexWrap: "wrap", gap: 6, maxHeight: 110, overflowY: "auto", fontSize: 11 }}>
              {ALL_PERMISSIONS.map((perm) => {
                const checked = newRolePerms.includes(perm);
                return (
                  <label key={perm} style={{ display: "flex", gap: 4, alignItems: "center", background: "var(--brand-surface)", padding: "2px 6px", borderRadius: 4 }}>
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() =>
                        setNewRolePerms((prev) => (checked ? prev.filter((p) => p !== perm) : [...prev, perm]))
                      }
                    />
                    {perm}
                  </label>
                );
              })}
            </div>
          </form>

          <div style={{ borderTop: "1px solid var(--brand-border)", paddingTop: 10 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
              <strong style={{ fontSize: 13 }}>Account TOTP 2FA Security</strong>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={async () => {
                  try {
                    const res = await api.enrollMfa(generateIdempotencyKey("mfa"));
                    setMfaSecret(res.secret);
                    setMfaUri(res.otpauth_uri);
                  } catch (err) {
                    setMsg(err instanceof Error ? err.message : "MFA enroll failed");
                  }
                }}
              >
                Generate TOTP Secret
              </button>
            </div>
            {mfaSecret && (
              <div style={{ fontSize: 12, background: "var(--brand-surface)", padding: 8, borderRadius: 6 }}>
                <div>Secret: <code>{mfaSecret}</code></div>
                <div style={{ wordBreak: "break-all", fontSize: 11, color: "var(--brand-muted)", marginBottom: 6 }}>{mfaUri}</div>
                <div style={{ display: "flex", gap: 8 }}>
                  <input className="kh-input" placeholder="Enter 6-digit TOTP code" value={mfaCode} onChange={(e) => setMfaCode(e.target.value)} />
                  <button
                    type="button"
                    className="kh-btn"
                    onClick={async () => {
                      try {
                        await api.verifyMfa(mfaCode.trim(), generateIdempotencyKey("mfav"));
                        setMsg("TOTP MFA verified and enabled on your account.");
                        setMfaSecret("");
                        setMfaCode("");
                      } catch (err) {
                        setMsg(err instanceof Error ? err.message : "Invalid TOTP code");
                      }
                    }}
                  >
                    Verify &amp; Enable
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>
      </div>

      <form
        className="kh-card"
        onSubmit={async (e) => {
          e.preventDefault();
          const c = await api.grantSupportConsent({ reason: supportReason, duration_minutes: 60 }, generateIdempotencyKey("sc"));
          setMsg(`Support Consent ID granted: ${c.consent_id}`);
          setSupportReason("");
        }}
      >
        <h3 style={{ marginTop: 0 }}>Grant Temporary Support Access</h3>
        <div style={{ display: "flex", gap: 8 }}>
          <input
            className="kh-input"
            placeholder="Ticket reason (e.g. GSTR mismatch troubleshooting)"
            value={supportReason}
            onChange={(e) => setSupportReason(e.target.value)}
            required
          />
          <button className="kh-btn" type="submit">
            Issue 60m Consent Token
          </button>
        </div>
      </form>
    </ErpAppShell>
  );
}
