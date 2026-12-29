# Software Requirements & Architecture Specification (SRS)
## Multi-Tenant White-Label Khatabook & Inventory ERP SaaS

**Document Version:** 2.0 (Frozen Baseline)  
**Status:** Approved & Frozen for Service Implementation  
**Target Stack:** Go (Golang) Microservices | MongoDB Atlas | Google Cloud Platform (GCP) | Web (Next.js) & Mobile (React Native / Expo)

---

## 1. Executive Summary & Product Vision

This document defines the complete functional, non-functional, security, compliance, and architectural requirements for a **next-generation, multi-tenant SaaS ERP platform** that fuses the effortless UX of **Khatabook** (digital customer credit/debit ledgers) with structured **Inventory Management, Suppliers/Purchases, Daily Sales (POS/Billing), Cash Shift Reconciliation, Daily Profit Analytics, and Automated End-of-Day (EOD) Reporting**.

### Core Design Philosophy
1. **Zero-Friction User Expectation ("Feels Like What They Expect"):** A shopkeeper or cashier records a sale or credit entry in under 3 taps, while an accountant or business owner sees double-entry-grade accuracy, item-wise COGS, and real-time net profit.
2. **Financial & Audit Integrity First:** No financial transaction or stock movement is ever silently edited or deleted. Every action is idempotent, globally uniquely identifiable, trace-linked, and compensated via explicit reversals/adjustments.
3. **True White-Label Multi-Tenancy:** Multiple businesses—even with **identical company names**—operate in strict isolation with custom branding, custom roles, and zero cross-tenant leakage.
4. **Built for Future Velocity:** Clean/Hexagonal Go microservices decoupled via domain events allow new capabilities (e.g., automated GST portal filing, multi-warehouse transfers, loyalty, WhatsApp bots, AI demand forecasting) to be plugged in without rewriting core services.

---

## 2. Multi-Tenancy, Onboarding & White-Labeling Model

### 2.1 Tenant Isolation & Duplicate Company Name Support
* **Non-Unique Display Names:** Multiple clients with the exact same `company_name` (e.g., two unrelated businesses named *"Sharma Traders"*) **MUST** be supported seamlessly.
* **Immutable Identity:** Every tenant is assigned a globally unique `tenant_id` (ULID) at provisioning and a unique login identifier (`tenant_code`, e.g., `sharma-traders-4821`, or custom subdomain `sharma4821.app.domain.com` / custom CNAME).
* **Login Resolution:** When a user authenticates with email/phone + password/OTP:
  * If accessing via a branded subdomain/custom domain, `tenant_id` is resolved automatically.
  * If accessing via the shared portal/mobile app and the user belongs to multiple tenants (or tenants with matching names), the UI presents a **Workspace Switcher** showing `company_name`, `tenant_code`, logo, and city/branch to disambiguate cleanly.
* **Strict Data Boundary:** Every database collection, cache key, storage prefix, and message payload carries `tenant_id` (and `branch_id` for operational records). Repository layers enforce mandatory `tenant_id` (and authorized `branch_ids`) injection from verified auth context—raw queries without tenant scoping are rejected at compile/lint/runtime middleware levels.

### 2.2 Platform & Client Hierarchy

```mermaid
flowchart TD
    P["Platform Tier (Software Manager / SaaS Operator)"]
    P --> T1["Client A: Sharma Traders (tenant_id: 01J...A1)"]
    P --> T2["Client B: Sharma Traders (tenant_id: 01J...B2)"]
    T1 --> A1["Tenant Admin (Rebranding, User Onboarding, Roles)"]
    A1 --> B1["Branch / Store 1 (Default Branch + Manager)"]
    A1 --> B2["Branch / Store N (Multi-Branch Quota & Isolation)"]
    B1 --> U1["Inventory Manager"]
    B1 --> U2["Cashier / Sales Operator"]
    B1 --> U3["Accountant / Auditor"]
```

### 2.3 Software Manager (SaaS Operator) Capabilities
* **Client Onboarding & Lifecycle:** Create tenant workspaces, assign initial Tenant Admin credentials/invite link, configure subscription tier, hard resource quotas (`max_users`, `max_skus`, `max_branches`, `storage_mb`), and feature flags.
* **Tenant States:** `PROVISIONING` -> `ACTIVE` -> `SUSPENDED` (blocks mutations and optionally locks reads immediately via Gateway revocation/status cache on non-payment/abuse) -> `ARCHIVED` (encrypted export & statutory retention).
* **Support Impersonation (Break-Glass):** Software Managers **cannot** silently view tenant business data. Support access requires an explicit time-bound support token/consent from the Tenant Admin, and every action is dual-logged (`actor_id` + `impersonator_id`).

