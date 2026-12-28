"use client";

import React, { useEffect } from "react";

export function ConfirmDialog({
  open,
  title,
  message,
  confirmLabel = "Confirm",
  cancelLabel = "Cancel",
  danger = false,
  busy = false,
  onConfirm,
  onCancel
}: {
  open: boolean;
  title: string;
  message: string;
  confirmLabel?: string;
  cancelLabel?: string;
  danger?: boolean;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !busy) {
        onCancel();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, busy, onCancel]);

  if (!open) return null;

  return (
    <div
      className="kh-modal-backdrop no-print"
      onClick={() => {
        if (!busy) onCancel();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="kh-confirm-title"
        className="kh-card"
        onClick={(e) => e.stopPropagation()}
        style={{ width: "100%", maxWidth: 420, padding: 20, boxShadow: "0 20px 44px rgba(0,0,0,0.28)" }}
      >
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
          <h3 id="kh-confirm-title" style={{ margin: 0, fontSize: 16 }}>
            {title}
          </h3>
          <button
            type="button"
            aria-label="Close confirmation dialog"
            className="kh-btn kh-btn-secondary"
            disabled={busy}
            onClick={onCancel}
          >
            ×
          </button>
        </div>
        <p style={{ fontSize: 13, color: "var(--brand-muted)", margin: "0 0 16px", lineHeight: 1.5 }}>{message}</p>
        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
          <button type="button" className="kh-btn kh-btn-secondary" disabled={busy} onClick={onCancel}>
            {cancelLabel}
          </button>
          <button
            type="button"
            className={danger ? "kh-btn kh-btn-danger" : "kh-btn"}
            disabled={busy}
            autoFocus
            onClick={onConfirm}
          >
            {busy ? "Working..." : confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}
