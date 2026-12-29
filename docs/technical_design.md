# Technical Design Specification
## Multi-Tenant White-Label Khatabook & Inventory ERP SaaS

**Document Version:** 2.0 (Frozen Baseline)  
**Status:** Approved & Frozen for Service Implementation  
**Related Spec:** [requirements_document.md](./requirements_document.md)  
**Confirmed Architecture Decisions:**
* **Backend:** 8 Go (Golang) Microservices using Hexagonal (Ports & Adapters) Architecture
* **Database:** MongoDB Atlas (Multi-Region Replica Set via GCP Private Service Connect)
* **Cloud & V1 Runtime:** Google Cloud Platform — **Cloud Run** (V1) inside private VPC (upgradeable to GKE Autopilot + Cloud Service Mesh in V2), Memorystore Redis (revocation & tenant status cache), Pub/Sub, Cloud KMS, Secret Manager, Cloud Armor, Cloud Storage (WORM), Cloud Trace/Monitoring
* **Web Frontend:** Next.js + TypeScript (Dynamic White-Label CSS Token Engine)
* **Mobile Frontend:** React Native (Expo / TypeScript) with Offline-First `expo-sqlite` Queue & Shared TS Packages
* **Tax & Localization:** India GST (`REGULAR | COMPOSITION | UNREGISTERED`, HSN, CGST/SGST intra-state, IGST inter-state, optional Cess) with multi-currency ready `int64` minor-unit schema
* **Branching & Costing:** Active multi-branch support (`branch_id` enforced on all operational records & `SecurityContext`, multi-branch creation & branch managers, cross-branch POS/slip lookup, Cashier 1-day branch lock) + Weighted Average Cost (WAC)

---

## 1. Monorepo Structure

```text
khata-erp/
├── backend/
│   ├── go.work                     # Go workspace linking shared pkg + all 8 services
│   ├── pkg/                        # Shared foundational Go libraries
│   │   ├── auth/                   # JWT/OIDC verification, RBAC permission checks, break-glass impersonation
│   │   ├── audit/                  # Hash-chained immutable audit event builder & publisher
│   │   ├── cache/                  # Unified Cache Store + zero-dep Memorystore Redis RESP2 client
│   │   ├── db/                     # MongoDB client, mandatory tenant_id + branch_id query guards, ACID txn helper
│   │   ├── gen/                    # Generated gRPC & Protobuf stubs for internal service-to-service RPCs
│   │   ├── gst/                    # India GST engine (CGST/SGST vs IGST, regimes, HSN, cess, paise rounding)
│   │   ├── httpx/                  # Hardened http.Server timeouts, MaxBytesReader, Security Headers, CORS & drain
│   │   ├── idempotency/            # HTTP Idempotency-Key middleware & Redis/Memory/Mongo store
│   │   ├── outbox/                 # Transactional Outbox pattern & relay worker for GCP Pub/Sub
│   │   ├── payment/                # Payment gateway provider abstraction (Razorpay / Cashfree) & signature verification
│   │   ├── ratelimit/              # Distributed Redis-backed multi-tier IP, Tenant & Offline-Sync rate limiter
│   │   ├── storage/                # Media & archive storage adapters (Cloudflare R2 / S3 / GCP Cloud Storage)
│   │   ├── telemetry/              # OpenTelemetry tracing, metrics, OTLP exporter & structured JSON logging
│   │   ├── tenant/                 # Tenant & branch SecurityContext propagation & validation
│   │   └── ulid/                   # Concurrent monotonic ULID generator & Crockford Base32 validator
│   └── services/
│       ├── gateway-bff/            # Edge API Gateway / BFF (REST/JSON, marketplace, media, payment failure/retry/webhook, pubsub push)
│       ├── tenant-service/         # Software Manager onboarding, white-label branding, GST regime, branch managers, quotas, feature flags
│       ├── iam-service/            # Users, Argon2id, MFA, rotating refresh tokens, lockout, custom roles, workspace switcher
│       ├── inventory-service/      # Item master, suppliers, supplier payments, purchase bills, WAC costing, stock reservations & ledger
│       ├── sales-service/          # POS checkout, GST invoices, customer_orders & PaymentAttempt traceback, durable Saga, cash shifts, returns/voids
│       ├── khatabook-service/      # Customer directory, append-only credit/debit ledger, FIFO aging, settlements
│       ├── reporting-service/      # Daily Profit, operating expenses, GSTR-1 & Monthly GST/GSTR-3B summaries, EOD snapshots, PDF/CSV/XLSX
│       └── audit-service/          # Hash-chained WORM audit persistence, GCS cold archive, WhatsApp/SMS/Email alerts
├── frontend/
│   ├── package.json                # npm workspace root
│   ├── packages/
│   │   ├── shared-types/           # Domain DTOs, RBAC permission constants, GST & currency helpers
│   │   ├── theme-tokens/           # Dynamic white-label theme generator (Web CSS vars & RN theme)
│   │   └── api-client/             # Typed fetch client with Idempotency-Key, X-Offline-Origin & W3C traceparent
│   └── apps/
│       ├── web/                    # Next.js App Router ERP, POS, /shop Marketplace, /orders & Platform Console (with CSP)
│       └── mobile/                 # React Native (Expo / TypeScript) Android/iOS app + Offline expo-sqlite Queue
├── infra/
│   ├── docker-compose.yml          # Local dev stack (MongoDB Replica Set, Pub/Sub emulator, Redis, OTel)
│   ├── docker-compose.deploy.yml   # Hardened VM deployment compose (internal-only backend ports, memory/CPU limits)
│   └── terraform/                  # GCP VPC, cloudrun.tf, load_balancer.tf, pubsub_and_psc.tf, monitoring.tf, variables.tf
└── Makefile                        # Unified lint, test, build, and local dev commands
```

