"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  formatPaiseINR,
  generateIdempotencyKey,
  type PlatformConfig,
  type PricingSlab,
  type Tenant
} from "@khata/shared-types";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";
import { formatFriendlyError } from "../../lib/errors";

const FALLBACK_SLABS: PricingSlab[] = [
  { tier: "STARTER", label: "Starter Retail", monthly_rate_paise: 49900, extra_branch_rate_paise: 19900, max_branches: 5, max_users: 5, max_skus: 500 },
  { tier: "STANDARD", label: "Standard Growth", monthly_rate_paise: 99900, extra_branch_rate_paise: 24900, max_branches: 5, max_users: 25, max_skus: 5000 },
  { tier: "PRO", label: "Pro Multi-Outlet", monthly_rate_paise: 249900, extra_branch_rate_paise: 39900, max_branches: 15, max_users: 75, max_skus: 25000 },
  { tier: "ENTERPRISE", label: "Enterprise Chain", monthly_rate_paise: 499900, extra_branch_rate_paise: 49900, max_branches: 50, max_users: 250, max_skus: 100000 }
];

export default function PlatformPage() {
  const { api, session, setSession } = useAuth();
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [consentId, setConsentId] = useState("");
  const [targetTenantId, setTargetTenantId] = useState("");
  const [companyName, setCompanyName] = useState("");
  const [stateCode, setStateCode] = useState("27");
  const [gstin, setGstin] = useState("");
  const [onboardTier, setOnboardTier] = useState("STANDARD");
  const [adminTenantId, setAdminTenantId] = useState("");
  const [adminEmail, setAdminEmail] = useState("");
  const [adminPhone, setAdminPhone] = useState("");
  const [adminPassword, setAdminPassword] = useState("");
  const [msg, setMsg] = useState("");
  const [confirmTenant, setConfirmTenant] = useState<Tenant | null>(null);
  const [suspendBusy, setSuspendBusy] = useState(false);

  // Platform-wide Branch Limit & Slab Config state
  const [globalMaxBranches, setGlobalMaxBranches] = useState("5");
  const [enforceGlobalBranches, setEnforceGlobalBranches] = useState(true);
  const [slabs, setSlabs] = useState<PricingSlab[]>(FALLBACK_SLABS);
  const [policyBusy, setPolicyBusy] = useState(false);

  // Per-tenant Slab Rate & Limit Editor Modal
  const [editingTenant, setEditingTenant] = useState<Tenant | null>(null);
  const [planTier, setPlanTier] = useState("STANDARD");
  const [planLabel, setPlanLabel] = useState("Standard Growth");
  const [planMonthlyRs, setPlanMonthlyRs] = useState("999");
  const [planExtraBranchRs, setPlanExtraBranchRs] = useState("249");
  const [planMaxUsers, setPlanMaxUsers] = useState("25");
  const [planMaxSkus, setPlanMaxSkus] = useState("5000");
  const [planMaxBranches, setPlanMaxBranches] = useState("5");
  const [planBusy, setPlanBusy] = useState(false);

  const load = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const [tRes, cfgRes] = await Promise.allSettled([
        api.listPlatformTenants(),
        api.getPlatformConfig()
      ]);
      if (tRes.status === "fulfilled") setTenants(tRes.value.tenants || []);
      if (cfgRes.status === "fulfilled" && cfgRes.value) {
        const cfg: PlatformConfig = cfgRes.value;
        setGlobalMaxBranches(String(cfg.default_max_branches || 5));
        setEnforceGlobalBranches(cfg.enforce_global_branch_limit ?? true);
        if (cfg.slabs?.length) setSlabs(cfg.slabs);
      }
    } catch {
      // ignore
    }
  }, [api, session]);

  useEffect(() => {
    void load();
  }, [load]);

  function openPlanModal(t: Tenant) {
    setEditingTenant(t);
    setPlanTier(t.plan?.tier || "STANDARD");
    setPlanLabel(t.plan?.slab_label || t.plan?.tier || "Standard Growth");
    setPlanMonthlyRs(String(((t.plan?.monthly_rate_paise ?? 99900) / 100).toFixed(0)));
    setPlanExtraBranchRs(String(((t.plan?.extra_branch_rate_paise ?? 24900) / 100).toFixed(0)));
    setPlanMaxUsers(String(t.plan?.max_users ?? t.quota?.max_users ?? 25));
    setPlanMaxSkus(String(t.plan?.max_skus ?? t.quota?.max_skus ?? 5000));
    setPlanMaxBranches(String(t.plan?.max_branches ?? t.quota?.max_branches ?? Number(globalMaxBranches || 5)));
  }

  function applySlabPreset(tierName: string) {
    setPlanTier(tierName);
    const match = slabs.find((s) => s.tier === tierName);
    if (match) {
      setPlanLabel(match.label);
      setPlanMonthlyRs(String(Math.round(match.monthly_rate_paise / 100)));
      setPlanExtraBranchRs(String(Math.round((match.extra_branch_rate_paise || 0) / 100)));
      setPlanMaxUsers(String(match.max_users));
      setPlanMaxSkus(String(match.max_skus));
      setPlanMaxBranches(String(match.max_branches));
    }
  }

  return (
    <ErpAppShell>
      {msg && <div className="kh-card" style={{ marginBottom: 14, borderLeft: "4px solid var(--brand-primary)" }}>{msg}</div>}

      <form
        className="kh-card"
        style={{ marginBottom: 16 }}
        onSubmit={async (e) => {
          e.preventDefault();
          const limitNum = Math.max(1, Math.trunc(Number(globalMaxBranches || 5)));
          setPolicyBusy(true);
          try {
            const saved = await api.updatePlatformConfig(
              {
                default_max_branches: limitNum,
                enforce_global_branch_limit: enforceGlobalBranches,
                slabs
              },
              generateIdempotencyKey("pcfg")
            );
            setGlobalMaxBranches(String(saved.default_max_branches));
            setEnforceGlobalBranches(saved.enforce_global_branch_limit);
            if (saved.slabs?.length) setSlabs(saved.slabs);
            setMsg(
              `Saved platform policy: Global branch limit = ${saved.default_max_branches} branches/tenant (${saved.enforce_global_branch_limit ? "effective for ALL tenants" : "default for new tenants"}).`
            );
            void load();
          } catch (err) {
            setMsg(err instanceof Error ? err.message : "Failed to save platform branch & slab policy");
          } finally {
            setPolicyBusy(false);
          }
        }}
      >
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, flexWrap: "wrap", marginBottom: 10 }}>
          <div>
            <h3 style={{ margin: 0 }}>Global Branch Limitation &amp; Pricing Slabs (Platform Admin Only)</h3>
            <div style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 2 }}>
              Configure maximum branches permitted per tenant across the platform and manage subscription slab rates.
            </div>
          </div>
          <button className="kh-btn" type="submit" disabled={policyBusy}>
            {policyBusy ? "Applying..." : "Save Policy Across All Tenants"}
          </button>
        </div>

        <div className="kh-form-row" style={{ marginBottom: 14, padding: 12, borderRadius: 8, background: "var(--brand-surface)" }}>
          <div style={{ minWidth: 220 }}>
            <label style={{ display: "block", fontSize: 11, fontWeight: 700, marginBottom: 4 }}>
              Max Branches Per Tenant *
            </label>
            <input
              type="number"
              min="1"
              max="500"
              className="kh-input"
              value={globalMaxBranches}
              onChange={(e) => setGlobalMaxBranches(e.target.value)}
              required
            />
          </div>
          <label style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 13, fontWeight: 600 }}>
            <input
              type="checkbox"
              checked={enforceGlobalBranches}
              onChange={(e) => setEnforceGlobalBranches(e.target.checked)}
            />
            Enforce this branch limitation effectively across ALL tenants (existing &amp; new)
          </label>
        </div>

        <table className="kh-table">
          <thead>
            <tr>
              <th>Slab Tier</th>
              <th>Display Label</th>
              <th>Monthly Slab Rate (INR)</th>
              <th>Extra Branch Rate (INR)</th>
              <th>Max Users</th>
              <th>Max SKUs</th>
            </tr>
          </thead>
          <tbody>
            {slabs.map((sl, idx) => (
              <tr key={sl.tier}>
                <td>
                  <span className="kh-badge">{sl.tier}</span>
                </td>
                <td>
                  <input
                    className="kh-input"
                    value={sl.label}
                    onChange={(e) =>
                      setSlabs((prev) => prev.map((row, i) => (i === idx ? { ...row, label: e.target.value } : row)))
                    }
                  />
                </td>
                <td>
                  <input
                    type="number"
                    min="0"
                    className="kh-input"
                    value={Math.round(sl.monthly_rate_paise / 100)}
                    onChange={(e) =>
                      setSlabs((prev) =>
                        prev.map((row, i) =>
                          i === idx ? { ...row, monthly_rate_paise: Math.max(0, Number(e.target.value || 0)) * 100 } : row
                        )
                      )
                    }
                  />
                </td>
                <td>
                  <input
                    type="number"
                    min="0"
                    className="kh-input"
                    value={Math.round((sl.extra_branch_rate_paise || 0) / 100)}
                    onChange={(e) =>
                      setSlabs((prev) =>
                        prev.map((row, i) =>
                          i === idx
                            ? { ...row, extra_branch_rate_paise: Math.max(0, Number(e.target.value || 0)) * 100 }
                            : row
                        )
                      )
                    }
                  />
                </td>
                <td>
                  <input
                    type="number"
                    min="1"
                    className="kh-input"
                    value={sl.max_users}
                    onChange={(e) =>
                      setSlabs((prev) =>
                        prev.map((row, i) => (i === idx ? { ...row, max_users: Math.max(1, Number(e.target.value || 1)) } : row))
                      )
                    }
                  />
                </td>
                <td>
                  <input
                    type="number"
                    min="1"
                    className="kh-input"
                    value={sl.max_skus}
                    onChange={(e) =>
                      setSlabs((prev) =>
                        prev.map((row, i) => (i === idx ? { ...row, max_skus: Math.max(1, Number(e.target.value || 1)) } : row))
                      )
                    }
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </form>

      <form
        className="kh-card"
        style={{ marginBottom: 16 }}
        onSubmit={async (e) => {
          e.preventDefault();
          try {
            const t = await api.createPlatformTenant(
              {
                company_name: companyName.trim(),
                state_code: stateCode.trim() || "27",
                gstin: gstin.trim() || undefined,
                plan_tier: onboardTier
              },
              generateIdempotencyKey("pten")
            );
            setCompanyName("");
            setGstin("");
            setMsg(`Onboarded client "${t.company_name}" on ${t.plan?.tier || onboardTier} slab (tenant_code: ${t.tenant_code}).`);
            void load();
          } catch (err) {
            setMsg(err instanceof Error ? err.message : "Failed to onboard client");
          }
        }}
      >
        <h3 style={{ marginTop: 0 }}>Onboard New Client Tenant</h3>
        <div className="kh-form-row">
          <input className="kh-input" placeholder="Company Name *" value={companyName} onChange={(e) => setCompanyName(e.target.value)} required />
          <input className="kh-input" placeholder="State" value={stateCode} onChange={(e) => setStateCode(e.target.value)} required />
          <input className="kh-input" placeholder="GSTIN (optional)" value={gstin} onChange={(e) => setGstin(e.target.value)} />
          <select className="kh-select" value={onboardTier} onChange={(e) => setOnboardTier(e.target.value)}>
            {slabs.map((sl) => (
              <option key={sl.tier} value={sl.tier}>
                {sl.tier} ({formatPaiseINR(sl.monthly_rate_paise)}/mo)
              </option>
            ))}
          </select>
          <button className="kh-btn" type="submit">
            Create Client Tenant
          </button>
        </div>
      </form>

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <h3 style={{ marginTop: 0 }}>Platform SaaS Tenant Directory ({tenants.length})</h3>
        <table className="kh-table">
          <thead>
            <tr>
              <th>Company</th>
              <th>Code</th>
              <th>Slab / Monthly Rate</th>
              <th>Branch Limit</th>
              <th>Users / SKUs</th>
              <th>Status</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            {tenants.map((t) => (
              <tr key={t.tenant_id}>
                <td>
                  <div style={{ fontWeight: 600 }}>{t.company_name}</div>
                  <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{t.tax_profile?.gst_regime}</div>
                </td>
                <td>{t.tenant_code}</td>
                <td>
                  <div>
                    <span className="kh-badge" style={{ background: "#FEF3C7", color: "#92400E" }}>
                      {t.plan?.tier || "STANDARD"}
                    </span>{" "}
                    <strong>{formatPaiseINR(t.plan?.monthly_rate_paise ?? 99900)}/mo</strong>
                  </div>
                  {(t.plan?.extra_branch_rate_paise ?? 0) > 0 && (
                    <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>
                      +{formatPaiseINR(t.plan?.extra_branch_rate_paise || 0)}/extra branch
                    </div>
                  )}
                </td>
                <td>{t.plan?.max_branches ?? t.quota?.max_branches ?? globalMaxBranches}</td>
                <td style={{ fontSize: 12 }}>
                  {t.plan?.max_users ?? 25} users / {(t.plan?.max_skus ?? 5000).toLocaleString("en-IN")} SKUs
                </td>
                <td>
                  <span className="kh-badge">{t.status}</span>
                </td>
                <td style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                  <button
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    onClick={() => openPlanModal(t)}
                  >
                    Slab &amp; Limits
                  </button>
                  <button
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    onClick={async () => {
                      if (t.status !== "SUSPENDED") {
                        setConfirmTenant(t);
                        return;
                      }
                      try {
                        await api.updatePlatformTenantStatus(t.tenant_id, "ACTIVE", generateIdempotencyKey("pst"));
                        void load();
                      } catch (err) {
                        setMsg(formatFriendlyError(err, "Failed to activate tenant"));
                      }
                    }}
                  >
                    {t.status === "SUSPENDED" ? "Activate" : "Suspend"}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <form
        className="kh-card"
        style={{ marginBottom: 16 }}
        onSubmit={async (e) => {
          e.preventDefault();
          try {
            const target = tenants.find((t) => t.tenant_id === adminTenantId);
            const saved = await api.inviteMember(
              {
                tenant_id: adminTenantId,
                company_name: target?.company_name,
                email: adminEmail.trim(),
                phone: adminPhone.trim() || undefined,
                password: adminPassword || undefined,
                role_name: "TENANT_ADMIN",
                branch_ids: ["*"]
              },
              generateIdempotencyKey("pta")
            );
            setAdminEmail("");
            setAdminPhone("");
            setAdminPassword("");
            setMsg(`Assigned TENANT_ADMIN (${saved.email || saved.user_id}) for ${target?.company_name || adminTenantId}.`);
          } catch (err) {
            setMsg(err instanceof Error ? err.message : "Failed to assign TENANT_ADMIN");
          }
        }}
      >
        <h3 style={{ marginTop: 0 }}>Create / Assign Tenant Admin (Application Owner Only)</h3>
        <div className="kh-form-row">
          <select className="kh-select" value={adminTenantId} onChange={(e) => setAdminTenantId(e.target.value)} required>
            <option value="">Select Tenant</option>
            {tenants.map((t) => (
              <option key={t.tenant_id} value={t.tenant_id}>
                {t.company_name} ({t.tenant_code})
              </option>
            ))}
          </select>
          <input className="kh-input" type="email" placeholder="Admin Email *" value={adminEmail} onChange={(e) => setAdminEmail(e.target.value)} required />
          <input className="kh-input" placeholder="Phone (optional)" value={adminPhone} onChange={(e) => setAdminPhone(e.target.value)} />
          <input className="kh-input" type="password" placeholder="Password (8+ for new user)" value={adminPassword} onChange={(e) => setAdminPassword(e.target.value)} />
          <button className="kh-btn" type="submit">
            Assign TENANT_ADMIN
          </button>
        </div>
      </form>

      <form
        className="kh-card"
        onSubmit={async (e) => {
          e.preventDefault();
          setMsg("");
          try {
            if (session && typeof window !== "undefined") {
              window.sessionStorage.setItem("khata_platform_session_backup_v1", JSON.stringify(session));
            }
            const impSession = await api.assumeSupportSession(
              { consent_id: consentId.trim(), target_tenant_id: targetTenantId.trim() },
              generateIdempotencyKey("imp")
            );
            if (!impSession.access_token) {
              throw new Error("Support token missing in API response");
            }
            setSession(impSession);
            setMsg(`Switched to read-only support session for tenant ${impSession.tenant_code || targetTenantId}`);
          } catch (err) {
            setMsg(err instanceof Error ? err.message : "Failed to assume support session");
          }
        }}
      >
        <h3 style={{ marginTop: 0 }}>Assume Consent-Gated Support Session</h3>
        <div className="kh-form-row">
          <select
            className="kh-select"
            value={targetTenantId}
            onChange={(e) => setTargetTenantId(e.target.value)}
            required
          >
            <option value="">Select Tenant</option>
            {tenants.map((t) => (
              <option key={t.tenant_id} value={t.tenant_id}>
                {t.company_name} ({t.tenant_code})
              </option>
            ))}
          </select>
          <input className="kh-input" placeholder="Consent ID (from Tenant Admin)" value={consentId} onChange={(e) => setConsentId(e.target.value)} required />
          <button className="kh-btn" type="submit">
            Enter Support View
          </button>
        </div>
      </form>

      {editingTenant && (
        <div
          className="no-print"
          style={{
            position: "fixed",
            inset: 0,
            background: "rgba(15, 23, 42, 0.5)",
            display: "grid",
            placeItems: "center",
            padding: 16,
            zIndex: 85
          }}
        >
          <form
            className="kh-card"
            style={{ width: "100%", maxWidth: 500, padding: 20, boxShadow: "0 20px 40px rgba(0,0,0,0.22)" }}
            onSubmit={async (e) => {
              e.preventDefault();
              setPlanBusy(true);
              try {
                await api.updatePlatformTenantPlan(
                  editingTenant.tenant_id,
                  {
                    tier: planTier,
                    slab_label: planLabel.trim() || planTier,
                    monthly_rate_paise: Math.round(Math.max(0, Number(planMonthlyRs || 0)) * 100),
                    extra_branch_rate_paise: Math.round(Math.max(0, Number(planExtraBranchRs || 0)) * 100),
                    max_users: Math.max(1, Number(planMaxUsers || 25)),
                    max_skus: Math.max(1, Number(planMaxSkus || 5000)),
                    max_branches: Math.max(1, Number(planMaxBranches || globalMaxBranches))
                  },
                  generateIdempotencyKey("tplan")
                );
                setMsg(`Updated slab rate & quotas for ${editingTenant.company_name}.`);
                setEditingTenant(null);
                void load();
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "Failed to update tenant slab rate");
              } finally {
                setPlanBusy(false);
              }
            }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
              <h3 style={{ margin: 0 }}>Configure Tenant Slab Rate — {editingTenant.company_name}</h3>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setEditingTenant(null)}>
                ×
              </button>
            </div>

            <div className="kh-form-2" style={{ gap: 10 }}>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Slab Tier Preset</label>
                <select className="kh-select" value={planTier} onChange={(e) => applySlabPreset(e.target.value)}>
                  {slabs.map((s) => (
                    <option key={s.tier} value={s.tier}>
                      {s.tier} ({formatPaiseINR(s.monthly_rate_paise)}/mo)
                    </option>
                  ))}
                  <option value="CUSTOM">CUSTOM</option>
                </select>
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Slab Label</label>
                <input className="kh-input" value={planLabel} onChange={(e) => setPlanLabel(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Monthly Slab Rate (INR) *</label>
                <input type="number" min="0" className="kh-input" value={planMonthlyRs} onChange={(e) => setPlanMonthlyRs(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Per Extra Branch Rate (INR)</label>
                <input type="number" min="0" className="kh-input" value={planExtraBranchRs} onChange={(e) => setPlanExtraBranchRs(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Max Users *</label>
                <input type="number" min="1" className="kh-input" value={planMaxUsers} onChange={(e) => setPlanMaxUsers(e.target.value)} required />
              </div>
              <div>
                <label style={{ fontSize: 11, fontWeight: 600 }}>Max SKUs *</label>
                <input type="number" min="1" className="kh-input" value={planMaxSkus} onChange={(e) => setPlanMaxSkus(e.target.value)} required />
              </div>
              <div style={{ gridColumn: "1 / -1" }}>
                <label style={{ fontSize: 11, fontWeight: 600 }}>
                  Tenant Branch Limit {enforceGlobalBranches ? `(Overridden by Global Limit = ${globalMaxBranches})` : ""}
                </label>
                <input
                  type="number"
                  min="1"
                  className="kh-input"
                  value={enforceGlobalBranches ? globalMaxBranches : planMaxBranches}
                  disabled={enforceGlobalBranches}
                  onChange={(e) => setPlanMaxBranches(e.target.value)}
                />
              </div>
            </div>

            <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 14 }}>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setEditingTenant(null)}>
                Cancel
              </button>
              <button type="submit" className="kh-btn" disabled={planBusy}>
                {planBusy ? "Saving..." : "Save Tenant Slab Rate"}
              </button>
            </div>
          </form>
        </div>
      )}

      <ConfirmDialog
        open={Boolean(confirmTenant)}
        title="Suspend Workspace Tenant?"
        message={
          confirmTenant
            ? `Suspend "${confirmTenant.company_name}" (${confirmTenant.tenant_code})? All staff logins and POS/storefront operations for this tenant will be blocked until reactivated.`
            : ""
        }
        confirmLabel="Suspend Tenant"
        danger
        busy={suspendBusy}
        onCancel={() => setConfirmTenant(null)}
        onConfirm={async () => {
          if (!confirmTenant) return;
          setSuspendBusy(true);
          try {
            await api.updatePlatformTenantStatus(confirmTenant.tenant_id, "SUSPENDED", generateIdempotencyKey("pst"));
            setMsg(`Suspended tenant ${confirmTenant.company_name}.`);
            void load();
          } catch (err) {
            setMsg(formatFriendlyError(err, "Failed to suspend tenant"));
          } finally {
            setSuspendBusy(false);
            setConfirmTenant(null);
          }
        }}
      />
    </ErpAppShell>
  );
}

