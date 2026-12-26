import { ApiError, type ErpApiClient } from "@khata/api-client";
import { generateIdempotencyKey } from "@khata/shared-types";
import {
  MemoryStorageDriver,
  type OfflineMutation,
  type OfflineStorageDriver,
  type QuarantinedConflict
} from "./sqliteDb";

export type { OfflineMutation, QuarantinedConflict };

export interface FlushResult {
  synced: number;
  quarantined: number;
  remaining: number;
}

/**
 * Persistent SQLite-backed offline mutation queue for Android/iOS.
 * Replays queued sales/Khata entries with X-Offline-Origin: true and quarantines 4xx conflicts
 * so later mutations never head-of-line stall.
 */
export class OfflineSyncQueue {
  private readonly driver: OfflineStorageDriver;
  private flushPromise: Promise<FlushResult> | null = null;

  constructor(driver: OfflineStorageDriver = new MemoryStorageDriver()) {
    this.driver = driver;
  }

  async enqueue(endpoint: string, payload: unknown, idempotencyKey: string, offlineReceiptRef?: string): Promise<OfflineMutation> {
    const item: OfflineMutation = {
      idempotencyKey,
      endpoint,
      payload,
      offlineReceiptRef,
      createdAtIso: new Date().toISOString(),
      attempts: 0
    };
    await this.driver.pushMutation(item);
    return item;
  }

  async flush(client: Pick<ErpApiClient, "mutate">): Promise<FlushResult> {
    if (this.flushPromise) {
      return this.flushPromise;
    }
    this.flushPromise = this.runFlush(client);
    try {
      return await this.flushPromise;
    } finally {
      this.flushPromise = null;
    }
  }

  private async runFlush(client: Pick<ErpApiClient, "mutate">): Promise<FlushResult> {
    const pending = await this.driver.listMutations();
    let synced = 0;
    let quarantined = 0;

    for (const next of pending) {
      const nextAttempts = next.attempts + 1;
      await this.driver.updateAttempts(next.idempotencyKey, nextAttempts);
      try {
        await client.mutate(next.endpoint, next.payload, next.idempotencyKey, "POST", { offlineOrigin: true });
        await this.driver.removeMutation(next.idempotencyKey);
        synced += 1;
      } catch (err) {
        if (err instanceof ApiError && err.status >= 400 && err.status < 500 && err.status !== 401 && err.status !== 429) {
          // Non-blocking quarantine: move conflicting payload out of FIFO head and continue!
          await this.driver.addConflict({
            conflictId: generateIdempotencyKey("conf"),
            idempotencyKey: next.idempotencyKey,
            endpoint: next.endpoint,
            payload: next.payload,
            offlineReceiptRef: next.offlineReceiptRef,
            reason: err.bodyText || `HTTP ${err.status}`,
            statusCode: err.status,
            quarantinedAtIso: new Date().toISOString()
          });
          await this.driver.removeMutation(next.idempotencyKey);
          quarantined += 1;
          continue;
        }
        // Transient network / 5xx error: stop flush so FIFO order preserves on next retry
        break;
      }
    }

    const left = await this.driver.listMutations();
    return { synced, quarantined, remaining: left.length };
  }

  async listConflicts(): Promise<QuarantinedConflict[]> {
    return this.driver.listConflicts();
  }

  async dismissConflict(conflictId: string): Promise<void> {
    await this.driver.removeConflict(conflictId);
  }

  async syncCatalog(client: Pick<ErpApiClient, "listItems" | "listCustomers">): Promise<{ items: number; customers: number }> {
    const allItems = [];
    let cursor: string | undefined;
    for (let page = 0; page < 10; page++) {
      const res = await client.listItems({ limit: 200, all_branches: true, cursor });
      if (res.items?.length) {
        allItems.push(...res.items);
      }
      if (!res.next_cursor) break;
      cursor = res.next_cursor;
    }
    const custRes = await client.listCustomers();
    const customers = custRes.customers || [];

    await this.driver.replaceItems(allItems);
    await this.driver.replaceCustomers(customers);
    return { items: allItems.length, customers: customers.length };
  }

  async pendingCount(): Promise<number> {
    const list = await this.driver.listMutations();
    return list.length;
  }
}