---

## 2. Monetary & Data Integrity Standards

1. **Zero Floating-Point Money:** All monetary amounts (`unit_cost_paise`, `selling_price_paise`, `tax_amount_paise`, `round_off_paise`, `gross_profit_paise`, `running_balance_paise`) are stored as **`int64` in minor currency units** (e.g., **paise** for INR: `₹100.50` = `10050`), paired with ISO-4217 `currency_code` (default `"INR"`). Quantity fields requiring fractional units (e.g., `1.250 kg`) use fixed-point `int64` milli-units (`qty_milli = 1250`, scale `1000`).
2. **Globally Unique Transaction IDs (`txn_id`):** Every state-changing financial, purchase, expense, or stock action uses a **ULID** (`26-char` Crockford Base32, lexicographically time-sortable), generated at the client (for offline/idempotent safety) or edge service.
3. **Tenant-Scoped Sequential Document Numbers:** Human-readable numbers (`INV/26-27/000142`, `CN/26-27/000007`, `PUR/26-27/000031`, `KHT/26-27/000089`, `ADJ/26-27/000012`) are generated via atomic `findOneAndUpdate($inc: { seq: 1 })` on the `sequences` collection keyed by `(tenant_id, doc_type, fiscal_year)`. Offline mobile receipts hold a provisional `offline_receipt_ref` until the server assigns the official `invoice_number` on sync.
4. **Mandatory `tenant_id` & `branch_id` Isolation:** Every operational collection uses a compound index starting with `tenant_id` (and `branch_id` where branch-scoped). The Go `pkg/db` wrapper requires a `tenant.SecurityContext` and automatically injects `tenant_id` (plus `branch_id` restriction when the actor does not hold tenant-wide `*` branch scope) into every filter and insert document.

---

## 3. MongoDB Atlas Schema Design

