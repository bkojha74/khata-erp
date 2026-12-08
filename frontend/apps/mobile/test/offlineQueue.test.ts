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
