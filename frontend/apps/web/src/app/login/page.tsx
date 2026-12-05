"use client";

import React, { useState } from "react";
import { useRouter } from "next/navigation";
import { ErpApiClient } from "@khata/api-client";
import { generateIdempotencyKey, normalizeTenantBranding } from "@khata/shared-types";
import { useAuth } from "../../context/AuthContext";

export default function LoginPage() {
  const router = useRouter();
  const { setSession, setBranding } = useAuth();
  const [mode, setMode] = useState<"login" | "register">("login");
  const [tenantCode, setTenantCode] = useState("");
  const [identifier, setIdentifier] = useState("");
  const [password, setPassword] = useState("");
  const [phone, setPhone] = useState("");
  const [totpCode, setTotpCode] = useState("");
  const [companyName, setCompanyName] = useState("");
  const [statusMsg, setStatusMsg] = useState("");
  const [busy, setBusy] = useState(false);

  const gatewayUrl = process.env.NEXT_PUBLIC_GATEWAY_URL || "http://localhost:8080";
  const client = new ErpApiClient({ baseUrl: gatewayUrl, getToken: () => null });

  async function handleLogin(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setStatusMsg("");
    try {
      if (tenantCode) {
        try {
          const t = await client.resolveTenant({ code: tenantCode });
          setBranding(normalizeTenantBranding(t));
        } catch {
          // optional pre-login resolve
        }
      }
      const sess = await client.login({
        identifier,
        password,
        tenant_code: tenantCode || undefined,
        mfa_code: totpCode || undefined,
        device_id: "web-browser"
      });
      if (sess.needs_workspace_selection && sess.workspaces && sess.workspaces.length > 0) {
        setStatusMsg(`Multiple workspaces found (${sess.workspaces.map((w) => w.tenant_code).join(", ")}). Enter one in Workspace Tenant Code.`);
        return;
      }
      setSession(sess);
      router.push("/");
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Login failed");
    } finally {
      setBusy(false);
    }
  }

  async function handleRegister(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setStatusMsg("");
    try {
      const reg = await client.mutate<{ email: string; phone: string; password: string }, { user_id: string }>(
        "/api/v1/auth/register",
        { email: identifier, phone, password },
        generateIdempotencyKey("reg")
      );
      setStatusMsg(`Registered user ${reg.user_id}. You can now sign in with your workspace tenant code.`);
      if (companyName) {
        setStatusMsg((prev) => `${prev} (Workspace "${companyName}" ready once onboarded.)`);
      }
      setMode("login");
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Registration failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div style={{ minHeight: "100vh", display: "grid", placeItems: "center", padding: 24, background: "var(--brand-surface)" }}>
      <div className="kh-card" style={{ width: "100%", maxWidth: 420, padding: 24 }}>
        <h2 style={{ marginTop: 0 }}>Khata ERP Sign In</h2>
        <p style={{ fontSize: 13, color: "var(--brand-muted)", marginBottom: 18 }}>
          White-Label Multi-Tenant POS &amp; Khatabook Workspace
        </p>

        <div style={{ display: "flex", gap: 8, marginBottom: 16 }}>
          <button
            type="button"
            className={`kh-btn ${mode === "login" ? "" : "kh-btn-secondary"}`}
            onClick={() => setMode("login")}
          >
            Login
          </button>
          <button
            type="button"
            className={`kh-btn ${mode === "register" ? "" : "kh-btn-secondary"}`}
            onClick={() => setMode("register")}
          >
            Register User
          </button>
        </div>

        <form onSubmit={mode === "login" ? handleLogin : handleRegister} style={{ display: "flex", flexDirection: "column", gap: 12 }}>
          {mode === "login" ? (
            <div>
              <label style={{ fontSize: 12, fontWeight: 600 }}>Workspace Tenant Code</label>
              <input
                className="kh-input"
                placeholder="e.g. sharma-traders-01j9a1 (optional if 1 workspace)"
                value={tenantCode}
                onChange={(e) => setTenantCode(e.target.value)}
              />
            </div>
          ) : (
            <>
              <div>
                <label style={{ fontSize: 12, fontWeight: 600 }}>Company Name (Optional)</label>
                <input className="kh-input" value={companyName} onChange={(e) => setCompanyName(e.target.value)} />
              </div>
              <div>
                <label style={{ fontSize: 12, fontWeight: 600 }}>Phone</label>
                <input className="kh-input" placeholder="9876543210" value={phone} onChange={(e) => setPhone(e.target.value)} required />
              </div>
            </>
          )}

          <div>
            <label style={{ fontSize: 12, fontWeight: 600 }}>Email or Phone</label>
            <input
              className="kh-input"
              placeholder="owner@sharma.in"
              value={identifier}
              onChange={(e) => setIdentifier(e.target.value)}
              required
            />
          </div>

          <div>
            <label style={{ fontSize: 12, fontWeight: 600 }}>Password</label>
            <input
              type="password"
              className="kh-input"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
          </div>

          {mode === "login" && (
            <div>
              <label style={{ fontSize: 12, fontWeight: 600 }}>TOTP MFA Code (if enabled)</label>
              <input className="kh-input" placeholder="6-digit code" value={totpCode} onChange={(e) => setTotpCode(e.target.value)} />
            </div>
          )}

          {statusMsg && (
            <div style={{ fontSize: 12, color: "var(--brand-danger)", background: "#FEF2F2", padding: 8, borderRadius: 6 }}>
              {statusMsg}
            </div>
          )}

          <button className="kh-btn" type="submit" disabled={busy}>
            {busy ? "Please wait..." : mode === "login" ? "Sign In" : "Register Account"}
          </button>
        </form>
      </div>
    </div>
  );
}