### 3.1 Platform & Identity Collections
* **`tenants`**
  * `_id`: `string` (ULID `tenant_id`)
  * `tenant_code`: `string` (**unique index** — e.g., `sharma-traders-4821`)
  * `custom_domain`: `string` (sparse unique index — e.g., `erp.sharmatraders.in`)
  * `company_name`: `string` (**non-unique** — multiple clients can share identical names)
  * `status`: `PROVISIONING | ACTIVE | SUSPENDED | ARCHIVED` (plus `TRIAL` subscription tier handling)
  * `default_branch_id`, `currency_code`, `timezone`, `costing_method` (`WAC`)
  * `tax_profile`: `{ gst_regime: "REGULAR" | "COMPOSITION" | "UNREGISTERED", gstin, legal_name, state_code, postal_code, gst_enabled, tax_inclusive_retail, enable_round_off }`
  * `branding`: `{ logo_light_url, logo_dark_url, favicon_url, stamp_url, shop_image_url, primary_hex, secondary_hex, accent_hex, invoice_header, invoice_footer }`
  * `settings`: `{ currency_code, timezone, negative_stock_policy: "BLOCK" | "WARN" | "ALLOW_AND_FLAG_RECONCILIATION", split_refund_precedence: "KHATA_FIRST" | "CASH_FIRST", eod_cutoff_hour, costing_method: "WAC" }`
  * `plan`: `{ tier, max_users, max_skus, max_branches, storage_mb, features: []string, ...plan slab fields }`
  * `schema_version`, `created_at`, `updated_at`

* **`platform_config`**: `{ _id, subscription_tiers/slabs, updated_at }` *(SaaS plan & quota defaults managed via `/platform`)*

* **`users`**
  * `_id`: `string` (`user_id` ULID)
  * `name`: `string`, `postal_code`: `string`, `city`: `string`, `address`: `string`, `account_type`: `string`
  * `email`: `string` (encrypted), `email_hash`: `string` (HMAC blind index), `phone`: `string` (encrypted), `phone_hash`: `string` (HMAC blind index), `phone_search_tokens`: `[]string` (HMAC-SHA256 blind tokens), `verified_phones`: `[]string`
  * `password_hash`: `string` (Argon2id), `active`: `bool`, `created_at`
  * `mfa_enabled`: `bool`, `mfa_secret_enc`: `string` (Randomized CSFLE / GCP KMS)
  * `platform_role`: `NONE | SOFTWARE_MANAGER | PLATFORM_AUDITOR`
  * `token_version`: `int64` (incremented on forced logout/password reset to invalidate active sessions via revocation cache and checked on refresh)

* **`refresh_tokens`**
  * Index: `{ user_id: 1, device_id: 1 }`, TTL index on `expires_at`
  * Fields: `token_id`, `user_id`, `tenant_id`, `token_version`, `token_hash`, `device_id`, `family_id`, `revoked_at`, `expires_at`

* **`tenant_memberships`** (enables one user to belong to multiple tenants, even with identical company names)
  * Index: `{ user_id: 1, tenant_id: 1 }` (unique), `{ tenant_id: 1, status: 1 }`
  * Fields: `tenant_id`, `tenant_code`, `company_name`, `user_id`, `email`, `phone`, `branch_ids: []string` (`["*"]` or specific IDs), `role_id`, `role_name`, `status: ACTIVE | INVITED | PENDING | SUSPENDED`, `created_at`

* **`roles`**
  * Index: `{ tenant_id: 1, name: 1 }` (unique)
  * Fields: `role_id`, `tenant_id`, `name`, `is_system`, `permissions: []string` (e.g., `sales:invoice:create`, `inventory:cost:read`, `expenses:entry:create`)

### 3.2 Operational Collections (Strict `tenant_id` + `branch_id` Scoped)
* **`branches`**: `{ _id (branch_id), tenant_id, name, code, state_code, is_default, address, manager_user_id, manager_name, manager_email }`
* **`items`**
  * Indexes: `{ tenant_id: 1, sku: 1 }` (unique), `{ tenant_id: 1, barcode: 1 }` (sparse), `{ tenant_id: 1, name: "text" }`
  * Fields: `item_id`, `tenant_id`, `branch_id`, `sku`, `barcode`, `name`, `category`, `hsn_code`, `tax_category` (`TAXABLE | EXEMPT | NIL_RATED | NON_GST`), `gst_rate_bps` (e.g., `1800` = 18.00%), `cess_bps`, `uom`, `current_stock_milli`, `reorder_level_milli`, `wac_cost_paise`, `selling_price_paise`, `offer_label`, `offer_discount_bps`, `offer_discount_paise`, `image_url`, `tax_inclusive`, `active`, `schema_version`, `updated_at`
