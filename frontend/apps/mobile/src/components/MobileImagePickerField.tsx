import React, { useState } from "react";
import { Image, Text, TextInput, TouchableOpacity, View } from "react-native";
import type { MediaUploadResult } from "@khata/shared-types";
import { pickAndUploadMobileImage } from "../native/nativeIntegrations";

export function MobileImagePickerField({
  label,
  value,
  onChange,
  onUpload
}: {
  label: string;
  value: string;
  onChange: (nextUrl: string) => void;
  onUpload: (blob: Blob) => Promise<MediaUploadResult>;
}) {
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState("");

  async function handlePick(source: "gallery" | "camera") {
    setBusy(true);
    setErrMsg("");
    try {
      const res = await pickAndUploadMobileImage(source, onUpload);
      onChange(res.url);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Image upload failed";
      if (!msg.toLowerCase().includes("cancelled")) {
        setErrMsg(msg);
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <View style={{ gap: 6 }}>
      <Text style={{ fontSize: 11, fontWeight: "700", color: "#475569" }}>{label}</Text>
      {value ? (
        <Image
          source={{ uri: value }}
          style={{ width: "100%", height: 90, borderRadius: 8, backgroundColor: "#F1F5F9" }}
          resizeMode="cover"
        />
      ) : null}
      <View style={{ flexDirection: "row", gap: 6 }}>
        <TouchableOpacity
          disabled={busy}
          onPress={() => void handlePick("gallery")}
          style={{ flex: 1, backgroundColor: "#E2E8F0", padding: 8, borderRadius: 6, alignItems: "center" }}
        >
          <Text style={{ fontSize: 12, fontWeight: "700", color: "#1E293B" }}>
            {busy ? "Uploading..." : "Gallery"}
          </Text>
        </TouchableOpacity>
        <TouchableOpacity
          disabled={busy}
          onPress={() => void handlePick("camera")}
          style={{ flex: 1, backgroundColor: "#E2E8F0", padding: 8, borderRadius: 6, alignItems: "center" }}
        >
          <Text style={{ fontSize: 12, fontWeight: "700", color: "#1E293B" }}>Camera</Text>
        </TouchableOpacity>
        {value ? (
          <TouchableOpacity
            disabled={busy}
            onPress={() => onChange("")}
            style={{ backgroundColor: "#FEE2E2", paddingHorizontal: 10, paddingVertical: 8, borderRadius: 6, alignItems: "center" }}
          >
            <Text style={{ fontSize: 12, fontWeight: "700", color: "#991B1B" }}>Clear</Text>
          </TouchableOpacity>
        ) : null}
      </View>
      <TextInput
        value={value}
        onChangeText={onChange}
        autoCapitalize="none"
        placeholder="https://... (or pick photo above)"
        style={{ borderWidth: 1, borderColor: "#CBD5E1", borderRadius: 6, padding: 8, fontSize: 12 }}
      />
      {errMsg ? <Text style={{ color: "#DC2626", fontSize: 11 }}>{errMsg}</Text> : null}
    </View>
  );
}
