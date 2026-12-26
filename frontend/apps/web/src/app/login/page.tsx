"use client";

import React, { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import { ErpApiClient } from "@khata/api-client";
import { generateIdempotencyKey, normalizeAuthSession, normalizeTenantBranding, type AuthSession, type Branch, type LoginResponse, type WorkspaceMembership } from "@khata/shared-types";
import { filterPermittedBranches, useAuth, writeDailyBranchLock } from "../../context/AuthContext";
import { ImageUploadField } from "../../components/ImageUploadField";
import { resolveGatewayUrl } from "../../lib/gatewayUrl";
import { detectBrowserLocation, detectIpLocation, lookupIndianPincode } from "../../lib/locationLookup";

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
  const [registerRole, setRegisterRole] = useState<"CUSTOMER" | "STAFF">("CUSTOMER");
  const [customerFullName, setCustomerFullName] = useState("");
  const [customerAddress, setCustomerAddress] = useState("");
  const [stateCode, setStateCode] = useState("27");
  const [postalCode, setPostalCode] = useState("");
  const [cityLabel, setCityLabel] = useState("");
  const [locBusy, setLocBusy] = useState(false);
  const [locNote, setLocNote] = useState("");
  const autoLocAttemptedRef = useRef(false);
  const [gstin, setGstin] = useState("");
  const [gstRegime, setGstRegime] = useState("REGULAR");
  const [shopImageUrl, setShopImageUrl] = useState("");
  const [statusMsg, setStatusMsg] = useState("");
  const [statusTone, setStatusTone] = useState<"info" | "error">("error");
  const [mfaPrompted, setMfaPrompted] = useState(false);
  const [workspaceChoices, setWorkspaceChoices] = useState<WorkspaceMembership[]>([]);
  const [setupPrompt, setSetupPrompt] = useState<{
    token: string;
    reason: string;
    workspaces: WorkspaceMembership[];
  } | null>(null);
  const [setupMode, setSetupMode] = useState<"join" | "onboard">("join");
  const [joinCode, setJoinCode] = useState("");
  const [pendingCashierSession, setPendingCashierSession] = useState<AuthSession | null>(null);
  const [branchChoices, setBranchChoices] = useState<Branch[]>([]);
  const [chosenBranchId, setChosenBranchId] = useState("");
  const [busy, setBusy] = useState(false);

  const gatewayUrl = resolveGatewayUrl();
  const client = new ErpApiClient({ baseUrl: gatewayUrl, getToken: () => null });

  async function loginWithTenant(selectedCode?: string) {
    const code = selectedCode ?? tenantCode;
    setBusy(true);
    setStatusMsg("");
    setStatusTone("error");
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
        setSetupPrompt(null);
        setWorkspaceChoices(sess.workspaces);
        setStatusTone("info");
        setStatusMsg("Multiple workspaces found — pick one below to continue.");
        return;
      }
      if (sess.needs_workspace_setup && sess.setup_token) {
        setWorkspaceChoices([]);
        setSetupPrompt({
          token: sess.setup_token,
          reason: sess.setup_reason || "NO_WORKSPACE",
          workspaces: sess.workspaces || []
        });
        setStatusTone("info");
        if (sess.setup_reason === "PENDING_APPROVAL") {
          setStatusMsg("Account verified! Waiting for your Workspace Admin to approve & activate access.");
        } else if (sess.setup_reason === "SUSPENDED") {
          setStatusMsg("Your workspace access is currently suspended. Contact your Workspace Admin or join/create another store below.");
        } else {
          setStatusMsg("Account verified! Join an existing store or create your own business workspace below.");
        }
        return;
      }
      setSetupPrompt(null);
      setWorkspaceChoices([]);
      if (sess.role_name === "CASHIER") {
        const authedClient = new ErpApiClient({
          baseUrl: gatewayUrl,
          getToken: () => sess.access_token,
          getTenantCode: () => sess.tenant_code
        });
        try {
          const brRes = await authedClient.listBranches();
          const available = filterPermittedBranches(brRes.branches || [], sess);
          if (available.length > 0) {
            setPendingCashierSession(sess);
            setBranchChoices(available);
            setChosenBranchId(available[0].branch_id);
            setStatusTone("info");
            setStatusMsg("Select today's operating branch to complete Cashier login (valid max 1 day).");
            return;
          }
        } catch {
          // fallback if branch listing temporarily unavailable
        }
      }
      setSession(sess);
      router.push(sess.role_name === "CUSTOMER" ? "/shop" : "/");
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Login failed";
      if (msg.toLowerCase().includes("mfa")) {
        setMfaPrompted(true);
      }
      setStatusTone("error");
      setStatusMsg(msg);
    } finally {
      setBusy(false);
    }
  }

  async function handleLogin(e: React.FormEvent) {
    e.preventDefault();
    await loginWithTenant();
  }

  async function applyDetectedLocation(useGpsFirst: boolean) {
    setLocBusy(true);
    setLocNote("");
    try {
      const loc = useGpsFirst ? await detectBrowserLocation() : await detectIpLocation();
      if (loc) {
        if (loc.postalCode) setPostalCode(loc.postalCode);
        if (loc.stateCode) setStateCode(loc.stateCode);
        const area = [loc.city, loc.stateName].filter(Boolean).join(", ");
        setCityLabel(area);
        setLocNote(
          area || loc.postalCode
            ? `Auto-filled from ${loc.source === "gps" ? "device GPS" : "network location"}: ${[area, loc.postalCode ? `PIN ${loc.postalCode}` : ""].filter(Boolean).join(" • ")}`
            : ""
        );
      } else if (useGpsFirst) {
        setLocNote("Could not auto-detect location — please enter your local ZIP / PIN code manually.");
      }
    } finally {
      setLocBusy(false);
    }
  }

  useEffect(() => {
    if ((mode !== "onboard" && !(mode === "register" && registerRole === "CUSTOMER")) || autoLocAttemptedRef.current || postalCode.trim() !== "") return;
    autoLocAttemptedRef.current = true;
    let active = true;
    void detectIpLocation().then((loc) => {
      if (!active || !loc) return;
      if (loc.postalCode) setPostalCode((prev) => prev || loc.postalCode || "");
      if (loc.stateCode) setStateCode(loc.stateCode);
      const area = [loc.city, loc.stateName].filter(Boolean).join(", ");
      if (area) {
        setCityLabel(area);
        setLocNote(`Auto-filled from location: ${area}${loc.postalCode ? ` • PIN ${loc.postalCode}` : ""}`);
      }
    });
    return () => {
      active = false;
    };
  }, [mode, postalCode]);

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
        postal_code: postalCode.trim() || undefined,
        city: cityLabel.trim() || undefined,
        gstin: gstin.trim() || undefined,
        gst_regime: gstRegime,
        shop_image_url: shopImageUrl.trim() || undefined
      });
      setSession(sess);
      router.push(sess.role_name === "CUSTOMER" ? "/shop" : "/");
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
    setStatusTone("error");
    try {
      const reg = await client.mutate<
        {
          name?: string;
          email: string;
          phone: string;
          password: string;
          postal_code?: string;
          city?: string;
          address?: string;
          account_type?: string;
          tenant_code?: string;
        },
        LoginResponse & { user_id: string; tenant_code?: string; membership_status?: string }
      >(
        "/api/v1/auth/register",
        {
          name: registerRole === "CUSTOMER" ? customerFullName.trim() || undefined : undefined,
          email: identifier.trim(),
          phone: phone.trim(),
          password,
          postal_code: registerRole === "CUSTOMER" ? postalCode.trim() || undefined : undefined,
          city: registerRole === "CUSTOMER" ? cityLabel.trim() || undefined : undefined,
          address: registerRole === "CUSTOMER" ? customerAddress.trim() || undefined : undefined,
          account_type: registerRole,
          tenant_code: registerRole === "STAFF" ? tenantCode.trim() || undefined : undefined
        },
        generateIdempotencyKey("reg")
      );
      if (registerRole === "CUSTOMER" && reg.access_token) {
        const custSess = normalizeAuthSession(reg);
        setSession(custSess);
        router.push("/shop");
        return;
      }
      setStatusTone("info");
      if (reg.membership_status === "PENDING" && reg.tenant_code) {
        setStatusMsg(
          `Registered account (${reg.user_id}) and sent join request to workspace "${reg.tenant_code}". Ask your Tenant Admin to click Approve & Activate in Company & Users → Team & RBAC before signing in.`
        );
      } else {
        setStatusMsg(
          `Registered user (${reg.user_id}). Sign in to browse nearby shops or ask a Tenant Admin to add "${identifier.trim()}" to a store.`
        );
      }
      setMode("login");
    } catch (err) {
      setStatusTone("error");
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
          <button
            type="button"
            className={`kh-btn ${mode === "login" ? "" : "kh-btn-secondary"}`}
            onClick={() => {
              setMode("login");
              setStatusMsg("");
              setMfaPrompted(false);
              setWorkspaceChoices([]);
              setSetupPrompt(null);
              setPendingCashierSession(null);
            }}
          >
            Login
          </button>
          <button
            type="button"
            className={`kh-btn ${mode === "onboard" ? "" : "kh-btn-secondary"}`}
            onClick={() => {
              setMode("onboard");
              setStatusMsg("");
              setMfaPrompted(false);
              setWorkspaceChoices([]);
              setSetupPrompt(null);
              setPendingCashierSession(null);
            }}
          >
            Onboard Business
          </button>
          <button
            type="button"
            className={`kh-btn ${mode === "register" ? "" : "kh-btn-secondary"}`}
            onClick={() => {
              setMode("register");
              setStatusMsg("");
              setMfaPrompted(false);
              setWorkspaceChoices([]);
              setSetupPrompt(null);
              setPendingCashierSession(null);
            }}
          >
            Register User Only
          </button>
        </div>

        <form
          onSubmit={mode === "login" ? handleLogin : mode === "onboard" ? handleOnboard : handleRegister}
          style={{ display: "flex", flexDirection: "column", gap: 11 }}
        >
          {mode === "register" && (
            <div style={{ display: "grid", gap: 10 }}>
              <div style={{ display: "flex", gap: 6 }}>
                <button
                  type="button"
                  className={`kh-btn ${registerRole === "CUSTOMER" ? "" : "kh-btn-secondary"}`}
                  style={{ flex: 1, fontSize: 12 }}
                  onClick={() => setRegisterRole("CUSTOMER")}
                >
                  Customer (Shop Nearby)
                </button>
                <button
                  type="button"
                  className={`kh-btn ${registerRole === "STAFF" ? "" : "kh-btn-secondary"}`}
                  style={{ flex: 1, fontSize: 12 }}
                  onClick={() => setRegisterRole("STAFF")}
                >
                  Staff (Join Store)
                </button>
              </div>
              {registerRole === "CUSTOMER" && (
                <>
                  <div>
                    <label style={{ fontSize: 12, fontWeight: 600 }}>Your Full Name *</label>
                    <input
                      className="kh-input"
                      placeholder="e.g. Ananya Sharma"
                      value={customerFullName}
                      onChange={(e) => setCustomerFullName(e.target.value)}
                      required
                    />
                  </div>
                  <div>
                    <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 4, gap: 8 }}>
                      <label style={{ fontSize: 12, fontWeight: 600 }}>Your Local ZIP / PIN Code *</label>
                      <button
                        type="button"
                        className="kh-btn kh-btn-secondary"
                        style={{ padding: "3px 8px", fontSize: 11 }}
                        disabled={locBusy}
                        onClick={() => void applyDetectedLocation(true)}
                      >
                        {locBusy ? "Detecting..." : "Auto-Fill Location"}
                      </button>
                    </div>
                    <input
                      className="kh-input"
                      placeholder="e.g. 400001 (used to show shops near you)"
                      value={postalCode}
                      onChange={(e) => setPostalCode(e.target.value)}
                      required
                    />
                    {locNote && <div style={{ fontSize: 11, color: "var(--brand-primary)", marginTop: 4 }}>{locNote}</div>}
                  </div>
                  <div>
                    <label style={{ fontSize: 12, fontWeight: 600 }}>Delivery Address (optional)</label>
                    <input
                      className="kh-input"
                      placeholder="House / Flat, Street, Locality"
                      value={customerAddress}
                      onChange={(e) => setCustomerAddress(e.target.value)}
                    />
                  </div>
                </>
              )}
            </div>
          )}

          {(mode === "onboard" || (mode === "register" && registerRole === "STAFF")) && (
            <div>
              <label style={{ fontSize: 12, fontWeight: 600 }}>Workspace Tenant Code (optional)</label>
              <input
                className="kh-input"
                placeholder="e.g. sharma-traders-vawav4"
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
              <div>
                <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 4, gap: 8 }}>
                  <label style={{ fontSize: 12, fontWeight: 600 }}>Local ZIP / PIN Code *</label>
                  <button
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    style={{ padding: "3px 8px", fontSize: 11 }}
                    disabled={locBusy}
                    onClick={() => void applyDetectedLocation(true)}
                  >
                    {locBusy ? "Detecting..." : "Auto-Fill Location"}
                  </button>
                </div>
                <input
                  className="kh-input"
                  placeholder="e.g. 400001 (or click Auto-Fill Location)"
                  value={postalCode}
                  onChange={(e) => {
                    const nextPin = e.target.value;
                    setPostalCode(nextPin);
                    if (/^\d{6}$/.test(nextPin.trim())) {
                      void lookupIndianPincode(nextPin).then((loc) => {
                        if (!loc) return;
                        if (loc.stateCode) setStateCode(loc.stateCode);
                        const area = [loc.city, loc.stateName].filter(Boolean).join(", ");
                        if (area) {
                          setCityLabel(area);
                          setLocNote(`Matched PIN ${nextPin.trim()}: ${area}`);
                        }
                      });
                    }
                  }}
                  required
                />
                {locNote && (
                  <div style={{ fontSize: 11, color: "var(--brand-primary)", marginTop: 4 }}>{locNote}</div>
                )}
              </div>
              <div className="kh-form-row">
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
              <ImageUploadField
                label="Shop / Office Photo (optional — uploaded to CDN)"
                value={shopImageUrl}
                onChange={setShopImageUrl}
                onUpload={(blob) => client.uploadOnboardMedia(blob, "shop")}
              />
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
            <label style={{ fontSize: 12, fontWeight: 600 }}>{mode === "login" ? "Password *" : "Password * (8+ chars)"}</label>
            <input type="password" className="kh-input" value={password} onChange={(e) => setPassword(e.target.value)} required />
          </div>

          {(mode !== "login" || mfaPrompted) && (
            <div>
              <label style={{ fontSize: 12, fontWeight: 600 }}>TOTP MFA Code (if enabled)</label>
              <input className="kh-input" placeholder="6-digit code" value={totpCode} onChange={(e) => setTotpCode(e.target.value)} />
            </div>
          )}

          {statusMsg && (
            <div
              style={{
                fontSize: 12,
                color: statusTone === "info" ? "#166534" : "var(--brand-danger)",
                background: statusTone === "info" ? "#F0FDF4" : "#FEF2F2",
                border: `1px solid ${statusTone === "info" ? "#BBF7D0" : "#FECACA"}`,
                padding: 9,
                borderRadius: 6
              }}
            >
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

          {mode === "login" && setupPrompt && (
            <div
              style={{
                padding: 12,
                borderRadius: 8,
                background: "#F0FDFA",
                border: "1px solid var(--brand-primary)",
                display: "grid",
                gap: 10
              }}
            >
              {setupPrompt.workspaces.length > 0 && (
                <div style={{ fontSize: 12 }}>
                  <strong>Workspace Status:</strong>
                  <div style={{ display: "grid", gap: 4, marginTop: 4 }}>
                    {setupPrompt.workspaces.map((ws) => (
                      <div key={ws.tenant_id} style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 6 }}>
                        <span>
                          {ws.company_name || ws.tenant_code} ({ws.tenant_code})
                        </span>
                        <span className="kh-badge">{ws.status || "PENDING"}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {setupPrompt.reason === "PENDING_APPROVAL" && (
                <button
                  type="button"
                  className="kh-btn"
                  disabled={busy}
                  onClick={() => void loginWithTenant()}
                >
                  Check Approval &amp; Sign In
                </button>
              )}

              <button
                type="button"
                className="kh-btn"
                style={{ background: "#1D4ED8" }}
                disabled={busy}
                onClick={async () => {
                  setBusy(true);
                  try {
                    const res = await client.setupWorkspace(setupPrompt.token, {
                      action: "customer",
                      name: customerFullName.trim() || undefined,
                      postal_code: postalCode.trim() || undefined,
                      city: cityLabel.trim() || undefined,
                      address: customerAddress.trim() || undefined
                    });
                    const custSess = normalizeAuthSession(res);
                    setSession(custSess);
                    setSetupPrompt(null);
                    router.push("/shop");
                  } catch (err) {
                    setStatusTone("error");
                    setStatusMsg(err instanceof Error ? err.message : "Failed to open shop storefront");
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                Browse &amp; Order from Nearby Shops ›
              </button>

              <div style={{ display: "flex", gap: 6 }}>
                <button
                  type="button"
                  className={`kh-btn ${setupMode === "join" ? "" : "kh-btn-secondary"}`}
                  style={{ flex: 1, fontSize: 12 }}
                  onClick={() => setSetupMode("join")}
                >
                  Join Existing Store
                </button>
                <button
                  type="button"
                  className={`kh-btn ${setupMode === "onboard" ? "" : "kh-btn-secondary"}`}
                  style={{ flex: 1, fontSize: 12 }}
                  onClick={() => setSetupMode("onboard")}
                >
                  Create Your Store
                </button>
              </div>

              {setupMode === "join" ? (
                <div style={{ display: "flex", gap: 6 }}>
                  <input
                    className="kh-input"
                    placeholder="Enter Workspace Code (e.g. bko-7drgvq)"
                    value={joinCode}
                    onChange={(e) => setJoinCode(e.target.value)}
                  />
                  <button
                    type="button"
                    className="kh-btn"
                    disabled={busy || !joinCode.trim()}
                    onClick={async () => {
                      setBusy(true);
                      try {
                        const res = await client.setupWorkspace(setupPrompt.token, {
                          action: "join",
                          tenant_code: joinCode.trim()
                        });
                        setSetupPrompt((prev) =>
                          prev
                            ? {
                                ...prev,
                                reason: "PENDING_APPROVAL",
                                workspaces: [
                                  {
                                    tenant_id: res.tenant_id || "",
                                    tenant_code: res.tenant_code || joinCode.trim(),
                                    company_name: res.company_name || res.tenant_code || joinCode.trim(),
                                    user_id: "",
                                    branch_ids: ["*"],
                                    role_name: "CASHIER",
                                    status: "PENDING"
                                  }
                                ]
                              }
                            : null
                        );
                        setStatusTone("info");
                        setStatusMsg(
                          `Join request sent to "${res.company_name}" (${res.tenant_code}). Ask your Tenant Admin to click Approve & Activate in Company & Users → Team & RBAC.`
                        );
                      } catch (err) {
                        setStatusTone("error");
                        setStatusMsg(err instanceof Error ? err.message : "Failed to join workspace");
                      } finally {
                        setBusy(false);
                      }
                    }}
                  >
                    Request Join
                  </button>
                </div>
              ) : (
                <div style={{ display: "grid", gap: 8 }}>
                  <input
                    className="kh-input"
                    placeholder="Business / Store Name *"
                    value={companyName}
                    onChange={(e) => setCompanyName(e.target.value)}
                  />
                  <div style={{ display: "flex", gap: 6 }}>
                    <input
                      className="kh-input"
                      placeholder="Local ZIP / PIN Code *"
                      value={postalCode}
                      onChange={(e) => setPostalCode(e.target.value)}
                    />
                    <button
                      type="button"
                      className="kh-btn kh-btn-secondary"
                      disabled={locBusy}
                      onClick={() => void applyDetectedLocation(true)}
                    >
                      {locBusy ? "..." : "Auto-Fill"}
                    </button>
                  </div>
                  <ImageUploadField
                    label="Shop / Office Photo (optional)"
                    value={shopImageUrl}
                    onChange={setShopImageUrl}
                    onUpload={(blob) => client.uploadOnboardMedia(blob, "shop")}
                  />
                  <button
                    type="button"
                    className="kh-btn"
                    disabled={busy || !companyName.trim()}
                    onClick={async () => {
                      setBusy(true);
                      try {
                        const created = await client.setupWorkspace(setupPrompt.token, {
                          action: "onboard",
                          company_name: companyName.trim(),
                          state_code: stateCode.trim() || "27",
                          postal_code: postalCode.trim() || undefined,
                          city: cityLabel.trim() || undefined,
                          gstin: gstin.trim() || undefined,
                          gst_regime: gstRegime,
                          shop_image_url: shopImageUrl.trim() || undefined
                        });
                        setSetupPrompt(null);
                        await loginWithTenant(created.tenant_code);
                      } catch (err) {
                        setStatusTone("error");
                        setStatusMsg(err instanceof Error ? err.message : "Failed to create workspace");
                        setBusy(false);
                      }
                    }}
                  >
                    Create Store &amp; Enter Dashboard
                  </button>
                </div>
              )}
            </div>
          )}

          {mode === "login" && pendingCashierSession && branchChoices.length > 0 && (
            <div style={{ padding: 12, borderRadius: 8, background: "#F0FDFA", border: "1px solid var(--brand-primary)", display: "grid", gap: 8 }}>
              <div style={{ fontSize: 12, fontWeight: 700, color: "var(--brand-primary)" }}>
                Select Branch for Today (Valid max 1 day)
              </div>
              <select className="kh-select" value={chosenBranchId} onChange={(e) => setChosenBranchId(e.target.value)}>
                {branchChoices.map((b) => (
                  <option key={b.branch_id} value={b.branch_id}>
                    {b.name} (State {b.state_code}){b.manager_name || b.manager_email ? ` • Mgr: ${b.manager_name || b.manager_email}` : ""}
                  </option>
                ))}
              </select>
              <button
                type="button"
                className="kh-btn"
                onClick={() => {
                  const chosen = branchChoices.find((b) => b.branch_id === chosenBranchId) ?? branchChoices[0];
                  writeDailyBranchLock(pendingCashierSession, chosen);
                  setSession({ ...pendingCashierSession, branch_id: chosen.branch_id });
                  setPendingCashierSession(null);
                  router.push("/");
                }}
              >
                Confirm Branch &amp; Start Day
              </button>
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