* **`stock_movements`** *(Append-Only)*
  * Index: `{ tenant_id: 1, item_id: 1, created_at: -1 }`, `{ tenant_id: 1, txn_id: 1 }`
  * Fields: `movement_id`, `tenant_id`, `branch_id`, `item_id`, `txn_id`, `movement_type` (`OPENING | PURCHASE_IN | SALE_OUT | RETURN_IN | ADJUSTMENT_POS | ADJUSTMENT_NEG | DAMAGE`), `qty_delta_milli`, `balance_after_milli`, `unit_cost_paise`, `reason_code`, `actor_id`, `created_at`
* **`stock_reservations`** *(2-Phase Saga Safety)*
  * Index: `{ tenant_id: 1, txn_id: 1 }` (unique), `{ status: 1, expires_at: 1 }`
  * Fields: `reservation_id`, `tenant_id`, `branch_id`, `txn_id`, `lines: [{ item_id, qty_milli, unit_wac_paise }]`, `status` (`RESERVED | CONFIRMED | RELEASED`), `expires_at`, `created_at`, `updated_at`
* **`suppliers`**
  * Index: `{ tenant_id: 1, phone_hash: 1 }` (unique sparse)
  * Fields: `supplier_id`, `tenant_id`, `branch_id`, `name`, `phone` (Deterministic CSFLE), `gstin` (Deterministic CSFLE), `state_code`, `payable_balance_paise`, `active`, `created_at`
* **`supplier_payments`** *(Supplier Settlements)*
  * Index: `{ tenant_id: 1, supplier_id: 1, created_at: -1 }`
  * Fields: `payment_id`, `tenant_id`, `branch_id`, `supplier_id`, `txn_id`, `amount_paise`, `payment_mode`, `notes`, `actor_id`, `created_at`
* **`purchase_bills`** *(Restock / Stock-In & Input GST)*
  * Index: `{ tenant_id: 1, doc_number: 1 }` (unique), `{ tenant_id: 1, txn_id: 1 }` (unique), `{ tenant_id: 1, business_date: 1 }`
  * Fields: `purchase_id`, `tenant_id`, `branch_id`, `txn_id`, `doc_number` (`PUR/...`), `supplier_id`, `supplier_invoice_no`, `business_date`, `lines: [{ item_id, qty_milli, unit_cost_paise, taxable_paise, cgst_paise, sgst_paise, igst_paise, cess_paise, line_total_paise }]`, `taxable_total_paise`, `itc_tax_total_paise`, `grand_total_paise`, `payment_mode` (`CASH | BANK_UPI | CREDIT_PAYABLE`), `actor_id`, `created_at`
* **`customers`**
  * Index: `{ tenant_id: 1, phone_hash: 1 }` (unique), `{ tenant_id: 1, phone_search_tokens: 1 }`
  * Fields: `customer_id`, `tenant_id`, `branch_id`, `name`, `phone` (Deterministic CSFLE), `phone_hash` (HMAC blind index), `phone_search_tokens`, `gstin` (Deterministic CSFLE, optional), `state_code`, `credit_limit_paise`, `current_balance_paise` (positive = customer owes business; negative = advance credit), `last_activity_at`
* **`khata_entries`** *(Append-Only Ledger)*
  * Index: `{ tenant_id: 1, customer_id: 1, created_at: -1 }`, `{ tenant_id: 1, txn_id: 1 }`
  * Fields: `entry_id`, `tenant_id`, `branch_id`, `customer_id`, `txn_id`, `doc_number` (`KHT/...`), `direction` (`DEBIT` = You Gave / `CREDIT` = You Got), `amount_paise`, `running_balance_paise`, `source_type` (`CREDIT_SALE | MANUAL_GAVE | PAYMENT_GOT | RETURN_CREDIT | REVERSAL`), `payment_mode`, `linked_invoice_id` (optional), `notes`, `reversal_of_entry_id`, `actor_id`, `created_at`
