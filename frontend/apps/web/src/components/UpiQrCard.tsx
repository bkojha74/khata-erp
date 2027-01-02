"use client";

import React, { useMemo } from "react";
import { buildUpiPayUri, encodeQrMatrix, formatPaiseINR, isValidUpiVpa } from "@khata/shared-types";

export function UpiQrCard({
  vpa,
  payeeName,
  amountPaise,
  note
}: {
  vpa: string;
  payeeName: string;
  amountPaise: number;
  note?: string;
}) {
  const cleanVpa = vpa.trim();
  const data = useMemo(() => {
    if (!isValidUpiVpa(cleanVpa) || amountPaise <= 0) return null;
    try {
      const uri = buildUpiPayUri({ vpa: cleanVpa, payeeName, amountPaise, note });
      const matrix = encodeQrMatrix(uri);
      return { uri, matrix };
    } catch {
      return null;
    }
  }, [cleanVpa, payeeName, amountPaise, note]);

  if (!data) return null;
  const n = data.matrix.length;
  const pad = 2;
  const viewSize = n + pad * 2;

  return (
    <div
      style={{
        display: "flex",
        alignItems: "center",
        gap: 12,
        padding: 10,
        borderRadius: 10,
        border: "1px solid #99F6E4",
        background: "#F0FDFA",
        marginBottom: 10
      }}
    >
      <svg
        width={96}
        height={96}
        viewBox={`0 0 ${viewSize} ${viewSize}`}
        shapeRendering="crispEdges"
        style={{ background: "#FFFFFF", borderRadius: 6, flexShrink: 0 }}
        role="img"
        aria-label={`UPI QR Code for ${formatPaiseINR(amountPaise)} to ${cleanVpa}`}
      >
        <rect x={0} y={0} width={viewSize} height={viewSize} fill="#FFFFFF" />
        {data.matrix.map((row, r) =>
          row.map((dark, c) =>
            dark ? <rect key={`${r}-${c}`} x={c + pad} y={r + pad} width={1} height={1} fill="#0F172A" /> : null
          )
        )}
      </svg>
      <div style={{ fontSize: 12, flex: 1 }}>
        <div style={{ fontWeight: 700, color: "#0F766E" }}>Scan &amp; Pay via any UPI App</div>
        <div style={{ fontWeight: 800, fontSize: 15, margin: "2px 0" }}>{formatPaiseINR(amountPaise)}</div>
        <div style={{ fontSize: 11, color: "#475569", wordBreak: "break-all" }}>UPI ID: {cleanVpa}</div>
      </div>
    </div>
  );
}
