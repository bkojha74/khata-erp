"use client";

import React, { useRef, useState } from "react";
import type { MediaUploadResult } from "@khata/shared-types";
import { compressImageForUpload } from "../lib/imageUpload";

export function ImageUploadField({
  label,
  value,
  onChange,
  onUpload,
  placeholder = "https://cdn.../image.jpg (or upload photo)"
}: {
  label: string;
  value: string;
  onChange: (nextUrl: string) => void;
  onUpload: (blob: Blob) => Promise<MediaUploadResult>;
  placeholder?: string;
}) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState("");
  const [providerHint, setProviderHint] = useState("");

  async function handleFileSelect(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    e.target.value = "";
    if (!file) return;
    setUploading(true);
    setError("");
    try {
      const prepared = await compressImageForUpload(file);
      const res = await onUpload(prepared);
      onChange(res.url);
      setProviderHint(res.provider === "local" ? "Stored locally (CDN-ready in GCP)" : `Hosted on CDN (${res.provider})`);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Image upload failed");
    } finally {
      setUploading(false);
    }
  }

  return (
    <div style={{ display: "grid", gap: 6 }}>
      <label style={{ fontSize: 11, fontWeight: 600 }}>{label}</label>
      <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
        {value ? (
          <img
            src={value}
            alt={label}
            style={{
              width: 48,
              height: 48,
              objectFit: "cover",
              borderRadius: 8,
              border: "1px solid var(--brand-border)",
              background: "#F8FAFC",
              flexShrink: 0
            }}
          />
        ) : (
          <div
            style={{
              width: 48,
              height: 48,
              borderRadius: 8,
              border: "1px dashed var(--brand-border)",
              background: "#F8FAFC",
              display: "grid",
              placeItems: "center",
              fontSize: 18,
              color: "var(--brand-muted)",
              flexShrink: 0
            }}
          >
            🖼
          </div>
        )}
        <input
          className="kh-input"
          style={{ flex: 1, minWidth: 160 }}
          placeholder={placeholder}
          value={value}
          onChange={(e) => {
            setProviderHint("");
            onChange(e.target.value);
          }}
        />
        <input
          ref={inputRef}
          type="file"
          accept="image/jpeg,image/png,image/webp,image/gif"
          style={{ display: "none" }}
          onChange={(e) => void handleFileSelect(e)}
        />
        <button
          type="button"
          className="kh-btn kh-btn-secondary"
          disabled={uploading}
          onClick={() => inputRef.current?.click()}
        >
          {uploading ? "Uploading..." : value ? "Change Photo" : "Upload Photo"}
        </button>
        {value && (
          <button
            type="button"
            className="kh-btn kh-btn-secondary"
            style={{ color: "var(--brand-danger)" }}
            onClick={() => {
              setProviderHint("");
              onChange("");
            }}
          >
            Clear
          </button>
        )}
      </div>
      {providerHint && <div style={{ fontSize: 11, color: "#15803D" }}>{providerHint}</div>}
      {error && <div style={{ fontSize: 11, color: "var(--brand-danger)" }}>{error}</div>}
    </div>
  );
}