* **`sales_invoices`** *(Immutable once Finalized)*
  * Index: `{ tenant_id: 1, invoice_number: 1 }` (unique), `{ tenant_id: 1, txn_id: 1 }` (unique), `{ tenant_id: 1, business_date: 1, status: 1 }`
  * Fields: `invoice_id`, `tenant_id`, `branch_id`, `shift_id`, `txn_id`, `invoice_number`, `offline_receipt_ref` (optional), `business_date` (`YYYY-MM-DD`), `customer_id`, `customer_gstin`, `place_of_supply_state`, `gst_regime_snapshot`, `lines`: `[{ item_id, sku, name, hsn_code, tax_category, qty_milli, unit_price_paise, line_discount_paise, bill_discount_share_paise, taxable_paise, gst_rate_bps, cgst_paise, sgst_paise, igst_paise, cess_paise, line_total_paise, unit_wac_cost_paise, line_cogs_paise, line_gross_profit_paise }]`, `taxable_total_paise`, `discount_total_paise`, `tax_total_paise` (`cgst`, `sgst`, `igst`, `cess`), `round_off_paise`, `grand_total_paise`, `cogs_total_paise`, `gross_profit_paise`, `payments`: `{ cash_paise, digital_paise, credit_to_khata_paise }`, `status` (`FINALIZED | VOIDED | PARTIAL_RETURN | FULL_RETURN | NEEDS_RECONCILIATION`), `offline_origin` (`bool`), `price_drift_detected` (`bool`), `cashier_id`, `created_at`
* **`sales_returns`** *(Credit Notes & Voids — Immutable)*
  * Index: `{ tenant_id: 1, credit_note_number: 1 }` (unique), `{ tenant_id: 1, original_invoice_id: 1 }`, `{ tenant_id: 1, business_date: 1 }`
  * Fields: `return_id`, `tenant_id`, `branch_id`, `shift_id`, `txn_id`, `credit_note_number` (`CN/...`), `original_invoice_id`, `return_type` (`VOID | PARTIAL_RETURN | FULL_RETURN`), `business_date`, `lines: [{ item_id, qty_milli, unit_wac_cost_paise, taxable_reversed_paise, cgst_reversed_paise, sgst_reversed_paise, igst_reversed_paise, cess_reversed_paise, cogs_reversed_paise, profit_reversed_paise }]`, `round_off_reversed_paise`, `total_refund_paise`, `refund_breakdown`: `{ khata_credit_reduced_paise, cash_refund_paise, digital_refund_paise, store_credit_paise }`, `reason_code`, `approved_by`, `actor_id`, `created_at`
* **`sale_sagas`** *(Durable Cross-Service Coordinator)*
  * Index: `{ tenant_id: 1, txn_id: 1 }` (unique), `{ state: 1, updated_at: 1 }`
  * Fields: `saga_id`, `tenant_id`, `txn_id`, `state` (`INITIATED | STOCK_RESERVED | KHATA_POSTED | COMMITTED | COMPENSATING | ROLLED_BACK | FAILED`), `request_snapshot`, `last_error`, `retry_count`, `created_at`, `updated_at`
* **`customer_orders`** *(Hyperlocal Marketplace Orders & Payment Failure Traceback)*
  * Index: `{ tenant_id: 1, order_number: 1 }`, `{ customer_user_id: 1, created_at: -1 }`
  * Fields: `order_id`, `order_number` (`ORD/...`), `tenant_id`, `branch_id`, `customer_user_id`, `customer_name`, `customer_phone`, `delivery_mode` (`DELIVERY | PICKUP`), `payment_mode` (`PAY_ONLINE | PAY_ON_DELIVERY`), `payment_status`, `status`, `items`, `payment_attempts: [PaymentAttempt]` (tracking gateway, provider IDs, failure error code, reason, step, source), failure traceback metadata, `invoice_id`, `created_at`, `updated_at`
* **`cash_shifts`** *(POS Cash Drawer Reconciliation)*
  * Index: `{ tenant_id: 1, branch_id: 1, opened_at: -1 }`, `{ tenant_id: 1, cashier_id: 1, status: 1 }`
  * Fields: `shift_id`, `tenant_id`, `branch_id`, `cashier_id`, `status` (`OPEN | CLOSED`), `opening_float_paise`, `cash_sales_paise`, `cash_khata_collected_paise`, `cash_refunds_paise`, `cash_drawer_expenses_paise`, `expected_cash_paise`, `counted_cash_paise`, `variance_paise`, `opened_at`, `closed_at`