### 2.4 Tenant Admin Capabilities & Rebranding (White-Labeling)
* **User Onboarding & Access Governance:** Invite users via email/SMS, activate/deactivate accounts, assign built-in or custom roles scoped to specific `branch_ids`, and revoke active sessions immediately (enforced within seconds at the Gateway even within short JWT TTLs).
* **Company Rebranding Studio:**
  * Upload company logo (light/dark variants), favicon, and digital stamp/signature for invoices.
  * Configure primary, secondary, and accent UI theme colors (propagated via dynamic CSS tokens on Web and theme payload on Mobile).
  * Customize invoice/receipt headers, footers, terms & conditions, GST regime (`REGULAR | COMPOSITION | UNREGISTERED`), GSTIN/state code, round-off policy, currency symbol, decimal precision, and timezone.
  * Optional custom domain (`erp.clientcompany.com`) or branded subdomain routing.

---

## 3. World-Standard Menu & Role-Based Access Control (RBAC)

### 3.1 World-Standard Information Architecture (Menus)
The navigation adapts dynamically to the user's granted permissions so users only see what they are authorized to operate, following standard ERP ergonomics (left sidebar on Web; bottom primary tabs + "More" drawer on Mobile; global `Ctrl+K` / search bar across SKUs, Customers, Suppliers, and Transaction IDs):

| Menu Group | Sub-Menus / Views | Primary Purpose |
| :--- | :--- | :--- |
| **1. Home / Dashboard** | Today's Pulse, Quick Actions | Live sales total, cash vs. credit split, today's profit, low-stock alerts, receivables summary, 1-click "New Sale" & "Add Khata Entry"; Cashier-scoped Dashboard (`CashierWorkspace`). |
| **2. Point of Sale & Sales** | Quick Sale (POS), Online Orders (`/orders`), Cash Shifts, Sales History, Returns & Credit Notes | Cross-branch barcode/search checkout, Invoice/Slip lookup for pickup orders, storefront order gathering/discounting/invoicing, Razorpay/Cashfree failure traceback & retry, cash/UPI/credit split, shift float & drawer close, partial/full return/void workflow. |
| **3. Khatabook (Ledgers)** | Customer Directory, Customer Ledger, Due Reminders, Settlements | Running credit/debit balances ("You Gave" / "You Got"), customer profile edits, `CASH`/`UPI`/`BANK_TRANSFER` payment receipts, PDF/WhatsApp statements, FIFO aging & credit limits. |
| **4. Inventory & Purchases** | Item Catalog, Stock Movements, Purchase Bills (Stock-In), Suppliers & Settlements | Branch-isolated SKU master (barcode, cess, item image CDN), immutable movement history, multi-line purchase bills (WAC), supplier payable balances & settlements. |
| **5. Daily Close & Reports** | Sealed EOD Viewer, EOD Closing Wizard, Daily Sales/Profit/Expenses, GST Summary | Reconcile physical cash & closing stock, record `CASH_DRAWER`/`PETTY_CASH`/`BANK_UPI` expenses, inspect sealed EOD snapshots, compute Monthly GST Liability & ITC (GSTR-3B), export EOD PDF/CSV/XLSX + GSTR/Monthly GST/Profit formula-safe CSVs. |
| **6. Audit & Traceability** | Transaction Explorer, Offline Conflict Queue, Activity Audit Log, WORM Archive | Filter by `entity_type` (`customer_order`, etc.) / `Txn ID`, inspect `Details / Failure Traceback` (`after_state`), trigger GCS WORM archival, resolve quarantined offline conflicts, inspect notification receipts & messages. |
| **7. Administration & Settings** | Users & Roles, Company Branding, Tax & Invoice Settings, Branches, Counter Settings (`/settings`) | Multi-branch creation & branch managers (enforcing platform limits), `TENANT_ADMIN` owner-only creation guard, immediate session revocation, white-labeling + revert snapshot, per-device counter preferences & Cashier 1-day branch lock. |
| **8. Platform Console & Storefront** | Client Directory (`/platform`) & Nearby Shops (`/shop`) | SaaS Platform Console (`SOFTWARE_MANAGER` tier/slab quotas & consent impersonation) and Customer Hyperlocal Storefront (`/shop` PIN discovery & order tracking). |

### 3.2 Granular RBAC & Permission Matrix
Permissions follow the format `<module>:<resource>:<action>` (e.g., `inventory:item:adjust`, `sales:invoice:void`, `expenses:entry:create`, `reports:profit:read`).

| Role | Scope & Default Responsibilities |
| :--- | :--- |
| **Software Manager** *(Platform)* | Onboard/suspend clients, manage plans/quotas, view platform health & audit logs. Zero direct access to tenant financial data without audited consent. |
| **Tenant Admin** *(Client)* | Full control within their `tenant_id`: rebrand company, onboard users, define custom roles, configure taxes/settings, resolve offline conflicts, access all operational & audit reports. |
| **Store / Inventory Manager** | Manage item catalog, suppliers, purchase bills (stock-in), stock adjustments (within threshold), resolve stock conflicts, view inventory EOD reports. Cannot alter financial settings or view admin billing. |
| **Cashier / Sales Operator** | Open/close own cash shift, create daily sales, process standard returns (if granted), record customer payments in Khatabook. Cannot view cost prices/profit margins or delete/void finalized sales without supervisor approval. |
| **Accountant / Auditor** | Read-only across Sales, Purchases, Inventory, Khatabook, Daily Profit, Expenses, EOD Reports, GST Summaries, and Audit Logs; export financial statements; approve reconciliations. |
| **Custom Roles** | Tenant Admins can clone any template and toggle individual permissions (e.g., *"Hide Purchase Cost & Profit Margin from Sales Staff"*). |

