import { Linking, Share } from "react-native";
import { formatMilliQty, formatPaiseINR, type MediaUploadResult, type TenantBranding } from "@khata/shared-types";

declare const require: ((id: string) => unknown) | undefined;

interface PickerAsset {
  uri: string;
  fileName?: string | null;
  mimeType?: string | null;
}

interface ImagePickerLike {
  requestMediaLibraryPermissionsAsync?: () => Promise<{ granted: boolean }>;
  requestCameraPermissionsAsync?: () => Promise<{ granted: boolean }>;
  launchImageLibraryAsync?: (opts: Record<string, unknown>) => Promise<{ canceled: boolean; assets?: PickerAsset[] }>;
  launchCameraAsync?: (opts: Record<string, unknown>) => Promise<{ canceled: boolean; assets?: PickerAsset[] }>;
}

export async function pickAndUploadMobileImage(
  source: "gallery" | "camera",
  uploadFn: (file: Blob) => Promise<MediaUploadResult>
): Promise<MediaUploadResult> {
  let picker: ImagePickerLike | null = null;
  try {
    if (typeof require === "function") {
      picker = require("expo-image-picker") as ImagePickerLike;
    }
  } catch {
    picker = null;
  }
  if (!picker || typeof picker.launchImageLibraryAsync !== "function") {
    throw new Error("Device media picker requires Expo Go / expo-image-picker. You can also paste an image URL below.");
  }
  if (source === "camera") {
    const perm = await picker.requestCameraPermissionsAsync?.();
    if (perm && !perm.granted) {
      throw new Error("Camera permission denied.");
    }
  } else {
    const perm = await picker.requestMediaLibraryPermissionsAsync?.();
    if (perm && !perm.granted) {
      throw new Error("Photo library permission denied.");
    }
  }
  const result =
    source === "camera" && picker.launchCameraAsync
      ? await picker.launchCameraAsync({ mediaTypes: ["images"], quality: 0.8 })
      : await picker.launchImageLibraryAsync({ mediaTypes: ["images"], quality: 0.8 });
  if (result.canceled || !result.assets?.[0]?.uri) {
    throw new Error("Image selection cancelled.");
  }
  const asset = result.assets[0];
  const resp = await fetch(asset.uri);
  const blob = await resp.blob();
  return uploadFn(blob);
}

export interface MobileReceiptSummary {
  branding: TenantBranding;
  receiptRef: string;
  customerName?: string;
  customerPhone?: string;
  lines: { name: string; qtyMilli: number; uom?: string; unitPricePaise: number }[];
  totalPaise: number;
  cashPaise: number;
  digitalPaise: number;
  creditPaise: number;
}

export function formatThermalReceiptText(rec: MobileReceiptSummary): string {
  const header = [
    rec.branding.companyName.toUpperCase(),
    rec.branding.invoiceHeader || "",
    `Receipt: ${rec.receiptRef}`,
    rec.customerName ? `Customer: ${rec.customerName}` : "Customer: Walk-in",
    "--------------------------------"
  ].filter(Boolean);

  const items = rec.lines.map(
    (l) =>
      `${l.name} (${formatMilliQty(l.qtyMilli, l.uom || "")}) @ ${formatPaiseINR(l.unitPricePaise)} - ${formatPaiseINR(Math.round((l.unitPricePaise * l.qtyMilli) / 1000))}`
  );

  const footer = [
    "--------------------------------",
    `Items: ${rec.lines.length} | TOTAL: ${formatPaiseINR(rec.totalPaise)}`,
    `Cash: ${formatPaiseINR(rec.cashPaise)} | UPI: ${formatPaiseINR(rec.digitalPaise)} | Khata Credit: ${formatPaiseINR(rec.creditPaise)}`,
    rec.branding.invoiceFooter || "Thank you for your business!"
  ];

  return [...header, ...items, ...footer].join("\n");
}

export async function shareReceipt(rec: MobileReceiptSummary): Promise<void> {
  const message = formatThermalReceiptText(rec);
  await Share.share({ message, title: `Receipt ${rec.receiptRef}` });
}

export async function shareReceiptViaWhatsApp(rec: MobileReceiptSummary): Promise<void> {
  const text = encodeURIComponent(formatThermalReceiptText(rec));
  const digits = (rec.customerPhone || "").replace(/\D/g, "");
  const phonePrefix = digits.length >= 10 ? `91${digits.slice(-10)}` : "";
  const url = phonePrefix ? `https://wa.me/${phonePrefix}?text=${text}` : `https://wa.me/?text=${text}`;
  await Linking.openURL(url);
}
