import { Linking, Share } from "react-native";
import { formatMilliQty, formatPaiseINR, type TenantBranding } from "@khata/shared-types";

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