---

## 4. Functional Requirements

### 4.1 Inventory & Purchase Management (`INV`)
* **FR-INV-01 (Item Master):** Create/update SKUs with Name, Unique SKU Code, Barcode/QR, Category, HSN/SAC Code, Tax Category (`TAXABLE | EXEMPT | NIL_RATED | NON_GST`), GST Rate (`gst_rate_bps`), Cess Rate (`cess_bps`, optional), Unit of Measure (pcs, kg, box, etc.), Purchase/Cost Price, Selling Price, Tax-Inclusive Flag, Reorder Level, and Active/Archived status. Enforce tenant `max_skus` quota on creation.
* **FR-INV-02 (Immutable Stock Ledger):** Current stock is never merely overwritten; every quantity change records a `stock_movement` (`OPENING`, `PURCHASE_IN`, `SALE_OUT`, `RETURN_IN`, `ADJUSTMENT_POS`, `ADJUSTMENT_NEG`, `DAMAGE_WRITE_OFF`) with `qty_delta_milli`, `balance_after_milli`, `unit_cost_paise`, `reference_txn_id`, `reason_code`, and `actor_id`.
* **FR-INV-03 (Costing Method for Profit Accuracy):** Use **Weighted Average Cost (WAC)** in V1 (with `FIFO` batch layer reserved in schema for V2) so daily profit remains accurate even when restock prices fluctuate.
* **FR-INV-04 (Negative Stock Policy):** Configurable per tenant (`BLOCK`, `WARN`, or `ALLOW_AND_FLAG_RECONCILIATION`) to fit strict warehouses and fast-moving retail shops alike.
* **FR-INV-05 (Low-Stock & Dead-Stock Alerts):** Automated alerts when `available_qty <= reorder_level`.
* **FR-INV-06 (Suppliers & Purchase Bills / Stock-In):** Maintain Supplier profiles (Name, Phone, GSTIN, State Code, Opening/Payable Balance) and record Purchase Bills / GRNs with line items, supplier invoice #, input GST (CGST/SGST/IGST), and payment mode (`CASH`, `BANK_UPI`, `CREDIT_PAYABLE`). Finalizing a purchase bill atomically records `PURCHASE_IN` movements, recalculates WAC, and optionally posts to Supplier Payable tracking.

### 4.2 Daily Sales, POS & Cash Shifts (`SAL`)
* **FR-SAL-01 (Fast Checkout & Multi-Mode Payment):** Support line-item billing via barcode scan or instant search; accept Cash, Digital/UPI/Card, **Credit (Post to Customer Khatabook)**, or **Split Payments** (e.g., partial cash + remainder on credit). Support line-level discounts, optional bill-level discounts (pro-rated deterministically across taxable lines), and optional ₹1 invoice round-off (`round_off_paise`, up to ±50 paise).
* **FR-SAL-02 (Atomic Sale Execution via Durable Saga):** Confirming a sale executes a persistent Saga keyed by `txn_id` (ULID):
  1. Reserves/deducts inventory via `INV` (idempotent on `txn_id`) and captures `unit_wac_cost_paise` per line item.
  2. If any portion is on credit (`credit_to_khata_paise > 0`), posts a corresponding Debit ("You Gave") entry to the Customer's Khatabook ledger via `KHA` (idempotent on `txn_id`).
  3. Assigns a tenant-scoped monotonic `invoice_number` (e.g., `INV/26-27/000142`), commits the invoice + outbox event in a MongoDB ACID transaction, and confirms stock reservation.
  4. If `KHA` fails or a crash occurs mid-Saga, a durable Saga Reconciler deterministically completes or runs idempotent compensating release/reversal before marking the Saga rolled back.
* **FR-SAL-03 (Idempotency):** Every sale/payment request carries a client-generated `Idempotency-Key`. Retries due to mobile network drops return the original confirmed transaction without double-charging or double-deducting stock.
* **FR-SAL-04 (No Silent Deletions — Void & Return / Credit Note Workflow):** Finalized invoices are immutable.
  * **Supervisor-Approved Void:** Cancels an invoice via full compensating `RETURN_IN` stock movement (at the original `unit_wac_cost_paise`) and full Khatabook/payment reversal referencing the original `txn_id`.
  * **Partial/Full Sales Return (Credit Note):** Issues a sequential Credit Note (`CN/26-27/...`), restores returned quantities via `RETURN_IN` at the **original invoice line's `unit_wac_cost_paise`** (keeping COGS and WAC exact), reverses proportional GST, and applies split-payment refunds deterministically: **reduces outstanding `credit_to_khata_paise` receivable first** before issuing Cash/Digital/Store-Credit refund for any remainder.
