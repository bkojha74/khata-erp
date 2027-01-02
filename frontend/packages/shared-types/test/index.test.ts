import assert from "node:assert/strict";
import test from "node:test";
import {
  buildShopReorderCart,
  buildUpiPayUri,
  computeLinePreviewPaise,
  encodeQrMatrix,
  formatMilliQty,
  formatPaiseINR,
  getUiDictionary,
  hasPermission,
  isValidUpiVpa,
  normalizeAuthSession,
  normalizeTenantBranding,
  phonesMatch,
  sanitizeMediaUrl
} from "../src/index";

test("shared-types formatters and GST calculator", () => {
  assert.equal(formatPaiseINR(105050), "₹1,050.50");
  assert.equal(formatPaiseINR(-2500), "-₹25.00");
  assert.equal(formatMilliQty(2500, "KG"), "2.5 KG");
  assert.equal(hasPermission(["sales:invoice:create"], "sales:invoice:create"), true);
  assert.equal(hasPermission(["sales:invoice:create"], "audit:log:read"), false);
  assert.equal(hasPermission(["*"], "audit:log:read"), true);

  const excl = computeLinePreviewPaise({
    qtyMilli: 2000,
    unitPricePaise: 50000,
    gstRateBps: 500,
    taxInclusive: false
  });
  assert.deepEqual(excl, { taxablePaise: 100000, taxPaise: 5000, totalPaise: 105000 });

  const b = normalizeTenantBranding({ company_name: "Demo Store", tenant_code: "demo-1" });
  assert.equal(b.companyName, "Demo Store");
  assert.equal(b.primaryHex, "#0F766E");

  const payload = Buffer.from(JSON.stringify({ sub: "u1", tid: "t1", tcode: "demo-1", bid: "b1", role: "TENANT_ADMIN", perms: ["*"] })).toString("base64url");
  const sess = normalizeAuthSession({
    access_token: `hdr.${payload}.sig`,
    refresh_token: "ref_1",
    expires_in_seconds: 900,
    active_workspace: {
      tenant_id: "t1",
      tenant_code: "demo-1",
      company_name: "Demo Store",
      user_id: "u1",
      branch_ids: ["b1"],
      role_name: "TENANT_ADMIN"
    }
  });
  assert.equal(sess.tenant_code, "demo-1");
  assert.equal(sess.user_id, "u1");
  assert.equal(sess.branch_id, "b1");
  assert.equal(phonesMatch("+91 98765-43210", "9876543210"), true);
  assert.equal(phonesMatch("9876543210", "9123456789"), false);

  assert.equal(sanitizeMediaUrl("javascript:alert(1)"), undefined);
  assert.equal(sanitizeMediaUrl("data:text/html,<script>x</script>"), undefined);
  assert.equal(sanitizeMediaUrl("https://cdn.example.com/shop.png"), "https://cdn.example.com/shop.png");

  const upiUri = buildUpiPayUri({ vpa: "shop@okicici", payeeName: "Sharma Traders", amountPaise: 49500 });
  assert.match(upiUri, /^upi:\/\/pay\?pa=shop%40okicici/);
  assert.match(upiUri, /am=495\.00/);
  const qr = encodeQrMatrix(upiUri);
  assert.equal(qr.length >= 29 && qr.length === qr[0].length, true);
  assert.equal(qr[0][0], true); // Top-left finder corner
  assert.equal(qr[0][6], true);
  assert.equal(qr[6][0], true);

  const hiDict = getUiDictionary("hi");
  assert.ok(hiDict.menuLabels.pos.includes("POS"));
  assert.equal(hiDict.glossary.length >= 4, true);

  const reordered = buildShopReorderCart(
    [
      {
        item_id: "i1",
        sku: "RICE-5KG",
        name: "Basmati Rice",
        uom: "bag",
        tax_category: "TAXABLE",
        gst_rate_bps: 500,
        tax_inclusive: true,
        selling_price_paise: 49500,
        current_stock_milli: 2000
      }
    ],
    [
      { item_id: "i1", sku: "RICE-5KG", qty_milli: 5000 },
      { item_id: "missing", sku: "NONE", qty_milli: 1000 }
    ]
  );
  assert.equal(reordered.length, 1);
  assert.equal(reordered[0].qtyMilli, 2000);
  const cleanBrand = normalizeTenantBranding({
    company_name: "Demo",
    tenant_code: "demo",
    branding: {
      company_name: "Demo",
      primary_hex: "#0F766E",
      secondary_hex: "#1E293B",
      accent_hex: "#F59E0B",
      logo_light_url: "javascript:evil()",
      shop_image_url: "/api/v1/media/shop.png"
    }
  });
  assert.equal(cleanBrand.logoLightUrl, undefined);
  assert.equal(cleanBrand.shopImageUrl, "/api/v1/media/shop.png");

  // Security regression assertions
  assert.equal(sanitizeMediaUrl("//evil.example/payload.png"), undefined);
  assert.equal(sanitizeMediaUrl("/\\evil.example/payload.png"), undefined);
  assert.equal(sanitizeMediaUrl("/api/v1/media/logo.png"), "/api/v1/media/logo.png");
  assert.equal(isValidUpiVpa("shop@okicici"), true);
  assert.equal(isValidUpiVpa("javascript:alert(1)"), false);
  const noPermsPayload = Buffer.from(JSON.stringify({ sub: "u2", tid: "t2", role: "CASHIER" })).toString("base64url");
  const failClosedSess = normalizeAuthSession({
    access_token: `hdr.${noPermsPayload}.sig`,
    refresh_token: "ref_2",
    expires_in_seconds: 900
  });
  assert.deepEqual(failClosedSess.permissions, []);
});
