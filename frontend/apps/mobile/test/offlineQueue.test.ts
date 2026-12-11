import assert from "node:assert/strict";
import test from "node:test";
import { ApiError } from "@khata/api-client";
import { OfflineSyncQueue } from "../src/offline/offlineQueue";
import { MemoryStorageDriver } from "../src/offline/sqliteDb";

test("OfflineSyncQueue quarantines 409 conflicts without blocking subsequent mutations", async () => {
  const queue = new OfflineSyncQueue(new MemoryStorageDriver());
  await queue.enqueue("/api/v1/sales", { seq: 1 }, "key-1", "OFFREC-1");
  await queue.enqueue("/api/v1/sales", { seq: 2 }, "key-2", "OFFREC-2");

  const seen: string[] = [];
  const fakeClient = {
    async mutate<TReq, TRes>(
      _path: string,
      _body: TReq,
      idemKey: string,
      _method?: "POST" | "PUT" | "PATCH",
      opts?: { offlineOrigin?: boolean }
    ): Promise<TRes> {
      assert.equal(opts?.offlineOrigin, true);
      seen.push(idemKey);
      if (idemKey === "key-1") {
        throw new ApiError(409, `{"code":"INSUFFICIENT_STOCK"}`, "INSUFFICIENT_STOCK");
      }
      return {} as TRes;
    }
  };

  const res = await queue.flush(fakeClient);
  assert.deepEqual(seen, ["key-1", "key-2"]);
  assert.deepEqual(res, { synced: 1, quarantined: 1, remaining: 0 });

  const conflicts = await queue.listConflicts();
  assert.equal(conflicts.length, 1);
  assert.equal(conflicts[0].offlineReceiptRef, "OFFREC-1");
  assert.equal(conflicts[0].statusCode, 409);
});

test("OfflineSyncQueue.syncCatalog pulls items and customers into storage", async () => {
  const driver = new MemoryStorageDriver();
  const queue = new OfflineSyncQueue(driver);
  const res = await queue.syncCatalog({
    async listItems() {
      return {
        items: [
          {
            item_id: "itm_1",
            tenant_id: "ten_1",
            sku: "RICE-5",
            name: "Basmati Rice",
            uom: "bag",
            tax_category: "TAXABLE",
            gst_rate_bps: 500,
            tax_inclusive: false,
            selling_price_paise: 38000,
            wac_cost_paise: 30000,
            current_stock_milli: 15000,
            reorder_level_milli: 2000
          }
        ]
      };
    },
    async listCustomers() {
      return {
        customers: [
          {
            customer_id: "cus_1",
            tenant_id: "ten_1",
            name: "Rajesh",
            phone: "9876543210",
            credit_limit_paise: 500000,
            current_balance_paise: 20000
          }
        ]
      };
    }
  });
  assert.deepEqual(res, { items: 1, customers: 1 });
  assert.equal((await driver.listItems()).length, 1);
  assert.equal((await driver.listCustomers()).length, 1);
});
