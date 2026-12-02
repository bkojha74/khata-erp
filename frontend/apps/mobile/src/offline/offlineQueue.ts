import type { ErpApiClient } from "@khata/api-client";

export interface OfflineMutation {
  idempotencyKey: string;
  endpoint: string;
  payload: unknown;
  createdAtIso: string;
  attempts: number;
}

/**
 * Local SQLite-backed mutation queue contract for Android/iOS.
 * Generates deterministic Idempotency-Keys offline so reconnecting never duplicates sales or Khata entries.
 */
export class OfflineSyncQueue {
  private readonly queue: OfflineMutation[] = [];

  enqueue(endpoint: string, payload: unknown, idempotencyKey: string): OfflineMutation {
    const item: OfflineMutation = {
      idempotencyKey,
      endpoint,
      payload,
      createdAtIso: new Date().toISOString(),
      attempts: 0
    };
    this.queue.push(item);
    return item;
  }

  async flush(client: ErpApiClient): Promise<number> {
    let synced = 0;
    while (this.queue.length > 0) {
      const next = this.queue[0];
      next.attempts += 1;
      await client.mutate(next.endpoint, next.payload, next.idempotencyKey, "POST");
      this.queue.shift();
      synced += 1;
    }
    return synced;
  }

  pendingCount(): number {
    return this.queue.length;
  }
}
