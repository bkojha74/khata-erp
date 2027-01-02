"use client";

import React from "react";
import {
  formatItemOfferLabel,
  formatMilliQty,
  formatPaiseINR,
  resolveBranchName,
  sanitizeMediaUrl,
  type Branch,
  type InventoryItem
} from "@khata/shared-types";

export function PosCatalogShelf({
  items,
  branches,
  onSelectItem,
  maxHeight = 260,
  emptyMessage = "No matching in-stock items found."
}: {
  items: InventoryItem[];
  branches: Branch[];
  onSelectItem: (item: InventoryItem) => void;
  maxHeight?: number;
  emptyMessage?: string;
}) {
  return (
    <div
      style={{
        display: "grid",
        gridTemplateColumns: "repeat(auto-fill, minmax(175px, 1fr))",
        gap: 8,
        maxHeight,
        overflowY: "auto",
        padding: 6,
        background: "var(--brand-surface)",
        borderRadius: 10,
        border: "1px solid var(--brand-border)"
      }}
    >
      {items.map((it) => {
        const offerLabel = formatItemOfferLabel(it);
        const branchLabel = resolveBranchName(it.branch_id, branches);
        const outOfStock = it.current_stock_milli <= 0;
        return (
          <button
            key={it.item_id}
            type="button"
            disabled={outOfStock}
            onClick={() => onSelectItem(it)}
            className={outOfStock ? undefined : "kh-card-clickable"}
            style={{
              textAlign: "left",
              padding: "9px 10px",
              borderRadius: 8,
              border: "1px solid var(--brand-border)",
              background: outOfStock ? "#F1F5F9" : "#fff",
              opacity: outOfStock ? 0.65 : 1,
              cursor: outOfStock ? "not-allowed" : "pointer",
              display: "flex",
              flexDirection: "column",
              justifyContent: "space-between",
              gap: 4
            }}
          >
            <div style={{ display: "flex", gap: 8, alignItems: "flex-start", width: "100%" }}>
              {sanitizeMediaUrl(it.image_url) && (
                <img
                  src={sanitizeMediaUrl(it.image_url)}
                  alt={it.name}
                  style={{ width: 38, height: 38, borderRadius: 6, objectFit: "cover", border: "1px solid var(--brand-border)", flexShrink: 0 }}
                />
              )}
              <div style={{ flex: 1, minWidth: 0, display: "flex", justifyContent: "space-between", alignItems: "flex-start", gap: 6 }}>
                <span style={{ fontWeight: 700, fontSize: 13, color: "var(--brand-text)" }}>{it.name}</span>
                <span style={{ fontWeight: 700, fontSize: 12, color: "var(--brand-primary)", whiteSpace: "nowrap" }}>
                  {formatPaiseINR(it.selling_price_paise)}
                </span>
              </div>
            </div>
            <div style={{ display: "flex", justifyContent: "space-between", fontSize: 11, color: "var(--brand-muted)", width: "100%", gap: 6 }}>
              <span>
                {it.sku} • {(it.gst_rate_bps / 100).toFixed(0)}% GST
              </span>
              <span style={{ color: outOfStock ? "var(--brand-danger)" : "#15803D", fontWeight: 600, whiteSpace: "nowrap" }}>
                {outOfStock ? "Out of stock" : formatMilliQty(it.current_stock_milli, it.uom)}
              </span>
            </div>
            <div style={{ display: "flex", gap: 4, flexWrap: "wrap", width: "100%" }}>
              <span className="kh-badge" style={{ background: "#E0F2FE", color: "#0369A1", fontSize: 10 }}>
                {branchLabel}
              </span>
              {offerLabel && (
                <span className="kh-badge" style={{ background: "#FEF3C7", color: "#92400E", fontSize: 10 }}>
                  🏷 {offerLabel}
                </span>
              )}
            </div>
          </button>
        );
      })}
      {items.length === 0 && (
        <div style={{ fontSize: 12, color: "var(--brand-muted)", padding: 10 }}>
          {emptyMessage}
        </div>
      )}
    </div>
  );
}
