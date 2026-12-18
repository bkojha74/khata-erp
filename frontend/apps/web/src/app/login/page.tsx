"use client";

import React, { useState } from "react";
import { useRouter } from "next/navigation";
import { ErpApiClient } from "@khata/api-client";
import { generateIdempotencyKey, normalizeTenantBranding, type WorkspaceMembership } from "@khata/shared-types";
import { useAuth } from "../../context/AuthContext";
import { resolveGatewayUrl } from "../../lib/gatewayUrl";

export default function LoginPage() {
  const router = useRouter();
  const { setSession, setBranding } = useAuth();
  const [mode, setMode] = useState<"login" | "onboard" | "register">("login");
  const [tenantCode, setTenantCode] = useState("");
  const [identifier, setIdentifier] = useState("");
  const [password, setPassword] = useState("");
  const [phone, setPhone] = useState("");
  const [totpCode, setTotpCode] = useState("");
  const [companyName, setCompanyName] = useState("");
  const [stateCode, setStateCode] = useState("27");
  const [gstin, setGstin] = useState("");
  const [gstRegime, setGstRegime] = useState("REGULAR");
  const [statusMsg, setStatusMsg] = useState("");
  const [workspaceChoices, setWorkspaceChoices] = useState<WorkspaceMembership[]>([]);
  const [busy, setBusy] = useState(false);

  const gatewayUrl = resolveGatewayUrl();
  const client = new ErpApiClient({ baseUrl: gatewayUrl, getToken: () => null });

  async function loginWithTenant(selectedCode?: string) {
    const code = selectedCode ?? tenantCode;
    setBusy(true);
    setStatusMsg("");
    try {
      if (code) {
        try {
          const t = await client.resolveTenant({ code });
          setBranding(normalizeTenantBranding(t));
        } catch {
          // optional pre-login resolve
        }
      }
      const sess = await client.login({
        identifier,
        password,
        tenant_code: code || undefined,
        mfa_code: totpCode || undefined,
        device_id: "web-browser"
      });
      if (sess.needs_workspace_selection && sess.workspaces && sess.workspaces.length > 0) {
        setWorkspaceChoices(sess.workspaces);
        setStatusMsg("Multiple workspaces found — pick one below to continue.");
        return;
      }
      setWorkspaceChoices([]);
      setSession(sess);
      router.push("/");
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Login failed");
    } finally {
      setBusy(false);
    }
  }

  async function handleLogin(e: React.FormEvent) {
    e.preventDefault();
    await loginWithTenant();
  }

  async function handleOnboard(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setStatusMsg("");
    try {
      const sess = await client.onboardBusiness({
        email: identifier.trim(),
        phone: phone.trim(),
        password,
        company_name: companyName.trim(),
        state_code: stateCode.trim() || "27",
        gstin: gstin.trim() || undefined,
        gst_regime: gstRegime
      });
      setSession(sess);
      router.push("/");
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Business onboarding failed");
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
      setStatusMsg(`Registered user ${reg.user_id}. Ask a tenant admin to invite you or sign in with your workspace tenant code.`);
      setMode("login");
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : "Registration failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div style={{ minHeight: "100vh", display: "grid", placeItems: "center", padding: 24, background: "var(--brand-surface)" }}>
      <div className="kh-card" style={{ width: "100%", maxWidth: 460, padding: 24 }}>
        <h2 style={{ marginTop: 0 }}>Khata ERP</h2>
        <p style={{ fontSize: 13, color: "var(--brand-muted)", marginBottom: 16 }}>
          White-Label Multi-Tenant POS &amp; Khatabook Workspace
        </p>

        <div style={{ display: "flex", gap: 6, marginBottom: 16, flexWrap: "wrap" }}>
          <button type="button" className={`kh-btn ${mode === "login" ? "" : "kh-btn-secondary"}`} onClick={() => setMode("login")}>
            Login
          </button>
          <button type="button" className={`kh-btn ${mode === "onboard" ? "" : "kh-btn-secondary"}`} onClick={() => setMode("onboard")}>
            Onboard Business
          </button>
          <button type="button" className={`kh-btn ${mode === "register" ? "" : "kh-btn-secondary"}`} onClick={() => setMode("register")}>
            Register User Only
          </button>
        </div>

        <form
          onSubmit={mode === "login" ? handleLogin : mode === "onboard" ? handleOnboard : handleRegister}
          style={{ display: "flex", flexDirection: "column", gap: 11 }}
        >
          {mode === "login" && (
            <div>
              <label style={{ fontSize: 12, fontWeight: 600 }}>Workspace Tenant Code</label>
              <input
                className="kh-input"
                placeholder="e.g. sharma-traders-vawav4 (optional if 1 workspace)"
                value={tenantCode}
                onChange={(e) => setTenantCode(e.target.value)}
              />
            </div>
          )}

          {mode === "onboard" && (
            <>
              <div>
                <label style={{ fontSize: 12, fontWeight: 600 }}>Business / Store Name *</label>
                <input
                  className="kh-input"
                  placeholder="e.g. Gupta Kirana & Mart"
                  value={companyName}
                  onChange={(e) => setCompanyName(e.target.value)}
                  required
                />
              </div>
              <div style={{ display: "grid", gridTemplateColumns: "90px 1fr 120px", gap: 8 }}>
                <div>
                  <label style={{ fontSize: 12, fontWeight: 600 }}>State *</label>
                  <input className="kh-input" value={stateCode} onChange={(e) => setStateCode(e.target.value)} required />
                </div>
                <div>
                  <label style={{ fontSize: 12, fontWeight: 600 }}>GSTIN (optional)</label>
                  <input className="kh-input" placeholder="27ABCDE1234F1Z5" value={gstin} onChange={(e) => setGstin(e.target.value)} />
                </div>
                <div>
                  <label style={{ fontSize: 12, fontWeight: 600 }}>GST Regime</label>
                  <select className="kh-select" value={gstRegime} onChange={(e) => setGstRegime(e.target.value)}>
                    <option value="REGULAR">REGULAR</option>
                    <option value="COMPOSITION">COMPOSITION</option>
                    <option value="UNREGISTERED">UNREGISTERED</option>
                  </select>
                </div>
              </div>
            </>
          )}

          {mode !== "login" && (
            <div>
              <label style={{ fontSize: 12, fontWeight: 600 }}>Owner Phone *</label>
              <input className="kh-input" placeholder="9876543210" value={phone} onChange={(e) => setPhone(e.target.value)} required />
            </div>
          )}

          <div>
            <label style={{ fontSize: 12, fontWeight: 600 }}>{mode === "login" ? "Email or Phone *" : "Owner Email *"}</label>
            <input
              className="kh-input"
              placeholder="owner@sharma.in"
              value={identifier}
              onChange={(e) => setIdentifier(e.target.value)}
              required
            />
          </div>

          <div>
            <label style={{ fontSize: 12, fontWeight: 600 }}>Password * (8+ chars)</label>
            <input type="password" className="kh-input" value={password} onChange={(e) => setPassword(e.target.value)} required />
          </div>

          {mode === "login" && (
            <div>
              <label style={{ fontSize: 12, fontWeight: 600 }}>TOTP MFA Code (if enabled)</label>
              <input className="kh-input" placeholder="6-digit code" value={totpCode} onChange={(e) => setTotpCode(e.target.value)} />
            </div>
          )}

          {statusMsg && (
            <div style={{ fontSize: 12, color: workspaceChoices.length > 0 ? "var(--brand-primary)" : "var(--brand-danger)", background: workspaceChoices.length > 0 ? "#F0FDFA" : "#FEF2F2", padding: 8, borderRadius: 6 }}>
              {statusMsg}
            </div>
          )}

          {mode === "login" && workspaceChoices.length > 0 && (
            <div style={{ display: "flex", flexDirection: "column", gap: 6 }}>
              {workspaceChoices.map((ws) => (
                <button
                  key={ws.tenant_id}
                  type="button"
                  className="kh-btn kh-btn-secondary"
                  style={{ textAlign: "left", display: "flex", justifyContent: "space-between", alignItems: "center" }}
                  onClick={() => {
                    setTenantCode(ws.tenant_code);
                    void loginWithTenant(ws.tenant_code);
                  }}
                >
                  <span>
                    <strong>{ws.company_name}</strong> ({ws.tenant_code})
                  </span>
                  <span className="kh-badge">{ws.role_name}</span>
                </button>
              ))}
            </div>
          )}

          <button className="kh-btn" type="submit" disabled={busy}>
            {busy
              ? "Please wait..."
              : mode === "login"
                ? "Sign In"
                : mode === "onboard"
                  ? "Create Business & Sign In"
                  : "Register User Account"}
          </button>
        </form>
      </div>
    </div>
  );
}