* **`expenses`** *(Daily Operating Expenses)*
  * Index: `{ tenant_id: 1, branch_id: 1, business_date: 1 }`
  * Fields: `expense_id`, `tenant_id`, `branch_id`, `txn_id`, `business_date`, `category`, `description`, `amount_paise`, `payment_mode` (`CASH_DRAWER | PETTY_CASH | BANK_UPI`), `shift_id` (required when `CASH_DRAWER`), `receipt_url`, `actor_id`, `created_at`
* **`offline_conflicts`** *(Non-Blocking Mobile Sync Quarantine)*
  * Index: `{ tenant_id: 1, status: 1, created_at: -1 }`, `{ tenant_id: 1, txn_id: 1 }` (unique)
  * Fields: `conflict_id`, `tenant_id`, `branch_id`, `txn_id`, `idempotency_key`, `device_id`, `endpoint`, `conflict_reason` (`INSUFFICIENT_STOCK | CREDIT_LIMIT_EXCEEDED | PRICE_DRIFT`), `payload_snapshot`, `status` (`OPEN | RESOLVED | VOIDED`), `resolved_by`, `resolution_note`, `created_at`
* **`daily_eod_snapshots`** *(Immutable End-of-Day Report Snapshot)*
  * Index: `{ tenant_id: 1, branch_id: 1, business_date: 1 }` (unique)
  * Fields: `snapshot_id`, `tenant_id`, `branch_id`, `business_date`, `closed_by`, `closed_at`, `sales_summary` (`invoice_count`, `gross_sales_paise`, `returns_paise`, `net_sales_paise`, `tax_collected_paise`, `round_off_net_paise`, `cash_paise`, `digital_paise`, `credit_khata_paise`), `profit_summary` (`net_taxable_revenue_paise`, `cogs_paise`, `gross_profit_paise`, `damage_writeoff_paise`, `operating_expense_paise`, `net_profit_paise`, `margin_bps`), `cash_reconciliation` (`shift_ids`, `expected_cash_paise`, `counted_cash_paise`, `variance_paise`), `inventory_snapshot`: `[{ item_id, sku, opening_milli, in_milli, out_milli, closing_milli, closing_value_paise }]`
* **`reporting_projected_sales`** *(Event-Projected Sales Stream for Reporting)*
  * Index: `{ tenant_id: 1, branch_id: 1, business_date: 1 }`, `{ tenant_id: 1, txn_id: 1 }`
  * Fields: `invoice_id`, `tenant_id`, `branch_id`, `txn_id`, `business_date`, `customer_gstin` (encrypted at rest), `taxable_total_paise`, `tax_total_paise`, `grand_total_paise`, `created_at`
* **`idempotency_keys`** *(TTL index)*, **`outbox_events`**, **`sequences`**, **`audit_logs`** *(Append-Only with `prev_audit_hash` & `integrity_hash`)*

---

## 4. India GST, Returns & Daily Profit Calculation Rules

### 4.1 India GST Engine (`pkg/gst`)
* **Regime Check:**
  * `REGULAR`: Computes tax per line based on `tax_category`. `TAXABLE` items apply `gst_rate_bps` (+ optional `cess_bps`).
  * `COMPOSITION` / `UNREGISTERED`: `cgst = sgst = igst = cess = 0` on sales invoices; print statutory composition notice.
* **Place of Supply Default:** When `customer_id` is absent or lacks a `state_code` (walk-in B2C POS), `place_of_supply_state` defaults to the branch's `state_code` (intra-state).
* **Intra-State (`seller_state == place_of_supply_state`):** Tax splits deterministically into **CGST** (`floor(tax / 2)`) + **SGST** (`tax - cgst`).
* **Inter-State (`seller_state != place_of_supply_state`):** Full GST is booked under **IGST** (`100%`).
* **Discount & Tax-Inclusive Ordering:** Line trade discounts and pro-rated bill discounts are deducted from gross amount *before* extracting taxable value (`net = gross - discount`, `taxable = roundHalfUp(net * 10000 / (10000 + rate_bps))`, `tax = net - taxable`).
* **Invoice Round-Off:** If `enable_round_off` is true, `grand_total_paise` rounds to the nearest `100` paise (`₹1`) and `round_off_paise` (`-50` to `+50`) is stored separately—never altering taxable value or GST amounts.