* **FR-SAL-05 (POS Cash Shift / Register Reconciliation):** Cashiers open a shift with `opening_float_paise`. All cash sales, cash Khata recoveries, cash refunds, and drawer-funded petty cash expenses update expected drawer cash. Closing a shift captures `counted_cash_paise`, records `variance_paise`, and feeds into the EOD Closing Wizard.
* **FR-SAL-06 (India GST Compliance Rules):**
  * Support tenant `gst_regime`: `REGULAR` (CGST+SGST intra-state, IGST inter-state), `COMPOSITION` (tax-exempt retail billing with statutory composition footer), and `UNREGISTERED`.
  * For walk-in B2C sales without a customer state, default `place_of_supply_state` to the selling branch's `state_code`.
  * Pre-tax trade discounts reduce gross line amount before tax extraction on tax-inclusive MRP items.
  * Capture B2B (`customer_gstin` present) vs. B2C metadata and `gst_rate_bps` / HSN codes for GSTR-1 & Monthly GSTR-3B tax summaries.
* **FR-SAL-07 (Hyperlocal Marketplace, Phone OTP & Payment Failure Traceback):**
  * Customers discover nearby shops by locality ZIP/PIN (`/shop`), verify phone numbers via OTP before initial checkout, and place online (`PAY_ONLINE` via configurable Razorpay/Cashfree) or `PAY_ON_DELIVERY` orders for `DELIVERY` or `PICKUP`.
  * Failed online payments record structured diagnostics via `POST /api/v1/marketplace/payments/failure` onto the order's `PaymentAttempt` history (gateway, provider order/payment IDs, error code, reason, step, source) and emit an `after_state` audit log entry visible in `/orders` and `/audit` (`Details / Failure Traceback`). Customers can re-initiate checkout via `POST /api/v1/marketplace/orders/{orderID}/retry-payment`.

### 4.3 Individual Customer Ledger — Khatabook (`KHA`)
* **FR-KHA-01 (Customer Profiles):** Manage customer records with Name, Phone, Address, GSTIN/State Code (optional), Opening Balance, Credit Limit, and Preferred Reminder Channel.
* **FR-KHA-02 (Append-Only Credit/Debit Ledger):**
  * **Credit Given ("You Gave" / Udhaar):** Increases customer receivable balance (created automatically via Credit Sale or manually as a direct credit entry with optional note/attachment).
  * **Payment Received ("You Got" / Jama):** Decreases customer receivable balance; supports full, partial, or advance overpayment (`current_balance_paise < 0` indicates customer advance credit), optional linked invoice IDs, and payment mode tagging (`CASH`, `UPI`, `BANK`, `CHEQUE`).
  * Every entry stores `entry_id`, `txn_id`, `doc_number`, `amount_paise`, `direction` (`DEBIT`/`CREDIT`), `running_balance_paise`, `source_type` (`CREDIT_SALE`, `MANUAL_GAVE`, `PAYMENT_GOT`, `RETURN_CREDIT`, `REVERSAL`), `created_at`, `created_by`.
* **FR-KHA-03 (Corrections via Reversal Only):** Ledger entries cannot be overwritten or deleted; erroneous entries are reversed via a linked compensating entry (`reversal_of_entry_id`) preserving full auditability.
* **FR-KHA-04 (Statements & Reminders):** Generate branded PDF account statements for any date range; trigger payment due reminders (WhatsApp deep-link/API, SMS, Email) and enforce soft/hard credit-limit warnings during POS checkout.
* **FR-KHA-05 (Ledger Aging):** Compute customer receivable aging buckets (`0-15`, `16-30`, `31-60`, `60+` days) using explicit settlement links where provided and deterministic FIFO allocation of unlinked credits against oldest debits.

### 4.4 Daily Profit Engine & Operating Expenses (`PRF`)
* **FR-PRF-01 (Real-Time & Daily Profit Calculation):**
  * **Net Taxable Revenue** = Sum of finalized invoice taxable totals minus Credit Note / Void taxable totals (excluding collected GST and separate round-off variance).
  * **Cost of Goods Sold (COGS)** = Sum of `(qty_sold * unit_wac_cost_paise)` minus COGS of returned/voided items.
  * **Gross Profit** = `Net Taxable Revenue - COGS`.
  * **Net Daily Profit** = `Gross Profit - Daily Operating Expenses - Stock Damage/Shrinkage Write-Offs`.
