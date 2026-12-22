"use client";

import React, { useEffect, useState } from "react";
import { generateIdempotencyKey } from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

interface CounterPrefs {
  defaultPaymentMode: "CASH" | "UPI" | "CREDIT";
  showOfferBadges: boolean;
  enforceCreditLimitDefault: boolean;
  compactReceipt: boolean;
}

const PREFS_KEY = "khata_counter_prefs_v1";

const DEFAULT_PREFS: CounterPrefs = {
  defaultPaymentMode: "CASH",
  showOfferBadges: true,
  enforceCreditLimitDefault: true,
  compactReceipt: false
};

export default function SettingsPage() {
  const { api, session, branding, branches, activeBranchId, setActiveBranchId } = useAuth();
  const [prefs, setPrefs] = useState<CounterPrefs>(DEFAULT_PREFS);
  const [mfaSecret, setMfaSecret] = useState("");
  const [mfaUri, setMfaUri] = useState("");
  const [mfaCode, setMfaCode] = useState("");
  const [msg, setMsg] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    try {
      const raw = window.localStorage.getItem(PREFS_KEY);
      if (raw) {
        setPrefs({ ...DEFAULT_PREFS, ...(JSON.parse(raw) as Partial<CounterPrefs>) });
      }
    } catch {
      // ignore invalid storage
    }
  }, []);

  function savePrefs(next: CounterPrefs) {
    setPrefs(next);
    try {
      window.localStorage.setItem(PREFS_KEY, JSON.stringify(next));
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
            {branches.length > 0 && (
              <div style={{ marginTop: 4 }}>
                <label style={{ display: "block", fontSize: 11, fontWeight: 600, marginBottom: 4 }}>Active Outlet / Branch</label>
                <select
                  className="kh-select"
                  value={activeBranchId}
                  onChange={(e) => {
                    setActiveBranchId(e.target.value);
                    setMsg("Switched active outlet branch.");
                  }}
                >
                  {branches.map((b) => (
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
          </div>
        </div>
      </div>

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Security &amp; Two-Factor Authentication (TOTP MFA)</h3>
        <p style={{ fontSize: 12, color: "var(--brand-muted)", marginTop: 0 }}>
          Protect your cashier or staff account with a 6-digit authenticator code (Google Authenticator, Authy, or Microsoft Authenticator).
        </p>
        <div style={{ display: "flex", gap: 10, flexWrap: "wrap", alignItems: "center" }}>
          <button
            type="button"
            className="kh-btn"
            disabled={!session?.access_token || busy}
            onClick={async () => {
              setBusy(true);
              try {
                const res = await api.enrollMfa(generateIdempotencyKey("mfa"));
                setMfaSecret(res.secret);
                setMfaUri(res.otpauth_uri);
                setMsg("TOTP secret generated. Scan or enter the key in your authenticator app, then verify below.");
              } catch (err) {
                setMsg(err instanceof Error ? err.message : "Failed to initialize MFA enrollment");
              } finally {
                setBusy(false);
              }
            }}
          >
            Enroll / Reset TOTP 2FA
          </button>

          {mfaSecret && (
            <form
              style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}
              onSubmit={async (e) => {
                e.preventDefault();
                setBusy(true);
                try {
                  await api.verifyMfa(mfaCode.trim(), generateIdempotencyKey("mfav"));
                  setMfaCode("");
                  setMsg("Two-factor authentication verified and enabled for your account.");
                } catch (err) {
                  setMsg(err instanceof Error ? err.message : "Invalid TOTP verification code");
                } finally {
                  setBusy(false);
                }
              }}
            >
              <input
                className="kh-input"
                style={{ width: 140 }}
                placeholder="6-digit code"
                value={mfaCode}
                onChange={(e) => setMfaCode(e.target.value)}
                required
              />
              <button type="submit" className="kh-btn" disabled={busy}>
                Verify Code
              </button>
            </form>
          )}
        </div>
        {mfaSecret && (
          <div style={{ marginTop: 12, padding: 10, background: "var(--brand-surface)", borderRadius: 8, fontSize: 12 }}>
            <div>
              <strong>Manual Setup Key:</strong> <code>{mfaSecret}</code>
            </div>
            {mfaUri && (
              <div style={{ marginTop: 4, wordBreak: "break-all", color: "var(--brand-muted)" }}>
                <strong>OTPAuth URI:</strong> {mfaUri}
              </div>
            )}
          </div>
        )}
      </div>
    </ErpAppShell>
  );
}
