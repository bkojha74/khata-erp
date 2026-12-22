"use client";

import React, { useState } from "react";
import { generateIdempotencyKey, type Customer } from "@khata/shared-types";
import { useAuth } from "../context/AuthContext";

interface QuickCustomerModalProps {
  open: boolean;
  onClose: () => void;
  onCreated: (customer: Customer) => void;
}

export function QuickCustomerModal({ open, onClose, onCreated }: QuickCustomerModalProps) {
  const { api, taxProfile } = useAuth();
  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [creditLimitRs, setCreditLimitRs] = useState("5000");
  const [gstin, setGstin] = useState("");
  const [stateCode, setStateCode] = useState(taxProfile?.state_code || "27");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  if (!open) return null;

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr("");
    try {
      const created = await api.createCustomer(
        {
          name: name.trim(),
          phone: phone.trim(),
          gstin: gstin.trim() || undefined,
          state_code: stateCode.trim() || taxProfile?.state_code || "27",
          credit_limit_paise: Math.round(Math.max(0, Number(creditLimitRs || 0)) * 100)
        },
        generateIdempotencyKey("qcust")
      );
      setName("");
      setPhone("");
      setGstin("");
      setCreditLimitRs("5000");
      onCreated(created);
      onClose();
    } catch (error) {
      setErr(error instanceof Error ? error.message : "Failed to create customer");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div
      className="no-print"
      style={{
        position: "fixed",
        inset: 0,
        background: "rgba(15, 23, 42, 0.55)",
        display: "grid",
        placeItems: "center",
        padding: 16,
        zIndex: 95
      }}
    >
      <form
        onSubmit={handleSubmit}
        className="kh-card"
        style={{ width: "100%", maxWidth: 440, padding: 20, boxShadow: "0 20px 44px rgba(0,0,0,0.28)" }}
      >
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
          <h3 style={{ margin: 0 }}>Add Customer Instantly</h3>
          <button type="button" className="kh-btn kh-btn-secondary" onClick={onClose}>
            ×
          </button>
        </div>

        {err && (
          <div style={{ padding: 8, borderRadius: 6, background: "#FEF2F2", color: "#B91C1C", fontSize: 12, marginBottom: 10 }}>
            {err}
          </div>
        )}

        <div style={{ display: "grid", gap: 10 }}>
          <div>
            <label style={{ fontSize: 11, fontWeight: 600 }}>Customer Name *</label>
            <input
              className="kh-input"
              placeholder="e.g. Ramesh Traders / Anita"
              value={name}
              onChange={(e) => setName(e.target.value)}
              required
            />
          </div>
          <div className="kh-form-2">
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Phone Number *</label>
              <input
                className="kh-input"
                placeholder="10-digit mobile"
                value={phone}
                onChange={(e) => setPhone(e.target.value)}
                required
              />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>Khata Credit Limit (INR)</label>
              <input
                type="number"
                min="0"
                step="100"
                className="kh-input"
                value={creditLimitRs}
                onChange={(e) => setCreditLimitRs(e.target.value)}
              />
            </div>
          </div>
          <div className="kh-form-2">
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>GSTIN (optional)</label>
              <input
                className="kh-input"
                placeholder="27ABCDE1234F1Z5"
                value={gstin}
                onChange={(e) => setGstin(e.target.value)}
              />
            </div>
            <div>
              <label style={{ fontSize: 11, fontWeight: 600 }}>State Code</label>
              <input
                className="kh-input"
                placeholder="27"
                value={stateCode}
                onChange={(e) => setStateCode(e.target.value)}
              />
            </div>
          </div>
        </div>

        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 14 }}>
          <button type="button" className="kh-btn kh-btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="kh-btn" disabled={busy}>
            {busy ? "Adding..." : "Save & Select Customer"}
          </button>
        </div>
      </form>
    </div>
  );
}
