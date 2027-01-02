import type { ErpApiClient } from "@khata/api-client";
import { generateIdempotencyKey } from "@khata/shared-types";

export interface CreateItemPayload {
  sku: string;
  barcode?: string;
  name: string;
  category?: string;
  hsn_code: string;
  tax_category?: string;
  gst_rate_bps: number;
  cess_bps?: number;
  uom: string;
  opening_stock_milli?: number;
  reorder_level_milli?: number;
  opening_cost_paise?: number;
  selling_price_paise: number;
  tax_inclusive?: boolean;
}

export const SAMPLE_STORE_ITEMS: CreateItemPayload[] = [
  {
    sku: "RICE-5KG",
    barcode: "8901001000011",
    name: "Basmati Rice (5 kg Bag)",
    category: "Grains & Staples",
    hsn_code: "1006",
    gst_rate_bps: 500,
    uom: "bag",
    opening_stock_milli: 25000,
    reorder_level_milli: 5000,
    opening_cost_paise: 42000,
    selling_price_paise: 49500,
    tax_inclusive: true
  },
  {
    sku: "ATTA-5KG",
    barcode: "8901001000028",
    name: "Whole Wheat Chakki Atta 5kg",
    category: "Grains & Staples",
    hsn_code: "1101",
    gst_rate_bps: 500,
    uom: "bag",
    opening_stock_milli: 30000,
    reorder_level_milli: 6000,
    opening_cost_paise: 21000,
    selling_price_paise: 25500,
    tax_inclusive: true
  },
  {
    sku: "TOOR-1KG",
    barcode: "8901001000035",
    name: "Super Fine Toor Dal (Loose)",
    category: "Pulses",
    hsn_code: "0713",
    gst_rate_bps: 0,
    tax_category: "EXEMPT",
    uom: "kg",
    opening_stock_milli: 40000,
    reorder_level_milli: 8000,
    opening_cost_paise: 13200,
    selling_price_paise: 16000,
    tax_inclusive: true
  },
  {
    sku: "OIL-1LTR",
    barcode: "8901001000042",
    name: "Refined Sunflower Oil 1L Pouch",
    category: "Oils & Ghee",
    hsn_code: "1512",
    gst_rate_bps: 500,
    uom: "ltr",
    opening_stock_milli: 36000,
    reorder_level_milli: 8000,
    opening_cost_paise: 11800,
    selling_price_paise: 14200,
    tax_inclusive: true
  },
  {
    sku: "SUGAR-1KG",
    barcode: "8901001000059",
    name: "Refined Crystal Sugar",
    category: "Grains & Staples",
    hsn_code: "1701",
    gst_rate_bps: 500,
    uom: "kg",
    opening_stock_milli: 50000,
    reorder_level_milli: 10000,
    opening_cost_paise: 4100,
    selling_price_paise: 4800,
    tax_inclusive: true
  },
  {
    sku: "SALT-1KG",
    barcode: "8901001000066",
    name: "Iodised Table Salt 1kg",
    category: "Spices & Essentials",
    hsn_code: "2501",
    gst_rate_bps: 0,
    tax_category: "EXEMPT",
    uom: "pack",
    opening_stock_milli: 60000,
    reorder_level_milli: 12000,
    opening_cost_paise: 2100,
    selling_price_paise: 2800,
    tax_inclusive: true
  },
  {
    sku: "TEA-250G",
    barcode: "8901001000073",
    name: "Assam Leaf Tea 250g Pack",
    category: "Beverages",
    hsn_code: "0902",
    gst_rate_bps: 500,
    uom: "pack",
    opening_stock_milli: 24000,
    reorder_level_milli: 5000,
    opening_cost_paise: 9500,
    selling_price_paise: 12500,
    tax_inclusive: true
  },
  {
    sku: "SOAP-PACK4",
    barcode: "8901001000080",
    name: "Bath Soap Family Pack (4x100g)",
    category: "Personal Care",
    hsn_code: "3401",
    gst_rate_bps: 1800,
    uom: "pack",
    opening_stock_milli: 20000,
    reorder_level_milli: 4000,
    opening_cost_paise: 11200,
    selling_price_paise: 14800,
    tax_inclusive: true
  }
];

