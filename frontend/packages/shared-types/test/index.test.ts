import assert from "node:assert/strict";
import test from "node:test";
import {
  computeLinePreviewPaise,
  formatMilliQty,
  formatPaiseINR,
  hasPermission,
  normalizeTenantBranding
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
});
