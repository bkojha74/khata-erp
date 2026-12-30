"use client";

import React, { useEffect, useState } from "react";
import { ErpAppShell } from "../../components/ErpAppShell";
import { MfaEnrollmentCard } from "../../components/MfaEnrollmentCard";
import { useAuth } from "../../context/AuthContext";
import { DEFAULT_COUNTER_PREFS, readCounterPrefs, writeCounterPrefs, type CounterPrefs } from "../../lib/counterPrefs";

export default function SettingsPage() {
  const { session, branding, permittedBranches, activeBranchId, setActiveBranchId, selectDailyBranch } = useAuth();
  const [prefs, setPrefs] = useState<CounterPrefs>(DEFAULT_COUNTER_PREFS);
  const [msg, setMsg] = useState("");

  useEffect(() => {
    setPrefs(readCounterPrefs());
  }, []);

  function savePrefs(next: CounterPrefs) {
    setPrefs(next);
    try {
      writeCounterPrefs(next);
      setMsg("Counter & receipt preferences saved on this device.");
    } catch {
      setMsg("Unable to save preferences to browser storage.");
    }
  }

  return (
    <ErpAppShell>
      {msg && (
        <div className="kh-card" style={{ marginBottom: 14, borderLeft: "4px solid var(--brand-primary)" }}>
          {msg}
        </div>
      )}

      <div className="kh-grid-2" style={{ marginBottom: 16 }}>
        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>Account Profile &amp; Active Counter</h3>
          <div style={{ display: "grid", gap: 10, fontSize: 13 }}>
            <div style={{ display: "flex", justifyContent: "space-between", padding: "8px 0", borderBottom: "1px solid var(--brand-border)" }}>
              <span style={{ color: "var(--brand-muted)" }}>Store / Business</span>
              <strong>{branding.companyName}</strong>
            </div>
            <div style={{ display: "flex", justifyContent: "space-between", padding: "8px 0", borderBottom: "1px solid var(--brand-border)" }}>
              <span style={{ color: "var(--brand-muted)" }}>Workspace Code</span>
              <strong>{session?.tenant_code || branding.tenantCode}</strong>
            </div>
            <div style={{ display: "flex", justifyContent: "space-between", padding: "8px 0", borderBottom: "1px solid var(--brand-border)" }}>
              <span style={{ color: "var(--brand-muted)" }}>Signed-In Role</span>
              <span className="kh-badge">{session?.role_name || "GUEST"}</span>
            </div>
            <div style={{ display: "flex", justifyContent: "space-between", padding: "8px 0", borderBottom: "1px solid var(--brand-border)" }}>
              <span style={{ color: "var(--brand-muted)" }}>Account User ID</span>
              <code style={{ fontSize: 12 }}>{session?.user_id || "—"}</code>
            </div>
            {permittedBranches.length > 0 && (
              <div style={{ marginTop: 4 }}>
                <label style={{ display: "block", fontSize: 11, fontWeight: 600, marginBottom: 4 }}>Active Outlet / Branch</label>
                <select
                  className="kh-select"
                  value={activeBranchId}
                  onChange={(e) => {
                    const target = permittedBranches.find((b) => b.branch_id === e.target.value);
                    if (!target) return;
                    if (session?.role_name === "CASHIER") {
                      selectDailyBranch(target);
                      setMsg(`Set today's Cashier branch to ${target.name} (valid max 1 day).`);
                    } else {
                      setActiveBranchId(target.branch_id);
                      setMsg(`Switched active outlet branch to ${target.name}.`);
                    }
                  }}
                >
                  {permittedBranches.map((b) => (
                    <option key={b.branch_id} value={b.branch_id}>
                      {b.name} (State {b.state_code})
                    </option>
                  ))}
                </select>
              </div>
            )}
          </div>
        </div>

        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>Counter &amp; POS Preferences</h3>
          <div style={{ display: "grid", gap: 12, fontSize: 13 }}>
            <div>
              <label style={{ display: "block", fontSize: 11, fontWeight: 600, marginBottom: 4 }}>
                Default Tender / Payment Mode
              </label>
              <select
                className="kh-select"
                value={prefs.defaultPaymentMode}
                onChange={(e) =>
                  savePrefs({ ...prefs, defaultPaymentMode: e.target.value as CounterPrefs["defaultPaymentMode"] })
                }
              >
                <option value="CASH">Full Cash</option>
                <option value="UPI">Full Digital / UPI</option>
                <option value="CREDIT">Khata Credit (Requires Customer)</option>
              </select>
            </div>
            <label style={{ display: "flex", gap: 8, alignItems: "center" }}>
              <input
                type="checkbox"
                checked={prefs.showOfferBadges}
                onChange={(e) => savePrefs({ ...prefs, showOfferBadges: e.target.checked })}
              />
              Highlight item offer tags &amp; auto-apply promotional discounts during billing
            </label>
            <label style={{ display: "flex", gap: 8, alignItems: "center" }}>
              <input
                type="checkbox"
                checked={prefs.enforceCreditLimitDefault}
                onChange={(e) => savePrefs({ ...prefs, enforceCreditLimitDefault: e.target.checked })}
              />
              Enforce customer Khata credit limit by default on counter bills
            </label>
            <label style={{ display: "flex", gap: 8, alignItems: "center" }}>
              <input
                type="checkbox"
                checked={prefs.compactReceipt}
                onChange={(e) => savePrefs({ ...prefs, compactReceipt: e.target.checked })}
              />
              Use compact thermal receipt formatting when printing
            </label>
            <label style={{ display: "flex", gap: 8, alignItems: "center" }}>
              <input
                type="checkbox"
                checked={prefs.autoPrintReceipt}
                onChange={(e) => savePrefs({ ...prefs, autoPrintReceipt: e.target.checked })}
              />
              Auto-open print dialog immediately after finalizing POS invoice
            </label>
            <div>
              <label style={{ display: "block", fontSize: 11, fontWeight: 600, marginBottom: 4 }}>
                Counter UPI ID for Dynamic Payment QR (optional)
              </label>
              <input
                className="kh-input"
                placeholder="e.g. yourshop@okicici or 9876543210@ybl"
                value={prefs.upiVpa}
                onChange={(e) => savePrefs({ ...prefs, upiVpa: e.target.value })}
              />
            </div>
            <div>
              <label style={{ display: "block", fontSize: 11, fontWeight: 600, marginBottom: 4 }}>
                Interface Language (Navigation &amp; Quick Help)
              </label>
              <select
                className="kh-select"
                value={prefs.uiLocale}
                onChange={(e) => savePrefs({ ...prefs, uiLocale: e.target.value === "hi" ? "hi" : "en" })}
              >
                <option value="en">English (Default)</option>
                <option value="hi">हिन्दी / Hinglish Labels</option>
              </select>
            </div>
            <label style={{ display: "flex", gap: 8, alignItems: "center" }}>
              <input
                type="checkbox"
                checked={prefs.practiceModeBanner}
                onChange={(e) => savePrefs({ ...prefs, practiceModeBanner: e.target.checked })}
              />
              Show Staff Practice / Training Mode banner on this counter
            </label>
          </div>
        </div>
      </div>

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Security &amp; Two-Factor Authentication (TOTP MFA)</h3>
        <MfaEnrollmentCard
          description="Protect your cashier or staff account with a 6-digit authenticator code (Google Authenticator, Authy, or Microsoft Authenticator)."
          onMessage={setMsg}
        />
      </div>
    </ErpAppShell>
  );
}