* **FR-PRF-02 (Multi-Dimensional Profit Breakdown):** View daily profit by **Item**, **Category**, **Cashier**, and **Payment Mode**, including Gross Margin `%` (in basis points).
* **FR-PRF-03 (Credit vs. Cash Profit Distinction):** Clearly distinguish **Accrual Profit** (profit earned on all sales including credit) vs. **Cash Collected** (actual cash/digital inflows including past Khatabook recoveries minus cash refunds and cash expenses) so business owners never confuse paper profit with cash-in-hand.
* **FR-PRF-04 (Daily Operating Expenses):** Record operational expenses (Category e.g., Rent, Electricity, Wages, Transport, Tea/Misc; Amount in paise; Payment Mode `CASH_DRAWER | PETTY_CASH | BANK_UPI`; Vendor/Note; `business_date`) with RBAC control (`expenses:entry:create`, `expenses:entry:read`). Expenses paid from `CASH_DRAWER` automatically adjust expected shift closing cash.

### 4.5 End-of-Day (EOD) & Operational Reports (`RPT`)
* **FR-RPT-01 (EOD Inventory & Financial Snapshot):** Automated scheduled cutoff (configurable per tenant timezone, e.g., 23:59) plus manual "Close Day" wizard generating an immutable `daily_eod_snapshots` record per branch:
  * **Consistency Guarantee:** Before sealing the snapshot for `business_date`, the EOD job verifies zero `PENDING` transactional outbox events remain prior to the cutoff watermark and reconciles directly against finalized invoices, returns, stock movements, expenses, and closed cash shifts.
  * `Opening Stock` + `Stock In (Purchases/Returns/Pos Adj)` - `Stock Out (Sales/Neg Adj/Damage)` = `Expected Closing Stock` (plus optional `Physical Count` & `Variance`), valued at WAC cost and retail price.
* **FR-RPT-02 (Daily Sales & GST Summary / Monthly GSTR-3B Report):** Total invoices, gross/net taxable sales, discounts, round-off, CGST/SGST/IGST/Cess collected, returns/voids, breakdown by payment method (Cash, Card/UPI, Credit to Khata), top-selling SKUs, cashier-wise totals, slab-wise (`gst_rate_bps`) GSTR-1 B2B/B2C summary tables (`ComputeGSTRSummary`), and Monthly GST Liability & ITC / GSTR-3B summary (`ComputeMonthlyGSTReport` via `/api/v1/reports/gstr/monthly` & `/export.csv`) calculating Net GST Payable (`Output Tax - Eligible Input Tax Credit` from purchase bills).
* **FR-RPT-03 (Daily Profit Report):** Taxable Revenue, COGS, Gross Profit, Margin %, Stock shrinkage impact, Operating Expenses, and Net Profit with day-over-day comparison.
* **FR-RPT-04 (Export & Sharing):** EOD reports are exportable in **Branded PDF**, **CSV**, and **Excel (XLSX)** formats, while GSTR-1, Monthly GST, and Daily Profit reports export as formula-safe CSV (`csvSafe`). When GCS reporting archival is enabled, exports return an `X-Archive-URI` (`gs://...`) header for WORM/archival retrieval.

---

## 5. Non-Functional Requirements (Security, Auditability, Telemetry & Extensibility)

### 5.1 Transaction Uniqueness, Traceability & Auditability
* **Unique Identifiers Everywhere:**
  * `txn_id`: Globally unique **ULID** (sortable by timestamp, collision-free across microservices and offline devices).
  * `doc_number`: Tenant-scoped sequential human-readable IDs (`INV/...`, `CN/...`, `PUR/...`, `KHT/...`, `ADJ/...`) backed by atomic MongoDB `sequences` counters with gap-safe retry handling. Offline mobile transactions carry a provisional `offline_receipt_ref` until the server assigns the official sequential `invoice_number` upon sync.
  * `trace_id`: W3C Trace Context ID generated at edge/client and propagated across every HTTP/gRPC call, DB write, and Pub/Sub message.
* **Immutable Hash-Chained Audit Trail (`audit_logs`):**
  * Captures every authentication event, RBAC change, branding update, price edit, stock adjustment, purchase bill, expense, sale, return/void, offline conflict resolution, and ledger entry.
  * Payload: `audit_id`, `tenant_id`, `branch_id`, `actor_id`, `impersonator_id`, `role_snapshot`, `action`, `entity_type`, `entity_id`, `txn_id`, `before_state` / `after_state`, `prev_audit_hash`, `integrity_hash`, `ip_address`, `user_agent`, `device_id`, `trace_id`, `timestamp_utc`.
  * Stored in an **append-only collection** with no update/delete permissions for application service accounts, hash-chained per tenant (`prev_audit_hash`) to detect record deletion as well as tampering, and archived periodically to **GCP Cloud Storage with Object Lock (WORM)**.

