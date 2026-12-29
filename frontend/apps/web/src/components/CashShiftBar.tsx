"use client";

import React, { useEffect, useState } from "react";
import { formatPaiseINR, generateIdempotencyKey, type CashShift } from "@khata/shared-types";
import type { ErpApiClient } from "@khata/api-client";

export function CashShiftBar({
  api,
  shifts,
  onShiftsChange,
  onMessage
}: {
  api: ErpApiClient;
  shifts: CashShift[];
  onShiftsChange: React.Dispatch<React.SetStateAction<CashShift[]>>;
  onMessage: (msg: string) => void;
}) {
  const [openingFloat, setOpeningFloat] = useState("1000");
  const [countedCash, setCountedCash] = useState("");
  const [busy, setBusy] = useState(false);

  const openShift = shifts.find((s) => s.status === "OPEN");

  useEffect(() => {
    if (openShift) {
      setCountedCash(((openShift.expected_cash_paise || 0) / 100).toFixed(2));
    } else {
      setCountedCash("");
    }
  }, [openShift?.shift_id, openShift?.expected_cash_paise]);

  async function handleOpenShift() {
    const val = Number(openingFloat);
    if (!Number.isFinite(val) || val < 0) {
      onMessage("Enter a valid non-negative opening float in INR.");
      return;
    }
    setBusy(true);
    try {
      const opened = await api.openShift(Math.round(val * 100), generateIdempotencyKey("sho"));
      onShiftsChange((prev) => [opened, ...prev.filter((s) => s.shift_id !== opened.shift_id)]);
      onMessage(`Opened cash shift ${opened.shift_id} with float ${formatPaiseINR(opened.opening_float_paise)}.`);
    } catch (err) {
      onMessage(err instanceof Error ? err.message : "Failed to open cash shift");
    } finally {
      setBusy(false);
    }
  }

  async function handleCloseShift() {
    if (!openShift) return;
    const val = Number(countedCash);
    if (!Number.isFinite(val) || val < 0) {
      onMessage("Enter a valid non-negative counted cash amount in INR.");
      return;
    }
    setBusy(true);
    try {
      const closed = await api.closeShift(openShift.shift_id, Math.round(val * 100), generateIdempotencyKey("shc"));
      onShiftsChange((prev) => prev.map((s) => (s.shift_id === closed.shift_id ? closed : s)));
      onMessage(`Shift closed. Expected ${formatPaiseINR(closed.expected_cash_paise)}, Variance ${formatPaiseINR(closed.variance_paise)}.`);
    } catch (err) {
      onMessage(err instanceof Error ? err.message : "Failed to close cash shift");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
      {openShift ? (
        <>
          <span className="kh-badge" style={{ background: "#DCFCE7", color: "#166534" }}>
            Shift Open • Expected {formatPaiseINR(openShift.expected_cash_paise)}
          </span>
          <input
            type="number"
            step="0.01"
            min="0"
            className="kh-input"
            style={{ width: 115 }}
            value={countedCash}
            onChange={(e) => setCountedCash(e.target.value)}
            placeholder="Counted Rs"
          />
          <button type="button" className="kh-btn kh-btn-secondary" disabled={busy} onClick={() => void handleCloseShift()}>
            {busy ? "Closing..." : "Close Shift"}
          </button>
        </>
      ) : (
        <>
          <input
            type="number"
            step="0.01"
            min="0"
            className="kh-input"
            style={{ width: 110 }}
            value={openingFloat}
            onChange={(e) => setOpeningFloat(e.target.value)}
            placeholder="Float Rs"
          />
          <button type="button" className="kh-btn kh-btn-secondary" disabled={busy} onClick={() => void handleOpenShift()}>
            {busy ? "Opening..." : "Open Cash Shift"}
          </button>
        </>
      )}
    </div>
  );
}
