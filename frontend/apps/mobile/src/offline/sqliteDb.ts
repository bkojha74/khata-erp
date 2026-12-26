import type { Customer, InventoryItem } from "@khata/shared-types";

export interface OfflineMutation {
  idempotencyKey: string;
  endpoint: string;
  payload: unknown;
  offlineReceiptRef?: string;
  createdAtIso: string;
  attempts: number;
}

export interface QuarantinedConflict {
  conflictId: string;
  idempotencyKey: string;
  endpoint: string;
  payload: unknown;
  offlineReceiptRef?: string;
  reason: string;
  statusCode: number;
  quarantinedAtIso: string;
}

export interface OfflineStorageDriver {
  init(): Promise<void>;
  getKv(key: string): Promise<string | null>;
  setKv(key: string, value: string | null): Promise<void>;
  replaceItems(items: InventoryItem[]): Promise<void>;
  upsertItems(items: InventoryItem[]): Promise<void>;
  listItems(): Promise<InventoryItem[]>;
  replaceCustomers(customers: Customer[]): Promise<void>;
  upsertCustomers(customers: Customer[]): Promise<void>;
  listCustomers(): Promise<Customer[]>;
  clearCatalogCache(): Promise<void>;
  clearAllData(): Promise<void>;
  pushMutation(m: OfflineMutation): Promise<void>;
  listMutations(): Promise<OfflineMutation[]>;
  updateAttempts(idempotencyKey: string, attempts: number): Promise<void>;
  removeMutation(idempotencyKey: string): Promise<void>;
  addConflict(c: QuarantinedConflict): Promise<void>;
  listConflicts(): Promise<QuarantinedConflict[]>;
  removeConflict(conflictId: string): Promise<void>;
}

/** Pure TypeScript in-memory driver for unit tests & non-SQLite fallback. */
export class MemoryStorageDriver implements OfflineStorageDriver {
  private kv = new Map<string, string>();
  private items: InventoryItem[] = [];
  private customers: Customer[] = [];
  private mutations: OfflineMutation[] = [];
  private conflicts: QuarantinedConflict[] = [];

  async init(): Promise<void> {}
  async getKv(key: string): Promise<string | null> {
    return this.kv.get(key) ?? null;
  }
  async setKv(key: string, value: string | null): Promise<void> {
    if (value === null) this.kv.delete(key);
    else this.kv.set(key, value);
  }
  async replaceItems(items: InventoryItem[]): Promise<void> {
    this.items = [...items];
  }
  async upsertItems(items: InventoryItem[]): Promise<void> {
    const byId = new Map(this.items.map((it) => [it.item_id, it]));
    for (const it of items) byId.set(it.item_id, it);
    this.items = Array.from(byId.values());
  }
  async listItems(): Promise<InventoryItem[]> {
    return [...this.items];
  }
  async replaceCustomers(customers: Customer[]): Promise<void> {
    this.customers = [...customers];
  }
  async upsertCustomers(customers: Customer[]): Promise<void> {
    const byId = new Map(this.customers.map((c) => [c.customer_id, c]));
    for (const c of customers) byId.set(c.customer_id, c);
    this.customers = Array.from(byId.values());
  }
  async clearCatalogCache(): Promise<void> {
    this.items = [];
    this.customers = [];
  }
  async clearAllData(): Promise<void> {
    this.kv.clear();
    this.items = [];
    this.customers = [];
    this.mutations = [];
    this.conflicts = [];
  }
  async listCustomers(): Promise<Customer[]> {
    return [...this.customers];
  }
  async pushMutation(m: OfflineMutation): Promise<void> {
    this.mutations.push({ ...m });
  }
  async listMutations(): Promise<OfflineMutation[]> {
    return this.mutations.map((m) => ({ ...m }));
  }
  async updateAttempts(idempotencyKey: string, attempts: number): Promise<void> {
    const found = this.mutations.find((m) => m.idempotencyKey === idempotencyKey);
    if (found) found.attempts = attempts;
  }
  async removeMutation(idempotencyKey: string): Promise<void> {
    this.mutations = this.mutations.filter((m) => m.idempotencyKey !== idempotencyKey);
  }
  async addConflict(c: QuarantinedConflict): Promise<void> {
    this.conflicts.push({ ...c });
  }
  async listConflicts(): Promise<QuarantinedConflict[]> {
    return [...this.conflicts];
  }
  async removeConflict(conflictId: string): Promise<void> {
    this.conflicts = this.conflicts.filter((c) => c.conflictId !== conflictId);
  }
}

