"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  generateIdempotencyKey,
  type Branch,
  type UserMember
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

export default function AdminPage() {
  const { api, session, branding, setBranding, branches, refreshTenantContext } = useAuth();
  const [members, setMembers] = useState<UserMember[]>([]);
  const [companyName, setCompanyName] = useState(branding.companyName);
  const [primaryHex, setPrimaryHex] = useState(branding.primaryHex);
  const [secondaryHex, setSecondaryHex] = useState(branding.secondaryHex);
  const [accentHex, setAccentHex] = useState(branding.accentHex);

  const [branchName, setBranchName] = useState("");
  const [branchState, setBranchState] = useState("27");

  const [inviteEmail, setInviteEmail] = useState("");
  const [inviteRole, setInviteRole] = useState("CASHIER");
  const [supportReason, setSupportReason] = useState("");
  const [msg, setMsg] = useState("");

  useEffect(() => {
    setCompanyName(branding.companyName);
    setPrimaryHex(branding.primaryHex);
    setSecondaryHex(branding.secondaryHex);
    setAccentHex(branding.accentHex);
  }, [branding]);

  const loadMembers = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const res = await api.listMembers();
      setMembers(res.members || []);
    } catch {
      // ignore
    }
  }, [api, session]);

  useEffect(() => {
    void loadMembers();
  }, [loadMembers]);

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
        <form
          style={{ display: "grid", gridTemplateColumns: "1fr 180px auto", gap: 8, marginBottom: 12 }}
          onSubmit={async (e) => {
            e.preventDefault();
            await api.inviteMember(
              { email: inviteEmail, role_name: inviteRole, branch_ids: ["*"] },
              generateIdempotencyKey("mem")
            );
            setInviteEmail("");
            setMsg("Staff member assigned.");
            void loadMembers();
          }}
        >
          <input className="kh-input" placeholder="Staff User Email" value={inviteEmail} onChange={(e) => setInviteEmail(e.target.value)} required />
          <select className="kh-select" value={inviteRole} onChange={(e) => setInviteRole(e.target.value)}>
            <option value="TENANT_ADMIN">TENANT_ADMIN</option>
            <option value="STORE_MANAGER">STORE_MANAGER</option>
            <option value="CASHIER">CASHIER</option>
            <option value="ACCOUNTANT">ACCOUNTANT</option>
          </select>
          <button className="kh-btn" type="submit">
            Assign Member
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
                <td>{m.email || m.user_id}</td>
                <td>{m.role_name}</td>
                <td>
                  <span className="kh-badge">{m.status}</span>
                </td>
                <td>
                  <button
                    className="kh-btn kh-btn-secondary"
                    onClick={async () => {
                      const next = m.status === "ACTIVE" ? "SUSPENDED" : "ACTIVE";
                      await api.setMemberStatus(m.user_id, next, generateIdempotencyKey("mst"));
                      void loadMembers();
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
