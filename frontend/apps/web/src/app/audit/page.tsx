"use client";

import React, { useCallback, useEffect, useState } from "react";
import type { AuditEvent, NotificationReceipt } from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { useAuth } from "../../context/AuthContext";

export default function AuditPage() {
  const { api, session } = useAuth();
  const [events, setEvents] = useState<AuditEvent[]>([]);
  const [eventsNextCursor, setEventsNextCursor] = useState<string | undefined>(undefined);
  const [notifications, setNotifications] = useState<NotificationReceipt[]>([]);
  const [notifNextCursor, setNotifNextCursor] = useState<string | undefined>(undefined);
  const [entityTypeFilter, setEntityTypeFilter] = useState("");
  const [txnFilter, setTxnFilter] = useState("");
  const [debouncedTxnFilter, setDebouncedTxnFilter] = useState("");
  const [inspectEvent, setInspectEvent] = useState<AuditEvent | null>(null);
  const [verifyMsg, setVerifyMsg] = useState("");
  const [archiveBusy, setArchiveBusy] = useState(false);

  useEffect(() => {
    if (typeof window === "undefined") return;
    const sp = new URLSearchParams(window.location.search);
    const et = sp.get("entity_type");
    const tx = sp.get("txn_id");
    if (et) setEntityTypeFilter(et);
    if (tx) {
      setTxnFilter(tx);
      setDebouncedTxnFilter(tx);
    }
  }, []);

  useEffect(() => {
    const t = window.setTimeout(() => setDebouncedTxnFilter(txnFilter), 300);
    return () => window.clearTimeout(t);
  }, [txnFilter]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setInspectEvent(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const load = useCallback(async () => {
    if (!session?.access_token) return;
    const [eRes, nRes] = await Promise.allSettled([
      api.listAuditEvents({ entity_type: entityTypeFilter || undefined, txn_id: debouncedTxnFilter || undefined, limit: 100 }),
      api.listNotifications({ limit: 100 })
    ]);
    if (eRes.status === "fulfilled") {
      setEvents(eRes.value.events || []);
      setEventsNextCursor(eRes.value.next_cursor);
    }
    if (nRes.status === "fulfilled") {
      setNotifications(nRes.value.notifications || []);
      setNotifNextCursor(nRes.value.next_cursor);
    }
  }, [api, session, entityTypeFilter, debouncedTxnFilter]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <ErpAppShell>
      <div className="kh-card" style={{ marginBottom: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10, flexWrap: "wrap", marginBottom: 12 }}>
          <h3 style={{ margin: 0 }}>Immutable Hash-Chain Audit Trail</h3>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            <select
              className="kh-select"
              style={{ width: 175 }}
              value={entityTypeFilter}
              onChange={(e) => setEntityTypeFilter(e.target.value)}
            >
              <option value="">All Entity Types</option>
              <option value="sales_invoice">sales_invoice</option>
              <option value="sales_return">sales_return</option>
              <option value="cash_shift">cash_shift</option>
              <option value="customer_order">customer_order</option>
              <option value="item">item</option>
              <option value="purchase_bill">purchase_bill</option>
              <option value="supplier">supplier</option>
              <option value="customer">customer</option>
              <option value="khata_entry">khata_entry</option>
              <option value="expense">expense</option>
              <option value="daily_eod_snapshot">daily_eod_snapshot</option>
              <option value="user">user</option>
              <option value="membership">membership</option>
              <option value="role">role</option>
              <option value="support_consent">support_consent</option>
            </select>
            <input
              className="kh-input"
              style={{ width: 200 }}
              placeholder="Filter by Txn ID"
              value={txnFilter}
              onChange={(e) => setTxnFilter(e.target.value)}
            />
            <button
              className="kh-btn"
              onClick={async () => {
                try {
                  const res = await api.verifyAuditChain();
                  setVerifyMsg(res.valid ? `Valid chain verified (${res.checked} records).` : `Tamper detected: ${res.error}`);
                } catch (err) {
                  setVerifyMsg(err instanceof Error ? err.message : "Chain verification failed");
                }
              }}
            >
              Verify Hash Chain
            </button>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              disabled={archiveBusy}
              onClick={async () => {
                setArchiveBusy(true);
                try {
                  const res = await api.archiveAuditEvents();
                  setVerifyMsg(`Archived ${res.archived_events} verified audit record(s) to WORM storage: ${res.archive_uri}`);
                } catch (err) {
                  setVerifyMsg(err instanceof Error ? err.message : "WORM archive failed (bucket may not be configured)");
                } finally {
                  setArchiveBusy(false);
                }
              }}
            >
              {archiveBusy ? "Archiving..." : "Archive to WORM"}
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
              <th>Details / Failure Traceback</th>
              <th>Txn / Trace</th>
              <th>Hash</th>
            </tr>
          </thead>
          <tbody>
            {events.map((e) => {
              const after = (e.after_state || {}) as Record<string, unknown>;
              const detailBits = [
                after.payment_status ? `status=${String(after.payment_status)}` : "",
                after.error_source ? `source=${String(after.error_source)}` : "",
                after.error_reason ? `reason=${String(after.error_reason)}` : "",
                after.error_description ? String(after.error_description) : "",
                after.payment_id ? `pay_id=${String(after.payment_id)}` : ""
              ].filter(Boolean);
              return (
                <tr key={e.audit_id}>
                  <td>{e.timestamp_utc}</td>
                  <td>
                    <span className="kh-badge">{e.action}</span>
                  </td>
                  <td>
                    {e.entity_type} / {e.entity_id}
                  </td>
                  <td style={{ fontSize: 11, maxWidth: 280, whiteSpace: "pre-wrap" }}>
                    <div>{detailBits.length > 0 ? detailBits.join(" • ") : `actor: ${e.actor_id}`}</div>
                    <button
                      type="button"
                      className="kh-btn kh-btn-secondary"
                      style={{ marginTop: 4, padding: "2px 8px", fontSize: 10 }}
                      onClick={() => setInspectEvent(e)}
                    >
                      Inspect JSON
                    </button>
                  </td>
                  <td style={{ fontSize: 11 }}>{e.txn_id || e.trace_id}</td>
                  <td style={{ fontFamily: "monospace", fontSize: 11 }}>{e.integrity_hash.slice(0, 14)}...</td>
                </tr>
              );
            })}
          </tbody>
        </table>
        {eventsNextCursor && (
          <div style={{ marginTop: 10 }}>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              onClick={async () => {
                const more = await api.listAuditEvents({
                  entity_type: entityTypeFilter || undefined,
                  txn_id: debouncedTxnFilter || undefined,
                  limit: 100,
                  cursor: eventsNextCursor
                });
                setEvents((prev) => [...prev, ...(more.events || [])]);
                setEventsNextCursor(more.next_cursor);
              }}
            >
              Load More Audit Events
            </button>
          </div>
        )}
      </div>

      {inspectEvent && (
        <div className="no-print kh-modal-backdrop" onClick={() => setInspectEvent(null)}>
          <div
            role="dialog"
            aria-modal="true"
            aria-label="Audit Event Payload Inspector"
            className="kh-card"
            onClick={(e) => e.stopPropagation()}
            style={{ width: "100%", maxWidth: 640, maxHeight: "86vh", overflowY: "auto", padding: 20 }}
          >
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 10 }}>
              <h3 style={{ margin: 0 }}>{inspectEvent.action} — {inspectEvent.entity_type}</h3>
              <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setInspectEvent(null)}>
                Close
              </button>
            </div>
            <div style={{ fontSize: 12, color: "var(--brand-muted)", marginBottom: 10 }}>
              Txn: <code>{inspectEvent.txn_id || "—"}</code> • Trace: <code>{inspectEvent.trace_id || "—"}</code> • Actor: <code>{inspectEvent.actor_id}</code>
            </div>
            <div style={{ display: "grid", gap: 10 }}>
              <div>
                <strong style={{ fontSize: 12 }}>After State / Failure Traceback</strong>
                <pre style={{ margin: "4px 0 0", padding: 10, borderRadius: 8, background: "#0F172A", color: "#F8FAFC", fontSize: 11, overflowX: "auto" }}>
                  {JSON.stringify(inspectEvent.after_state || {}, null, 2)}
                </pre>
              </div>
              {Boolean(inspectEvent.before_state) && (
                <div>
                  <strong style={{ fontSize: 12 }}>Before State</strong>
                  <pre style={{ margin: "4px 0 0", padding: 10, borderRadius: 8, background: "#F8FAFC", fontSize: 11, overflowX: "auto", border: "1px solid var(--brand-border)" }}>
                    {JSON.stringify(inspectEvent.before_state, null, 2)}
                  </pre>
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      <div className="kh-card">
        <h3 style={{ marginTop: 0 }}>Dispatched Reminders &amp; Notifications ({notifications.length})</h3>
        <table className="kh-table">
          <thead>
            <tr>
              <th>Channel</th>
              <th>Recipient</th>
              <th>Message</th>
              <th>Status</th>
              <th>Sent At</th>
            </tr>
          </thead>
          <tbody>
            {notifications.map((n) => (
              <tr key={n.notification_id}>
                <td>{n.channel}</td>
                <td>{n.recipient}</td>
                <td style={{ maxWidth: 360, whiteSpace: "pre-wrap", fontSize: 12 }}>{n.message || "—"}</td>
                <td>
                  <span className="kh-badge">{n.status}</span>
                </td>
                <td>{n.sent_at}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {notifNextCursor && (
          <div style={{ marginTop: 10 }}>
            <button
              type="button"
              className="kh-btn kh-btn-secondary"
              onClick={async () => {
                const more = await api.listNotifications({ limit: 100, cursor: notifNextCursor });
                setNotifications((prev) => [...prev, ...(more.notifications || [])]);
                setNotifNextCursor(more.next_cursor);
              }}
            >
              Load More Notifications
            </button>
          </div>
        )}
      </div>
    </ErpAppShell>
  );
}