/** Expo SQLite persistence driver implementing local_items, local_customers, pending_mutations & sync_conflicts. */
export class ExpoSqliteStorageDriver implements OfflineStorageDriver {
  private db: Awaited<ReturnType<typeof import("expo-sqlite").openDatabaseAsync>> | null = null;
  private initPromise: Promise<void> | null = null;

  async init(): Promise<void> {
    if (this.db) return;
    if (!this.initPromise) {
      this.initPromise = (async () => {
        const sqlite = await import("expo-sqlite");
        const database = await sqlite.openDatabaseAsync("khata_erp_offline.db");
        await database.execAsync(`
      CREATE TABLE IF NOT EXISTS kv_store (k TEXT PRIMARY KEY, v TEXT NOT NULL);
      CREATE TABLE IF NOT EXISTS local_items (item_id TEXT PRIMARY KEY, json TEXT NOT NULL);
      CREATE TABLE IF NOT EXISTS local_customers (customer_id TEXT PRIMARY KEY, json TEXT NOT NULL);
      CREATE TABLE IF NOT EXISTS pending_mutations (
        idempotency_key TEXT PRIMARY KEY,
        endpoint TEXT NOT NULL,
        payload TEXT NOT NULL,
        offline_receipt_ref TEXT,
        created_at_iso TEXT NOT NULL,
        attempts INTEGER NOT NULL DEFAULT 0
      );
      CREATE TABLE IF NOT EXISTS sync_conflicts (
        conflict_id TEXT PRIMARY KEY,
        idempotency_key TEXT NOT NULL,
        endpoint TEXT NOT NULL,
        payload TEXT NOT NULL,
        offline_receipt_ref TEXT,
        reason TEXT NOT NULL,
        status_code INTEGER NOT NULL,
        quarantined_at_iso TEXT NOT NULL
      );
    `);
        this.db = database;
      })();
    }
    try {
      await this.initPromise;
    } finally {
      if (!this.db) this.initPromise = null;
    }
  }

  async getKv(key: string): Promise<string | null> {
    await this.init();
    const row = await this.db!.getFirstAsync<{ v: string }>("SELECT v FROM kv_store WHERE k = ?", [key]);
    return row?.v ?? null;
  }

  async setKv(key: string, value: string | null): Promise<void> {
    await this.init();
    if (value === null) {
      await this.db!.runAsync("DELETE FROM kv_store WHERE k = ?", [key]);
    } else {
      await this.db!.runAsync("INSERT OR REPLACE INTO kv_store (k, v) VALUES (?, ?)", [key, value]);
    }
  }

  async replaceItems(items: InventoryItem[]): Promise<void> {
    await this.init();
    if (typeof this.db!.withTransactionAsync === "function") {
      await this.db!.withTransactionAsync(async () => {
        await this.db!.runAsync("DELETE FROM local_items");
        for (const it of items) {
          await this.db!.runAsync("INSERT OR REPLACE INTO local_items (item_id, json) VALUES (?, ?)", [it.item_id, JSON.stringify(it)]);
        }
      });
      return;
    }
    await this.db!.runAsync("DELETE FROM local_items");
    await this.upsertItems(items);
  }

  async upsertItems(items: InventoryItem[]): Promise<void> {
    await this.init();
    for (const it of items) {
      await this.db!.runAsync("INSERT OR REPLACE INTO local_items (item_id, json) VALUES (?, ?)", [it.item_id, JSON.stringify(it)]);
    }
  }

  async listItems(): Promise<InventoryItem[]> {
    await this.init();
    const rows = await this.db!.getAllAsync<{ json: string }>("SELECT json FROM local_items");
    return rows.map((r) => JSON.parse(r.json) as InventoryItem);
  }

  async replaceCustomers(customers: Customer[]): Promise<void> {
    await this.init();
    if (typeof this.db!.withTransactionAsync === "function") {
      await this.db!.withTransactionAsync(async () => {
        await this.db!.runAsync("DELETE FROM local_customers");
        for (const c of customers) {
          await this.db!.runAsync("INSERT OR REPLACE INTO local_customers (customer_id, json) VALUES (?, ?)", [c.customer_id, JSON.stringify(c)]);
        }
      });
      return;
    }
    await this.db!.runAsync("DELETE FROM local_customers");
    await this.upsertCustomers(customers);
  }