### 5.2 Security & Data Protection
* **Authentication:** OAuth2 / OIDC compliant JWT access tokens (`15m` TTL for ERP staff; `24h` / `86400s` TTL for customer storefront accounts) + opaque rotating refresh tokens enforcing `TokenVersion` checks (bound to device fingerprint); Argon2id password hashing; 5 consecutive failed logins trigger a 15-minute `429 ACCOUNT_LOCKED` lockout; explicit workspace setup states (`NO_WORKSPACE`, `PENDING_APPROVAL`, `SUSPENDED`); mandatory TOTP MFA enforcement support for Software Managers and Tenant Admins.
* **Immediate Revocation & Zero-Trust Authorization:** API Gateway validates token signature *and* checks a low-latency **Revocation & Tenant Status Cache** (fail-closed Redis startup in `ENV=production`, invalidated via `RevokeUserSessions`, `SetMemberStatus("SUSPENDED")`, logout, or role change); every microservice independently enforces RBAC + `tenant_id` (and authorized `branch_ids`) + strict HMAC signatures on `/internal/v1/*` and `PUBSUB_VERIFICATION_TOKEN` on Pub/Sub push endpoints—never trusting client-supplied role/tenant fields.
* **Encryption & Searchable PII:**
  * **In Transit:** TLS 1.3 externally; authenticated service-to-service TLS / IAM OIDC (Cloud Run) or mTLS (Service Mesh).
  * **At Rest:** Application-layer PII encryption via `auth.DataCipher` (`AES-256-GCM`, `CHACHA20-POLY1305`, or `XCHACHA20-POLY1305`) paired with MongoDB Atlas AES-256 / CMEK / CSFLE support and mandatory `HMAC_BLIND_INDEX_KEY` blind-index hashing in production (`ENV=production`).
  * **Network Isolation:** MongoDB Atlas connected strictly via **GCP Private Service Connect (PSC)**—zero public internet exposure for the database.
* **Application Security & Privacy Compliance:** Input validation, strict NoSQL injection prevention (typed Go structs, parameterized BSON filters), strict production `ALLOWED_ORIGINS` CORS enforcement, formula-safe CSV escaping (`csvSafe`), Next.js CSP security headers, optional WAF/rate limiting via **Google Cloud Armor** (`enable_cloud_armor` defaults to `false`), secrets in **GCP Secret Manager**, and DPDP-compliant encrypted export / retention policies separating statutory 7-year financial records from erasable marketing metadata.

### 5.3 Telemetry, Observability & Maintainability
* **OpenTelemetry (OTel) Standard:** All Go services, Web, and Mobile emit standardized traces, metrics, and logs, propagating W3C `traceparent` headers across service boundaries.
* **Three Pillars on GCP & Self-Hosted:**
  1. **Distributed Tracing:** Cloud Trace / OTLP tracing—trace a single checkout from Mobile/Web -> Gateway BFF -> Sales -> Inventory/Khatabook -> MongoDB Atlas.
  2. **Structured Logging:** JSON logs with configurable `LOG_LEVEL` and automatic `trace_id`, `tenant_id`, and `txn_id` correlation (PII automatically masked/redacted).
  3. **Health, Metrics & Alerting:** Standard `/readyz` dependency readiness probes, `/metrics` Prometheus exposition endpoints, and GCP Cloud Monitoring dashboards & alerts (`infra/terraform/monitoring.tf`: RED metrics + business/health alerts).
* **Code Quality & Maintainability:**
  * Go services follow **Hexagonal (Ports & Adapters) Architecture**: pure domain logic (`internal/domain`) has zero framework/DB dependencies.
  * Automated CI/CD gates: `gofmt`, `go vet`, `golangci-lint`, Go & Node unit tests, `govulncheck`, `next build`, Trivy container/IaC scanning (`aquasecurity/trivy-action@v0.36.0`), and `@khata/web`-scoped `npm audit`.

### 5.4 Extensibility ("Future Features Implemented Easily")
* **Transactional Outbox + Event-Driven Backbone:** Core services write domain events (`SaleCompleted`, `SaleReturned`, `PurchaseRecorded`, `StockAdjusted`, `CustomerPaymentReceived`, `ExpenseRecorded`, `DayClosed`) to a local MongoDB `outbox_events` collection inside the same ACID transaction, published reliably to **GCP Pub/Sub**.
* **Tenant Feature Flags & Schema Versioning:** Per-tenant feature toggles allow gradual rollouts and tiered SaaS packaging; every MongoDB document includes `schema_version` for zero-downtime backward-compatible migrations.

### 5.5 Performance, Availability & Disaster Recovery Targets
* **Availability SLA:** 99.9% uptime (99.95% for enterprise tier).
* **API Latency:** P95 < 150ms for POS checkout & ledger entry; P95 < 1.5s for on-demand daily reports.
* **Backup & Recovery:** MongoDB Atlas Continuous Cloud Backup (Point-in-Time Recovery with RPO < 1 minute, RTO < 30 minutes) + cross-region replica distribution.

---

## 6. Reference System Architecture (Go + MongoDB Atlas + GCP)

### 6.1 Microservices Topology
* **V1 Deployment Model:** Deploy the 8 Hexagonal Go services plus `khata-web-frontend` (9 Cloud Run services total) on **Google Cloud Run** inside a private VPC (using Cloud Run IAM service-to-service auth + Serverless VPC Access -> Atlas PSC) to keep baseline SMB SaaS infrastructure cost lean, with zero code changes required to move to GKE Autopilot + Cloud Service Mesh at scale.

