import assert from "node:assert/strict";
import test from "node:test";
import {
  computeLinePreviewPaise,
  formatMilliQty,
  formatPaiseINR,
  hasPermission,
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
});
