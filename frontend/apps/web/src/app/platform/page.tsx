"use client";

import React, { useCallback, useEffect, useState } from "react";
import { generateIdempotencyKey, type Tenant } from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

export default function PlatformPage() {
  const { api, session, setSession } = useAuth();
  const [tenants, setTenants] = useState<Tenant[]>([]);
  const [consentId, setConsentId] = useState("");
  const [targetTenantId, setTargetTenantId] = useState("");
  const [msg, setMsg] = useState("");

  const load = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const res = await api.listPlatformTenants();
      setTenants(res.tenants || []);
    } catch {
      // ignore
    }
  }, [api, session]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <ErpAppShell>
      {msg && <div className="kh-card" style={{ marginBottom: 14 }}>{msg}</div>}

      <div className="kh-card" style={{ marginBottom: 16 }}>
        <h3 style={{ marginTop: 0 }}>Platform SaaS Tenant Directory ({tenants.length})</h3>
        <table className="kh-table">
          <thead>
            <tr>
              <th>Company</th>
              <th>Code</th>
              <th>Regime</th>
              <th>Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {tenants.map((t) => (
              <tr key={t.tenant_id}>
                <td>{t.company_name}</td>
                <td>{t.tenant_code}</td>
                <td>{t.tax_profile?.gst_regime}</td>
                <td>
                  <span className="kh-badge">{t.status}</span>
                </td>
                <td>
                  <button
                    className="kh-btn kh-btn-secondary"
                    onClick={async () => {
                      const next = t.status === "SUSPENDED" ? "ACTIVE" : "SUSPENDED";
                      await api.updatePlatformTenantStatus(t.tenant_id, next, generateIdempotencyKey("pst"));
                      void load();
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
        onSubmit={async (e) => {
          e.preventDefault();
          const impSession = await api.assumeSupportSession(
            { consent_id: consentId, target_tenant_id: targetTenantId },
            generateIdempotencyKey("imp")
          );
          setSession(impSession);
          setMsg(`Switched to read-only support session for tenant ${targetTenantId}`);
        }}
      >
        <h3 style={{ marginTop: 0 }}>Assume Consent-Gated Support Session</h3>
        <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr auto", gap: 8 }}>
          <input className="kh-input" placeholder="Tenant ID" value={targetTenantId} onChange={(e) => setTargetTenantId(e.target.value)} required />
          <input className="kh-input" placeholder="Consent ID (from Tenant Admin)" value={consentId} onChange={(e) => setConsentId(e.target.value)} required />
          <button className="kh-btn" type="submit">
            Enter Support View
          </button>
        </div>
      </form>
    </ErpAppShell>
  );
}