### 4.2 Sales Return WAC & Split-Payment Refund Rules
* **WAC Restoration:** Returned items re-enter stock (`RETURN_IN`) at the **exact `unit_wac_cost_paise` snapshotted on the original `sales_invoices` line**, recalculating item WAC cleanly via weighted average without distorting historical margins.
* **Split-Payment Refund Precedence (`KHATA_FIRST` default):** On partial or full returns against a split-payment invoice, `total_refund_paise` reduces any unsettled `credit_to_khata_paise` receivable on the customer's Khata ledger first (`RETURN_CREDIT` entry), and only the remaining balance (if any) is refunded via Cash/Digital/Store Credit.

### 4.3 Daily Profit Formula
$$\text{Line Taxable Value} = \text{Qty} \times \text{Unit Price} - \text{Allocated Discounts} \quad (\text{net of GST \& Round-Off})$$
$$\text{Line COGS} = \text{Qty} \times \text{WAC Cost at Sale}$$
$$\text{Gross Profit} = \sum \text{Net Taxable Revenue (Sales - Returns)} - \sum \text{Net COGS (Sales - Returns)}$$
$$\text{Net Daily Profit} = \text{Gross Profit} - \text{Stock Damage / Shrinkage Write-Offs} - \text{Recorded Operating Expenses}$$

---

## 5. Security, Telemetry, Saga & Offline Sync Blueprint