  async upsertCustomers(customers: Customer[]): Promise<void> {
    await this.init();
    for (const c of customers) {
      await this.db!.runAsync("INSERT OR REPLACE INTO local_customers (customer_id, json) VALUES (?, ?)", [c.customer_id, JSON.stringify(c)]);
    }
  }

  async clearCatalogCache(): Promise<void> {
    await this.init();
    await this.db!.execAsync("DELETE FROM local_items; DELETE FROM local_customers;");
  }

  async clearAllData(): Promise<void> {
    await this.init();
    await this.db!.execAsync("DELETE FROM kv_store; DELETE FROM local_items; DELETE FROM local_customers; DELETE FROM pending_mutations; DELETE FROM sync_conflicts;");
  }

  async listCustomers(): Promise<Customer[]> {
    await this.init();
    const rows = await this.db!.getAllAsync<{ json: string }>("SELECT json FROM local_customers");
    return rows.map((r) => JSON.parse(r.json) as Customer);
  }

  async pushMutation(m: OfflineMutation): Promise<void> {
    await this.init();
    await this.db!.runAsync(
      "INSERT OR REPLACE INTO pending_mutations (idempotency_key, endpoint, payload, offline_receipt_ref, created_at_iso, attempts) VALUES (?, ?, ?, ?, ?, ?)",
      [m.idempotencyKey, m.endpoint, JSON.stringify(m.payload), m.offlineReceiptRef ?? "", m.createdAtIso, m.attempts]
    );
  }

  async listMutations(): Promise<OfflineMutation[]> {
    await this.init();
    const rows = await this.db!.getAllAsync<{
      idempotency_key: string;
      endpoint: string;
      payload: string;
      offline_receipt_ref: string;
      created_at_iso: string;
      attempts: number;
    }>("SELECT * FROM pending_mutations ORDER BY created_at_iso ASC");
    return rows.map((r) => ({
      idempotencyKey: r.idempotency_key,
      endpoint: r.endpoint,
      payload: JSON.parse(r.payload),
      offlineReceiptRef: r.offline_receipt_ref || undefined,
      createdAtIso: r.created_at_iso,
      attempts: r.attempts
    }));
  }

  async updateAttempts(idempotencyKey: string, attempts: number): Promise<void> {
    await this.init();
    await this.db!.runAsync("UPDATE pending_mutations SET attempts = ? WHERE idempotency_key = ?", [attempts, idempotencyKey]);
  }

  async removeMutation(idempotencyKey: string): Promise<void> {
    await this.init();
    await this.db!.runAsync("DELETE FROM pending_mutations WHERE idempotency_key = ?", [idempotencyKey]);
  }

  async addConflict(c: QuarantinedConflict): Promise<void> {
    await this.init();
    await this.db!.runAsync(
      "INSERT OR REPLACE INTO sync_conflicts (conflict_id, idempotency_key, endpoint, payload, offline_receipt_ref, reason, status_code, quarantined_at_iso) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
      [c.conflictId, c.idempotencyKey, c.endpoint, JSON.stringify(c.payload), c.offlineReceiptRef ?? "", c.reason, c.statusCode, c.quarantinedAtIso]
    );
  }

  async listConflicts(): Promise<QuarantinedConflict[]> {
    await this.init();
    const rows = await this.db!.getAllAsync<{
      conflict_id: string;
      idempotency_key: string;
      endpoint: string;
      payload: string;
      offline_receipt_ref: string;
      reason: string;
      status_code: number;
      quarantined_at_iso: string;
    }>("SELECT * FROM sync_conflicts ORDER BY quarantined_at_iso DESC");
    return rows.map((r) => ({
      conflictId: r.conflict_id,
      idempotencyKey: r.idempotency_key,
      endpoint: r.endpoint,
      payload: JSON.parse(r.payload),
      offlineReceiptRef: r.offline_receipt_ref || undefined,
      reason: r.reason,
      statusCode: r.status_code,
      quarantinedAtIso: r.quarantined_at_iso
    }));
  }

  async removeConflict(conflictId: string): Promise<void> {
    await this.init();
    await this.db!.runAsync("DELETE FROM sync_conflicts WHERE conflict_id = ?", [conflictId]);
  }
}