```mermaid
flowchart TB
    subgraph Clients["Frontend Clients"]
        WEB["Web App (Next.js / React + Dynamic White-Label Theme)"]
        MOB["Mobile App (React Native / Expo Offline-First SQLite)"]
    end

    subgraph Edge["GCP Edge & Security"]
        WAF["Cloud Armor (WAF / DDoS / Rate Limit)"]
        GW["API Gateway / Go BFF (Auth, Revocation Cache, Tenant Resolver, Trace ID)"]
    end

    subgraph Services["Cloud Run (V1) / GKE (V2) - Go Microservices"]
        IAM["Identity & RBAC Service"]
        TEN["Platform & Tenant Service (Onboarding, Branding, Quotas)"]
        INV["Inventory Service (Catalog, Purchases/Suppliers, Stock Ledger, WAC)"]
        SAL["Sales & POS Service (Billing, Saga, Shifts, Returns/Voids)"]
        KHA["Khatabook Service (Customer Ledgers, Balances, Aging)"]
        RPT["Reporting & Profit Service (EOD Snapshots, Opex, GST, PDF/CSV)"]
        AUD["Audit & Notification Service (Hash-Chained WORM Logs, Alerts)"]
    end

    subgraph Infra["Data, Events & Storage"]
        CACHE["Memorystore Redis (Session Revocation & Tenant Status Cache)"]
        BUS["GCP Pub/Sub (Domain Events)"]
        MDB["MongoDB Atlas via Private Service Connect (Multi-Region Replica Set)"]
        GCS["Cloud Storage + Cloudflare R2 / Cloud CDN (Media, PDFs, WORM Archives)"]
        KMS["GCP KMS & Secret Manager"]
    end

    WEB & MOB --> WAF --> GW
    GW --> CACHE
    GW --> IAM & TEN & INV & SAL & KHA & RPT & AUD
    IAM & TEN & INV & SAL & KHA & RPT & AUD --> MDB
    INV & SAL & KHA & TEN & RPT --> BUS
    BUS --> RPT & AUD & CACHE
    TEN & RPT & AUD --> GCS
    Services -.-> KMS
```

### 6.2 Bounded Contexts & Service Responsibilities
1. **API Gateway / Go BFF:** Terminates TLS, enforces Cloud Armor rules, verifies JWT + checks revocation/tenant-status cache, resolves `tenant_id` (from domain/header/token), injects `trace_id`, shapes optimized payloads for Web vs. Mobile.
2. **Identity & RBAC Service:** Authentication, Argon2id, MFA, rotating refresh tokens, user lifecycle, branch assignments, custom role definitions, revocation event emission.
3. **Platform & Tenant Service:** Software Manager onboarding workflows, tenant lifecycle (`ACTIVE`/`SUSPENDED`/`ARCHIVED`), subscription quotas, white-label theme/branding config, GST regime & feature flags.
4. **Inventory Service:** Product catalog, suppliers, purchase bills (`PURCHASE_IN`), immutable stock movement ledger, WAC costing, stock reservations (`Reserve`/`Confirm`/`Release`), reorder alerts.
5. **Sales & POS Service:** Invoice creation, cash register shifts, sequential numbering, durable Saga orchestration + recovery worker, returns/credit notes/voids, offline conflict quarantine handling.
6. **Khatabook Ledger Service:** Customer directory, append-only credit/debit entries, running balances, FIFO aging, settlement tracking, statement data.
7. **Reporting & Profit Service:** Daily operating expenses (`expenses`), real-time Daily Profit & Cash-vs-Accrual summaries, GSTR-1/3B summaries, deterministic EOD Inventory & Sales snapshots, PDF/CSV/XLSX exports.
8. **Audit & Notification Service:** Persists hash-chained immutable audit stream, archives to Cloud Storage WORM, dispatches Email/SMS/Push/WhatsApp reminders.

### 6.3 Cross-Service Atomic Sale Saga & Recovery Flow

```mermaid
sequenceDiagram
    autonumber
    actor Cashier
    participant App as Web / Mobile App
    participant SAL as Sales Service (Saga Log)
    participant INV as Inventory Service
    participant KHA as Khatabook Service
    participant BUS as GCP Pub/Sub
    participant RPT as Reporting & Audit

    Cashier->>App: Confirm Credit Sale (Idempotency-Key + txn_id + Items + Customer)
    App->>SAL: POST /api/v1/sales (JWT + tenant_id + trace_id)
    SAL->>SAL: Check Idempotency-Key & Create Saga (INITIATED, txn_id)
    SAL->>INV: Reserve/Deduct Stock (idempotent on txn_id)
    INV-->>SAL: Reserved + Unit WAC Snapshot
    SAL->>KHA: Post Debit Entry (idempotent on txn_id, customer_id, amount)
    alt KHA fails or timeout
        SAL->>INV: Compensating ReleaseStock (idempotent on txn_id)
        SAL->>SAL: Mark Saga ROLLED_BACK & Return Error
    else KHA succeeds
        SAL->>SAL: MongoDB ACID Txn: Commit Invoice + Outbox + Saga COMMITTED
        SAL->>INV: ConfirmReservation (txn_id)
        SAL-->>App: 201 Created (Official Invoice # + ULID txn_id + Balance)
        SAL->>BUS: Publish SaleCompleted Event
        BUS->>RPT: Update Projections + Write Hash-Chained Audit Log
    end
```

