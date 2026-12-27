"use client";

import React, { useState } from "react";
import { generateIdempotencyKey } from "@khata/shared-types";
import { useAuth } from "../context/AuthContext";

export function MfaEnrollmentCard({
  description,
  onMessage
}: {
  description?: string;
  onMessage?: (msg: string) => void;
}) {
  const { api, session } = useAuth();
  const [mfaSecret, setMfaSecret] = useState("");
  const [mfaUri, setMfaUri] = useState("");
  const [mfaCode, setMfaCode] = useState("");
  const [busy, setBusy] = useState(false);

  return (
    <div style={{ display: "grid", gap: 10 }}>
      <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, flexWrap: "wrap" }}>
        <p style={{ fontSize: 12, color: "var(--brand-muted)", margin: 0 }}>
          {description ||
            "Protect your account with a 6-digit authenticator code (Google Authenticator, Authy, or Microsoft Authenticator)."}
        </p>
        <button
          type="button"
          className="kh-btn kh-btn-secondary"
          disabled={!session?.access_token || busy}
          onClick={async () => {
            setBusy(true);
            try {
              const res = await api.enrollMfa(generateIdempotencyKey("mfa"));
              setMfaSecret(res.secret);
              setMfaUri(res.otpauth_uri);
              onMessage?.("TOTP secret generated. Add it to your authenticator app, then verify with a 6-digit code.");
            } catch (err) {
              onMessage?.(err instanceof Error ? err.message : "Failed to initialize MFA enrollment");
            } finally {
              setBusy(false);
            }
          }}
        >
          {mfaSecret ? "Reset TOTP Secret" : "Enroll / Generate TOTP 2FA"}
        </button>
      </div>

      {mfaSecret && (
        <div style={{ padding: 10, background: "var(--brand-surface)", borderRadius: 8, fontSize: 12, display: "grid", gap: 8 }}>
          <div>
            <strong>Manual Setup Key:</strong> <code>{mfaSecret}</code>
          </div>
          {mfaUri && (
            <div style={{ wordBreak: "break-all", fontSize: 11, color: "var(--brand-muted)" }}>
              <strong>OTPAuth URI:</strong> {mfaUri}
            </div>
          )}
          <form
            className="kh-form-row"
            onSubmit={async (e) => {
              e.preventDefault();
              setBusy(true);
              try {
                await api.verifyMfa(mfaCode.trim(), generateIdempotencyKey("mfav"));
                setMfaSecret("");
                setMfaUri("");
                setMfaCode("");
                onMessage?.("Two-factor authentication (TOTP MFA) verified and enabled on your account.");
              } catch (err) {
                onMessage?.(err instanceof Error ? err.message : "Invalid TOTP verification code");
              } finally {
                setBusy(false);
              }
            }}
          >
            <input
              className="kh-input"
              style={{ maxWidth: 180 }}
              placeholder="Enter 6-digit TOTP code"
              value={mfaCode}
              onChange={(e) => setMfaCode(e.target.value)}
              required
            />
            <button type="submit" className="kh-btn" disabled={busy}>
              {busy ? "Verifying..." : "Verify & Enable"}
            </button>
          </form>
        </div>
      )}
    </div>
  );
}
