"use client";

import React, { useCallback, useEffect, useState } from "react";
import {
  formatPaiseINR,
  generateIdempotencyKey,
  type AgingSummary,
  type Customer,
  type KhataEntry
} from "@khata/shared-types";
import { ErpAppShell } from "../../components/ErpAppShell";
import { downloadBlob, useAuth } from "../../context/AuthContext";

export default function KhatabookPage() {
  const { api, session } = useAuth();
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [customerSearch, setCustomerSearch] = useState("");
  const [dueFilter, setDueFilter] = useState<"ALL" | "DUE" | "AT_LIMIT">("ALL");
  const [customersNextCursor, setCustomersNextCursor] = useState<string | undefined>(undefined);
  const [selected, setSelected] = useState<Customer | null>(null);
  const [entries, setEntries] = useState<KhataEntry[]>([]);
  const [entriesNextCursor, setEntriesNextCursor] = useState<string | undefined>(undefined);
  const [aging, setAging] = useState<AgingSummary | null>(null);
  const [reversingId, setReversingId] = useState<string | null>(null);
  const [reverseReason, setReverseReason] = useState("Correction / Manual reversal");
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");

  const [newName, setNewName] = useState("");
  const [newPhone, setNewPhone] = useState("");
  const [newLimitRs, setNewLimitRs] = useState("5000");

  const [entryType, setEntryType] = useState("PAYMENT_IN");
  const [paymentMode, setPaymentMode] = useState<"CASH" | "UPI" | "BANK_TRANSFER">("CASH");
  const [amountRs, setAmountRs] = useState("");
  const [note, setNote] = useState("");
  const [channel, setChannel] = useState<"WHATSAPP" | "SMS" | "EMAIL">("WHATSAPP");
  const [editingCustomer, setEditingCustomer] = useState(false);
  const [editName, setEditName] = useState("");
  const [editPhone, setEditPhone] = useState("");
  const [editGstin, setEditGstin] = useState("");
  const [editStateCode, setEditStateCode] = useState("27");
  const [editLimitRs, setEditLimitRs] = useState("0");
  const [msg, setMsg] = useState("");

  const loadCustomers = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const res = await api.listCustomers({ limit: 100 });
      setCustomers(res.customers || []);
      setCustomersNextCursor(res.next_cursor);
    } catch {
      // ignore
    }
  }, [api, session]);

  const loadLedger = useCallback(
    async (c: Customer) => {
      setSelected(c);
      try {
        const res = await api.getCustomerLedger(c.customer_id, {
          from: fromDate || undefined,
          to: toDate || undefined,
          limit: 100
        });
        setEntries(res.entries || []);
        setEntriesNextCursor(res.next_cursor);
        setAging(res.aging || null);
        if (res.customer) setSelected(res.customer);
      } catch {
        setEntries([]);
        setEntriesNextCursor(undefined);
        setAging(null);
      }
    },
    [api, fromDate, toDate]
  );

  useEffect(() => {
    void loadCustomers();
  }, [loadCustomers]);

  useEffect(() => {
    if (customers.length === 0 || selected) return;
    const requestedId =
      typeof window !== "undefined" ? new URLSearchParams(window.location.search).get("customer_id") : null;
    const target = (requestedId && customers.find((c) => c.customer_id === requestedId)) || customers[0];
    if (target) {
      void loadLedger(target);
    }
  }, [customers, selected, loadLedger]);

  async function handleCreateCustomer(e: React.FormEvent) {
    e.preventDefault();
    try {
      const created = await api.createCustomer(
        {
          name: newName,
          phone: newPhone,
          credit_limit_paise: Math.round(Number(newLimitRs || 0) * 100)
        },
        generateIdempotencyKey("cust")
      );
      setNewName("");
      setNewPhone("");
      setMsg(`Created customer ${created.name}`);
      void loadCustomers();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to create customer");
    }
  }

  async function handlePostEntry(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) return;
    try {
      const isDebit = entryType === "POS_SALE";
      await api.postKhataEntry(
        {
          customer_id: selected.customer_id,
          direction: isDebit ? "DEBIT" : "CREDIT",
          source_type: entryType,
          amount_paise: Math.round(Number(amountRs) * 100),
          payment_mode: entryType === "PAYMENT_IN" ? paymentMode : undefined,
          notes: note
        },
        generateIdempotencyKey("kha")
      );
      setAmountRs("");
      setNote("");
      setMsg("Ledger entry posted.");
      await loadCustomers();
      await loadLedger(selected);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to post entry");
    }
  }

  async function handleDownloadStatement() {
    if (!selected) return;
    const qs = new URLSearchParams();
    if (fromDate) qs.set("from", fromDate);
    if (toDate) qs.set("to", toDate);
    const blob = await api.downloadBlob(`/api/v1/khatabook/customers/${selected.customer_id}/statement.pdf?${qs.toString()}`);
    downloadBlob(blob, `statement-${selected.name}.pdf`);
  }

  function openCustomerEdit(c: Customer) {
    setEditName(c.name);
    setEditPhone(c.phone);
    setEditGstin(c.gstin || "");
    setEditStateCode(c.state_code || "27");
    setEditLimitRs(String((c.credit_limit_paise || 0) / 100));
    setEditingCustomer(true);
  }

  async function handleSaveCustomerEdit(e: React.FormEvent) {
    e.preventDefault();
    if (!selected) return;
    try {
      const updated = await api.updateCustomer(
        selected.customer_id,
        {
          name: editName.trim(),
          phone: editPhone.trim(),
          gstin: editGstin.trim() || undefined,
          state_code: editStateCode.trim() || undefined,
          credit_limit_paise: Math.round(Math.max(0, Number(editLimitRs || 0)) * 100)
        },
        generateIdempotencyKey("custupd")
      );
      setSelected(updated);
      setEditingCustomer(false);
      setMsg(`Updated customer ${updated.name}`);
      void loadCustomers();
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Failed to update customer");
    }
  }

  async function handleSendReminder() {
    if (!selected) return;
    try {
      await api.sendReminder(
        {
          channel,
          recipient: selected.phone,
          customer_id: selected.customer_id,
          message: `Reminder: Your outstanding Khata balance is ${formatPaiseINR(selected.current_balance_paise)}.`
        },
        generateIdempotencyKey("rem")
      );
      setMsg(`${channel} reminder queued for ${selected.name}`);
    } catch (err) {
      setMsg(err instanceof Error ? err.message : "Reminder failed");
    }
  }

  return (
    <ErpAppShell>
      {msg && <div className="kh-card" style={{ marginBottom: 14 }}>{msg}</div>}

      <div className="kh-grid-2">
        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>Customers</h3>
          <form onSubmit={handleCreateCustomer} className="kh-form-row" style={{ marginBottom: 12 }}>
            <input className="kh-input" placeholder="Name" value={newName} onChange={(e) => setNewName(e.target.value)} required />
            <input className="kh-input" placeholder="Phone" value={newPhone} onChange={(e) => setNewPhone(e.target.value)} required />
            <input className="kh-input" placeholder="Limit Rs" value={newLimitRs} onChange={(e) => setNewLimitRs(e.target.value)} />
            <button className="kh-btn" type="submit">
              + Add
            </button>
          </form>

          <div style={{ display: "flex", gap: 6, marginBottom: 10, flexWrap: "wrap" }}>
            <input
              className="kh-input"
              style={{ flex: 1, minWidth: 160 }}
              placeholder="Search customer by name or phone..."
              value={customerSearch}
              onChange={(e) => setCustomerSearch(e.target.value)}
            />
            {[
              { id: "ALL" as const, label: `All (${customers.length})` },
              { id: "DUE" as const, label: `With Due (${customers.filter((c) => c.current_balance_paise > 0).length})` },
              {
                id: "AT_LIMIT" as const,
                label: `At / Over Limit (${customers.filter((c) => c.credit_limit_paise > 0 && c.current_balance_paise >= c.credit_limit_paise).length})`
              }
            ].map((f) => (
              <button
                key={f.id}
                type="button"
                className={`kh-btn ${dueFilter === f.id ? "" : "kh-btn-secondary"}`}
                style={{ padding: "5px 10px", fontSize: 11 }}
                onClick={() => setDueFilter(f.id)}
              >
                {f.label}
              </button>
            ))}
          </div>

          <table className="kh-table">
            <thead>
              <tr>
                <th>Customer</th>
                <th>Due Balance</th>
                <th>Limit</th>
              </tr>
            </thead>
            <tbody>
              {customers
                .filter((c) => {
                  if (dueFilter === "DUE" && c.current_balance_paise <= 0) return false;
                  if (dueFilter === "AT_LIMIT" && !(c.credit_limit_paise > 0 && c.current_balance_paise >= c.credit_limit_paise)) return false;
                  const s = customerSearch.trim().toLowerCase();
                  if (!s) return true;
                  return c.name.toLowerCase().includes(s) || c.phone.toLowerCase().includes(s);
                })
                .map((c) => (
                <tr key={c.customer_id} style={{ cursor: "pointer" }} onClick={() => void loadLedger(c)}>
                  <td>
                    <div style={{ fontWeight: 600 }}>{c.name}</div>
                    <div style={{ fontSize: 11, color: "var(--brand-muted)" }}>{c.phone}</div>
                  </td>
                  <td style={{ fontWeight: 600 }}>{formatPaiseINR(c.current_balance_paise)}</td>
                  <td>{formatPaiseINR(c.credit_limit_paise)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {customersNextCursor && (
            <div style={{ marginTop: 10 }}>
              <button
                type="button"
                className="kh-btn kh-btn-secondary"
                onClick={async () => {
                  const more = await api.listCustomers({ limit: 100, cursor: customersNextCursor });
                  setCustomers((prev) => [...prev, ...(more.customers || [])]);
                  setCustomersNextCursor(more.next_cursor);
                }}
              >
                Load More Customers
              </button>
            </div>
          )}
        </div>

        <div className="kh-card">
          <h3 style={{ marginTop: 0 }}>
            {selected ? `Ledger: ${selected.name} (${formatPaiseINR(selected.current_balance_paise)})` : "Select a customer"}
          </h3>

          {selected && (
            <>
              <div style={{ display: "flex", gap: 8, marginBottom: 12, flexWrap: "wrap" }}>
                <input type="date" className="kh-input" style={{ width: 145 }} value={fromDate} onChange={(e) => setFromDate(e.target.value)} />
                <input type="date" className="kh-input" style={{ width: 145 }} value={toDate} onChange={(e) => setToDate(e.target.value)} />
                <button className="kh-btn kh-btn-secondary" onClick={() => void loadLedger(selected)}>
                  Filter
                </button>
                <button className="kh-btn kh-btn-secondary" onClick={() => void handleDownloadStatement()}>
                  Statement PDF
                </button>
                <button className="kh-btn kh-btn-secondary" onClick={() => openCustomerEdit(selected)}>
                  Edit Customer
                </button>
                <select className="kh-select" style={{ width: 120 }} value={channel} onChange={(e) => setChannel(e.target.value as "WHATSAPP" | "SMS" | "EMAIL")}>
                  <option value="WHATSAPP">WhatsApp</option>
                  <option value="SMS">SMS</option>
                  <option value="EMAIL">Email</option>
                </select>
                <button className="kh-btn" onClick={() => void handleSendReminder()}>
                  Remind
                </button>
              </div>

              {editingCustomer && (
                <form
                  onSubmit={handleSaveCustomerEdit}
                  style={{
                    padding: 12,
                    borderRadius: 8,
                    background: "var(--brand-surface)",
                    border: "1px solid var(--brand-border)",
                    marginBottom: 12,
                    display: "grid",
                    gap: 8
                  }}
                >
                  <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                    <strong style={{ fontSize: 13 }}>Edit Customer Details</strong>
                    <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setEditingCustomer(false)}>
                      ×
                    </button>
                  </div>
                  <div className="kh-form-2" style={{ gap: 8 }}>
                    <input className="kh-input" placeholder="Name" value={editName} onChange={(e) => setEditName(e.target.value)} required />
                    <input className="kh-input" placeholder="Phone" value={editPhone} onChange={(e) => setEditPhone(e.target.value)} required />
                    <input className="kh-input" placeholder="GSTIN (optional)" value={editGstin} onChange={(e) => setEditGstin(e.target.value)} />
                    <input className="kh-input" placeholder="State Code" value={editStateCode} onChange={(e) => setEditStateCode(e.target.value)} />
                    <input
                      type="number"
                      min="0"
                      step="1"
                      className="kh-input"
                      placeholder="Credit Limit Rs"
                      value={editLimitRs}
                      onChange={(e) => setEditLimitRs(e.target.value)}
                    />
                  </div>
                  <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
                    <button type="button" className="kh-btn kh-btn-secondary" onClick={() => setEditingCustomer(false)}>
                      Cancel
                    </button>
                    <button type="submit" className="kh-btn">
                      Save Customer
                    </button>
                  </div>
                </form>
              )}

              {aging && (
                <div
                  style={{
                    display: "grid",
                    gridTemplateColumns: "repeat(auto-fit, minmax(110px, 1fr))",
                    gap: 8,
                    padding: 10,
                    background: "var(--brand-surface)",
                    borderRadius: 8,
                    border: "1px solid var(--brand-border)",
                    marginBottom: 12,
                    fontSize: 12
                  }}
                >
                  <div>
                    <div style={{ color: "var(--brand-muted)" }}>0–15 Days</div>
                    <strong>{formatPaiseINR(aging.bucket_0_15_paise)}</strong>
                  </div>
                  <div>
                    <div style={{ color: "var(--brand-muted)" }}>16–30 Days</div>
                    <strong>{formatPaiseINR(aging.bucket_16_30_paise)}</strong>
                  </div>
                  <div>
                    <div style={{ color: "var(--brand-muted)" }}>31–60 Days</div>
                    <strong>{formatPaiseINR(aging.bucket_31_60_paise)}</strong>
                  </div>
                  <div>
                    <div style={{ color: "var(--brand-muted)" }}>60+ Days</div>
                    <strong style={{ color: aging.bucket_60_plus_paise > 0 ? "var(--brand-danger)" : undefined }}>
                      {formatPaiseINR(aging.bucket_60_plus_paise)}
                    </strong>
                  </div>
                  {aging.advance_credit_paise > 0 && (
                    <div>
                      <div style={{ color: "var(--brand-muted)" }}>Advance Credit</div>
                      <strong style={{ color: "var(--brand-success)" }}>{formatPaiseINR(aging.advance_credit_paise)}</strong>
                    </div>
                  )}
                </div>
              )}

              <form onSubmit={handlePostEntry} className="kh-form-row" style={{ marginBottom: 12 }}>
                <select className="kh-select" value={entryType} onChange={(e) => setEntryType(e.target.value)}>
                  <option value="PAYMENT_IN">PAYMENT_IN (Credit)</option>
                  <option value="POS_SALE">POS_SALE (Debit)</option>
                  <option value="DISCOUNT_ADJ">DISCOUNT_ADJ (Credit)</option>
                </select>
                {entryType === "PAYMENT_IN" && (
                  <select className="kh-select" value={paymentMode} onChange={(e) => setPaymentMode(e.target.value as "CASH" | "UPI" | "BANK_TRANSFER")}>
                    <option value="CASH">Cash Drawer</option>
                    <option value="UPI">UPI</option>
                    <option value="BANK_TRANSFER">Bank Transfer</option>
                  </select>
                )}
                <input className="kh-input" placeholder="Amount Rs" value={amountRs} onChange={(e) => setAmountRs(e.target.value)} required />
                {selected.current_balance_paise > 0 && entryType === "PAYMENT_IN" && (
                  <button
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    title="Auto-fill full outstanding customer balance"
                    onClick={() => setAmountRs((selected.current_balance_paise / 100).toFixed(2))}
                  >
                    Settle Full ({formatPaiseINR(selected.current_balance_paise)})
                  </button>
                )}
                <input className="kh-input" placeholder="Note" value={note} onChange={(e) => setNote(e.target.value)} />
                <button className="kh-btn" type="submit">
                  Post
                </button>
              </form>

              <table className="kh-table">
                <thead>
                  <tr>
                    <th>Entry #</th>
                    <th>Type</th>
                    <th>Amount</th>
                    <th>Balance After</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {entries.map((en) => (
                    <tr key={en.entry_id}>
                      <td>{en.doc_number || en.entry_id}</td>
                      <td>
                        <span className="kh-badge">{en.source_type} ({en.direction})</span>
                      </td>
                      <td>{formatPaiseINR(en.amount_paise)}</td>
                      <td>{formatPaiseINR(en.running_balance_paise)}</td>
                      <td>
                        {en.source_type !== "REVERSAL" && !en.reversal_of_entry_id ? (
                          reversingId === en.entry_id ? (
                            <div style={{ display: "flex", gap: 6, alignItems: "center" }}>
                              <input
                                className="kh-input"
                                style={{ width: 150 }}
                                value={reverseReason}
                                onChange={(e) => setReverseReason(e.target.value)}
                                placeholder="Reason"
                              />
                              <button
                                className="kh-btn kh-btn-danger"
                                onClick={async () => {
                                  try {
                                    await api.reverseKhataEntry(
                                      en.entry_id,
                                      reverseReason.trim() || "Manual reversal",
                                      generateIdempotencyKey("rev")
                                    );
                                    setReversingId(null);
                                    setMsg(`Reversed ledger entry ${en.doc_number || en.entry_id}`);
                                    await loadCustomers();
                                    await loadLedger(selected);
                                  } catch (err) {
                                    setMsg(err instanceof Error ? err.message : "Reversal failed");
                                  }
                                }}
                              >
                                Confirm
                              </button>
                              <button className="kh-btn kh-btn-secondary" onClick={() => setReversingId(null)}>
                                ×
                              </button>
                            </div>
                          ) : (
                            <button
                              className="kh-btn kh-btn-secondary"
                              onClick={() => {
                                setReverseReason("Correction / Manual reversal");
                                setReversingId(en.entry_id);
                              }}
                            >
                              Reverse
                            </button>
                          )
                        ) : (
                          <span style={{ fontSize: 11, color: "var(--brand-muted)" }}>Reversal</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {entriesNextCursor && (
                <div style={{ marginTop: 10 }}>
                  <button
                    type="button"
                    className="kh-btn kh-btn-secondary"
                    onClick={async () => {
                      const more = await api.getCustomerLedger(selected.customer_id, {
                        from: fromDate || undefined,
                        to: toDate || undefined,
                        limit: 100,
                        cursor: entriesNextCursor
                      });
                      setEntries((prev) => [...prev, ...(more.entries || [])]);
                      setEntriesNextCursor(more.next_cursor);
                    }}
                  >
                    Load More Entries
                  </button>
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </ErpAppShell>
  );
}
