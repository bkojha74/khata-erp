"use client";

import React, { useCallback, useEffect, useState } from "react";
import type { AuditEvent, NotificationReceipt } from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

export default function AuditPage() {
  const { api, session } = useAuth();
  const [events, setEvents] = useState<AuditEvent[]>([]);
  const [notifications, setNotifications] = useState<NotificationReceipt[]>([]);
  const [txnFilter, setTxnFilter] = useState("");
  const [verifyMsg, setVerifyMsg] = useState("");

  const load = useCallback(async () => {
    if (!session?.access_token) return;
    const [eRes, nRes] = await Promise.allSettled([
      api.listAuditEvents({ txn_id: txnFilter || undefined }),
      api.listNotifications()
    ]);
    if (eRes.status === "fulfilled") setEvents(eRes.value.events || []);
    if (nRes.status === "fulfilled") setNotifications(nRes.value.notifications || []);
  }, [api, session, txnFilter]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <ErpAppShell>
      <div className="kh-card" style={{ marginBottom: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, flexWrap: "wrap", marginBottom: 12 }}>
          <h3 style={{ margin: 0 }}>Immutable Hash-Chain Audit Trail</h3>
          <div style={{ display: "flex", gap: 8 }}>
            <input
              className="kh-input"
              style={{ width: 220 }}
              placeholder="Filter by Txn ID"
              value={txnFilter}
              onChange={(e) => setTxnFilter(e.target.value)}
            />
            <button
              className="kh-btn"
              onClick={async () => {
                const res = await api.verifyAuditChain();
                setVerifyMsg(res.valid ? `Valid chain verified (${res.checked} records).` : `Tamper detected: ${res.error}`);
              }}
            >
              Verify Hash Chain
            </button>
          </div>
        </div>
        {verifyMsg && <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 10 }}>{verifyMsg}</div>}
        <table className="kh-table">
          <thead>
            <tr>
              <th>Time</th>
              <th>Action</th>
              <th>Entity</th>
              <th>Txn / Trace</th>
              <th>Hash</th>
            </tr>
          </thead>
          <tbody>
            {events.map((e) => (
              <tr key={e.audit_id}>
                <td>{e.timestamp_utc}</td>
                <td>
                  <span className="kh-badge">{e.action}</span>
                </td>
                <td>
                  {e.entity_type} / {e.entity_id}
                </td>
                <td style={{ fontSize: 11 }}>{e.txn_id || e.trace_id}</td>
                <td style={{ fontFamily: "monospace", fontSize: 11 }}>{e.integrity_hash.slice(0, 14)}...</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Dispatched Reminders &amp; Notifications ({notifications.length})</h3>
        <table className="kh-table">
          <thead>
            <tr>
              <th>Channel</th>
              <th>Recipient</th>
              <th>Status</th>
              <th>Sent At</th>
            </tr>
          </thead>
          <tbody>
            {notifications.map((n) => (
              <tr key={n.notification_id}>
                <td>{n.channel}</td>
                <td>{n.recipient}</td>
                <td>
                  <span className="kh-badge">{n.status}</span>
                </td>
                <td>{n.sent_at}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </ErpAppShell>
  );
}