export const SKU_CSV_TEMPLATE = [
  "sku,name,barcode,category,uom,hsn_code,gst_percent,selling_price_rs,cost_rs,opening_stock,reorder_level,tax_inclusive",
  "RICE-5KG,Basmati Rice 5kg,8901001000011,Grains,bag,1006,5,495,420,25,5,true",
  "MILK-500ML,Fresh Toned Milk 500ml,8901001000097,Dairy,pack,0401,0,30,26,40,10,true"
].join("\n");

function splitCsvRow(line: string): string[] {
  const cols: string[] = [];
  let cur = "";
  let inQuotes = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (ch === '"') {
      if (inQuotes && line[i + 1] === '"') {
        cur += '"';
        i++;
      } else {
        inQuotes = !inQuotes;
      }
    } else if (ch === "," && !inQuotes) {
      cols.push(cur.trim());
      cur = "";
    } else {
      cur += ch;
    }
  }
  cols.push(cur.trim());
  return cols;
}

export function parseSkuCsv(csvText: string): { items: CreateItemPayload[]; skipped: string[] } {
  if (csvText.length > 2 * 1024 * 1024) {
    return { items: [], skipped: ["CSV exceeds 2 MB size limit; split into smaller batches."] };
  }
  const lines = csvText
    .replace(/^\uFEFF/, "")
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean);
  if (lines.length < 2) {
    return { items: [], skipped: ["CSV must have a header row and at least one item row."] };
  }
  if (lines.length > 5001) {
    return { items: [], skipped: ["CSV exceeds 5,000 item row limit per import batch."] };
  }
  const headers = splitCsvRow(lines[0]).map((h) => h.toLowerCase().replace(/\s+/g, "_"));
  const colIdx = (name: string) => headers.indexOf(name);

  const items: CreateItemPayload[] = [];
  const skipped: string[] = [];
  for (let r = 1; r < lines.length; r++) {
    const cols = splitCsvRow(lines[r]);
    const get = (k: string) => {
      const idx = colIdx(k);
      return idx >= 0 && idx < cols.length ? cols[idx] : "";
    };
    const sku = get("sku");
    const name = get("name");
    const priceRs = Number(get("selling_price_rs") || get("price_rs") || 0);
    if (!sku || !name || !Number.isFinite(priceRs) || priceRs <= 0) {
      skipped.push(`Row ${r + 1}: missing valid sku, name, or selling_price_rs`);
      continue;
    }
    const gstPct = Number(get("gst_percent") || get("gst") || 5);
    const gstRateBps = Number.isFinite(gstPct) ? Math.max(0, Math.round(gstPct * 100)) : 500;
    const costRs = Number(get("cost_rs") || 0);
    const openQty = Number(get("opening_stock") || 0);
    const reorderQty = Number(get("reorder_level") || 5);
    const taxIncRaw = get("tax_inclusive").toLowerCase();
    items.push({
      sku,
      name,
      barcode: get("barcode") || undefined,
      category: get("category") || "General",
      uom: get("uom") || "pcs",
      hsn_code: get("hsn_code") || "1006",
      tax_category: gstRateBps === 0 ? "EXEMPT" : "TAXABLE",
      gst_rate_bps: gstRateBps,
      selling_price_paise: Math.round(priceRs * 100),
      opening_cost_paise: Number.isFinite(costRs) && costRs >= 0 ? Math.round(costRs * 100) : 0,
      opening_stock_milli: Number.isFinite(openQty) && openQty >= 0 ? Math.round(openQty * 1000) : 0,
      reorder_level_milli: Number.isFinite(reorderQty) && reorderQty >= 0 ? Math.round(reorderQty * 1000) : 5000,
      tax_inclusive: taxIncRaw === "true" || taxIncRaw === "1" || taxIncRaw === "yes"
    });
  }
  return { items, skipped };
}

export async function importItemsBatch(
  api: ErpApiClient,
  payloads: CreateItemPayload[]
): Promise<{ created: number; failed: number }> {
  let created = 0;
  let failed = 0;
  for (const item of payloads) {
    try {
      await api.createItem(item, generateIdempotencyKey("imp"));
      created++;
    } catch {
      failed++;
    }
  }
  return { created, failed };
}