* **Network & Database Security:** Cloud Run workloads sit inside a private VPC (Serverless VPC Access) and connect to MongoDB Atlas exclusively over **GCP Private Service Connect (PSC)**—no public Atlas IP allowlists.
* **Revocation & Tenant Status Cache:** Memorystore Redis holds revoked `user_id`/`token_version` and suspended `tenant_id` entries, updated immediately via Pub/Sub events from `iam-service` and `tenant-service` and checked on every request at `gateway-bff`.
* **Cloud Armor & WAF:** Global External HTTPS Load Balancer + **Google Cloud Armor** (`adaptive_protection_config` L7 DDoS defense, OWASP CRS `sqli`/`xss`/`rce`/`scannerdetection`, and IP `rate_based_ban` on `/api/v1/auth/*`), enforcing TLS 1.3.
* **Gateway Hardening & Multi-Tier Rate Limiting:** All Go HTTP servers run `httpx.NewHardenedServer` (5s `ReadHeaderTimeout`, 15s `ReadTimeout`, 30s `WriteTimeout`, 64 KB header cap, `1 MB` `MaxBytesReader`, defensive `X-Frame-Options`/`CSP`/`HSTS` headers, graceful `SIGTERM` drain), enforcing strict production `ALLOWED_ORIGINS` CORS allowlists, strict HMAC verification (`x-khata-internal-ts`, `x-khata-internal-sig`) on `/internal/v1/*`, and `PUBSUB_VERIFICATION_TOKEN` on Pub/Sub push endpoints. `gateway-bff` enforces Redis-backed `pkg/ratelimit` (fail-closed Redis startup in `ENV=production`) across pre-auth IP (`AuthIPPolicy`, `PublicIPPolicy` via trusted `X-Forwarded-For` hops) and post-auth per-`tenant_id` quotas (plus `429 ACCOUNT_LOCKED` 15-minute lockout after 5 consecutive failed logins and dedicated `OfflineSyncBurst` for `X-Offline-Origin: true` reconnect flushes). Customer tokens use a `24h` (`86400s`) TTL (`15m` for ERP staff) and refresh rotation verifies `TokenVersion`. Formula-safe `csvSafe` escaping protects CSV exports, and Next.js sets strict Content-Security-Policy (CSP) headers.
* **UX, Accessibility & Mobile Hardening:** Web uses `ConfirmDialog` for destructive actions (e.g., session revocation, order cancellation, workspace deactivation), `ErrorBoundary`, responsive `.kh-grid-3` layouts, opt-in browser geolocation, and accessible modals (ARIA attributes + `Escape` close). Mobile implements `MobileErrorBoundary`, `KeyboardAvoidingView`, scrollable bottom tabs, Android hardware `BackHandler` confirmation, `Alert.alert` dialogs, and one-tap online payment retry.
* **International Multi-Region Readiness & Terraform Hardening:** Terraform parameterizes `deployment_regions` (starting with `["asia-south1"]`, expandable to `["asia-south1", "europe-west1", "us-central1"]`) with regional VPC subnets, VPC Access Connectors, and HA Memorystore Redis clusters behind a single Anycast Global HTTPS LB (`google_compute_global_address`) + optional Cloud Armor (`enable_cloud_armor` default `false`), `require_admin_mfa`, `data_encryption_key_secret`, `pubsub_verification_token_secret`, and GCP Cloud Monitoring dashboards/alerts (`infra/terraform/monitoring.tf`), while `tenants.currency_code`, `tenants.timezone`, and `int64` minor currency units remain region-agnostic.
* **KMS, Secrets & Searchable Application-Layer Field Encryption:** MongoDB connection strings, JWT/HMAC keys, and third-party SMS/WhatsApp secrets reside in **GCP Secret Manager** (`HMAC_BLIND_INDEX_KEY` mandatory in `ENV=production`); GCS audit buckets use **Cloud KMS CMEK**; and all sensitive PII/secrets stored in MongoDB (`users`, `tenant_memberships`, `support_consents`, `tenants.tax_profile`, `branches`, `customers`, `khata_entries.notes`, `suppliers`, `sales_invoices.customer_gstin`, `customer_orders`, `offline_conflicts.resolution_note`, `expenses.description`, `reporting_projected_sales.customer_gstin`, `audit_logs`, `notifications`, and `outbox_events.payload`) are encrypted at the application/repository layer (`auth.DataCipher`) before write and decrypted on read using a configurable cipher (`DATA_ENCRYPTION_ALGORITHM`: `AES-256-GCM` default, `CHACHA20-POLY1305`, or `XCHACHA20-POLY1305`, plus optional `DATA_ENCRYPTION_KEY`), paired with HMAC-SHA256 blind indexes (`email_hash`, `phone_hash`, `phone_search_tokens`) so exact lookups and search continue to work without exposing plaintext at rest.
* **Durable Saga & EOD Watermark:** `sales-service` persists `sale_sagas` state transitions and runs a background recovery reconciler to resolve crashed/timed-out `INV` reservations or `KHA` postings via `txn_id` idempotency. `reporting-service` seals `daily_eod_snapshots` only after verifying zero `PENDING` outbox events remain before the cutoff timestamp and cross-checking authoritative finalized documents, and computes `ComputeGSTRSummary` (slab-wise by `gst_rate_bps`) and `ComputeMonthlyGSTReport` (Output Tax minus Eligible ITC / GSTR-3B Net Payable).
* **End-to-End Observability, Containers & CI/CD:** Every service exposes `/readyz` dependency readiness probes, `/metrics` Prometheus telemetry, configurable `LOG_LEVEL`, and an `OTLPExporter` tracing pipeline. Every HTTP request starts with W3C `traceparent` at the Gateway BFF (or Web/Mobile client) and propagates through Go `context.Context`, internal HTTP/gRPC headers, MongoDB command monitors, and Pub/Sub attributes. `infra/docker-compose.deploy.yml` binds backend services (`8081`/`8082`) internally with memory/CPU limits, and CI/CD runs `gofmt`, `go vet`, tests, `next build`, Trivy scans (`aquasecurity/trivy-action@v0.36.0`), and `@khata/web`-scoped `npm audit`.
* **Offline-First Mobile Sync & Conflict Quarantine:** React Native stores encrypted `expo-sqlite` tables (`local_items`, `local_customers`, `pending_mutations`). Each offline sale or Khata entry receives a client-generated ULID `txn_id`, `Idempotency-Key`, and provisional `offline_receipt_ref`. On sync (`X-Offline-Origin: true`), `OfflineSyncQueue` never head-of-line blocks on `409`/`422` conflicts: stock or credit-limit conflicts are persisted into `offline_conflicts` (with invoice status `NEEDS_RECONCILIATION`) for supervisor resolution, while the queue advances to subsequent mutations.