### 6.4 Frontend & Offline-First Mobile Strategy (Confirmed V1 Decisions)
* **Web Application (Next.js + TypeScript):**
  * Responsive desktop-first ERP workspace (keyboard shortcuts for fast POS billing, wide multi-column tables for reports and audit logs).
  * Runtime CSS variable injection driven by Tenant Branding API (`--brand-primary`, logo URL, company title) so each client experiences their own branded software immediately on login.
* **Mobile Application (React Native / Expo + `expo-sqlite`):**
  * **Offline-First Architecture:** Encrypted local SQLite tables store active catalog, customer balances, and pending mutations.
  * **Provisional vs. Official Numbering:** Offline sales receive a client-generated ULID `txn_id`, `Idempotency-Key`, and `offline_receipt_ref`; upon sync, `sales-service` assigns the authoritative sequential `invoice_number`.
  * **Non-Blocking Conflict Quarantine:** If a replayed offline sale (`X-Offline-Origin: true`) encounters a stock shortage (`BLOCK` policy) or exceeded credit limit due to concurrent online sales, the queue **must not stall**. The server records the transaction under `NEEDS_RECONCILIATION` (or parks it in the Offline Conflict Queue) and flags a `price_drift_detected` / `stock_conflict` alert for supervisor review, allowing subsequent queued entries to flush cleanly.
  * Native integrations: Camera barcode scanning, biometric app lock, Thermal Bluetooth receipt printing, and 1-tap WhatsApp/SMS share for Khata receipts.

---

## 7. Data Integrity & Verification Standards

Before any release goes to production, the following non-negotiable invariants must be verified by automated tests:
1. **Zero Cross-Tenant & Cross-Branch Leakage:** Automated security tests confirm Tenant A's token can never read, mutate, or infer Tenant B's records—even when both share the identical `company_name`—and branch-restricted users cannot access unauthorized branches.
2. **Double-Ledger Balance Invariant:** For every customer, `current_balance === sum(DEBIT) - sum(CREDIT)` over all ledger entries; for every SKU, `current_stock === sum(stock_movements.qty_delta)`.
3. **Idempotent Retry & Saga Safety:** Replaying the same `POST /sales` or `POST /khatabook/entries` request 5 times with the same `Idempotency-Key` produces exactly **one** invoice, **one** stock deduction, and **one** ledger entry; simulated `KHA` or crash failures leave zero orphaned stock reservations or partial ledgers after Saga recovery.
4. **Offline Queue Non-Blocking Invariant:** A conflicting offline mutation never blocks later offline mutations in `OfflineSyncQueue` and surfaces deterministically in the reconciliation queue.
5. **End-to-End Traceability & Hash Chain:** Every generated invoice, purchase bill, return, expense, stock movement, and ledger entry maps 1:1 to a `txn_id`, a hash-chained `audit_log` entry, and a Cloud Trace `trace_id`.

---

## 8. Confirmed V1 Scope Baseline (Frozen)

1. **Mobile Framework:** **React Native (Expo / TypeScript)** sharing `@khata/shared-types`, `@khata/theme-tokens`, and `@khata/api-client` with the Next.js Web app.
2. **Multi-Branch & Hyperlocal Storefront Scope:** **Multi-branch architecture active** (`branch_id` isolated inventory, branch managers, platform-configurable branch quotas/tier slabs, Cashier 1-day counter branch selection, cross-branch POS/slip lookup) paired with **Hyperlocal Customer Storefront (`/shop` & `/orders`)** for PIN-matched nearby shop ordering (`PAY_ONLINE` / `PAY_ON_DELIVERY`, `DELIVERY` / `PICKUP`).
3. **Inventory Costing & Media CDN:** **Weighted Average Cost (WAC)** in V1 (FIFO reserved in schema for V2), plus CDN-backed shop/item image uploads (Cloudflare R2 / S3 / GCS Cloud CDN).
4. **Tax & Localization Scope:** **India GST** (`REGULAR`, `COMPOSITION`, `UNREGISTERED`; HSN, CGST/SGST/IGST/Cess, `int64` paise) with multi-currency-ready schema.
5. **Offline Mode Depth in V1:** **Full offline POS + Khatabook entry creation** backed by `expo-sqlite`, deterministic background replay, and non-blocking local + server conflict reconciliation.
