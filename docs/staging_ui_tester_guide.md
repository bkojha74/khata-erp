# Khata-ERP — End-to-End UI Tester Guide (Local & GCP Staging)

**Target URL:**
- **Local Development:** Web UI `http://localhost:3000` | Gateway Probes `http://localhost:8080/healthz`, `/readyz`, `/metrics`
- **GCP Staging:** Web UI `http://<EDGE_IP>` | Gateway Probes `http://<EDGE_IP>/healthz`, `/readyz`, `/metrics` (Cloud Run liveness probe checks `/readyz`)

**Audience:** QA Testers, Product Owners, Operations Reviewers

---

## 1. Test Preparation & Ground Rules

1. Open a fresh browser window (`Chrome` / `Edge` / `Firefox`) to **`<APP_URL>/login`** (`http://localhost:3000/login` locally or `http://<EDGE_IP>/login` on GCP staging).
2. Keep **DevTools (`F12`) → Network** open if you want to verify API status codes and `X-Trace-Id` headers.
3. Passwords must be **at least 8 characters** across onboarding, user registration, and staff creation.
4. Keep track of the **Workspace Tenant Code** shown in the top-left sidebar (`Workspace: <tenant-code>`) after onboarding — you will need it when signing in across multiple accounts or businesses.

---

## 2. Built-In Roles & Sidebar Visibility Matrix

| Role | Visible Sidebar Tabs (`ErpAppShell`) | Key Capabilities |
| :--- | :--- | :--- |
| `TENANT_ADMIN` | Dashboard, Quick Sale (POS), Online Orders, Sales & Returns, Khatabook Ledgers, Inventory, Daily Close & Reports, Audit & Traceability, Company & Users, Settings | Full access (`*`) across tenant settings, staff RBAC (non-`TENANT_ADMIN`), branches, sales, orders, inventory, reports, and audit |
| `INVENTORY_MANAGER` | Dashboard, Inventory, Settings | Create/edit SKUs (including barcode, cess, CDN images), view stock movements, settle supplier payables, multi-line purchase bills |
| `CASHIER` | Dashboard (Cashier Workspace), Quick Sale (POS), Online Orders, Sales & Returns, Khatabook Ledgers, Inventory (read-only), Settings | 1-day counter branch lock, cross-branch POS + Invoice/Slip pickup, cash shifts, returns, Khata receipts |
| `ACCOUNTANT` | Dashboard, Online Orders (read-only), Sales & Returns (read-only), Khatabook Ledgers (read-only), Daily Close & Reports, Audit & Traceability, Inventory (read-only), Settings | View reports, sealed EOD snapshots, GSTR/Profit CSV exports, expenses, and audit hash chain |
| `CUSTOMER` | Hyperlocal Nearby Shops (`/shop`) | Discover shops by PIN code, order items (Doorstep Delivery / Counter Pickup), track orders |

---

## 3. Step-by-Step Test Cases

### TC-01: Onboard a New Business & Default Admin
**Goal:** Verify a new firm can be onboarded and its creator becomes `TENANT_ADMIN` automatically.

1. Open `<APP_URL>/login`.
2. Click the **Onboard Business** tab.
3. Fill in sample test data (use a unique email/phone if re-testing):
   - **Business / Store Name:** `Anu Fashion Mart`
   - **State:** `27`
   - **Local ZIP / PIN Code:** `400001` *(entered manually, via 6-digit PIN lookup, or opt-in **Auto-Fill Location** button)*
   - **Shop / Office Photo:** *(optional upload to CDN via `/api/v1/auth/onboard-media`)*
   - **GSTIN:** *(optional, e.g. leave blank or enter valid 15-char GSTIN)*
   - **GST Regime:** `REGULAR`
   - **Owner Phone:** `9876500001`
   - **Owner Email:** `admin@anufashion.in`
   - **Password:** `AdminPass#1` *(8+ characters)*
4. Click **Create Business & Sign In**.

**Expected Result:**
- API `POST /api/v1/auth/onboard` returns `201 Created`.
- Redirected to Dashboard (`/`).
- Top header shows `Connected to Gateway (http://localhost:8080)` locally or `Connected to Gateway (http://<EDGE_IP>)` on GCP.
- Sidebar shows your company name, `Workspace: <tenant-code>` (copy this code), `Main Branch (27)`, and `Role: TENANT_ADMIN` at the bottom left.

---

### TC-02: Business Admin Sign Out & Sign Back In
**Goal:** Verify persisted login credentials work in MongoDB Atlas and Redis session handling.

1. Click **Sign Out** at the bottom-left of the sidebar.
2. On `/login` (**Login** tab), enter:
   - **Workspace Tenant Code:** `<tenant-code>` *(optional if user belongs to only 1 workspace)*
   - **Email or Phone:** `admin@anufashion.in`
   - **Password:** `AdminPass#1`
   - **TOTP MFA Code:** *(leave blank unless you enrolled 2FA)*
3. Click **Sign In**.

**Expected Result:**
- Redirected back to `/` with `Role: TENANT_ADMIN` and all sidebar tabs visible.

---

### TC-03: Configure Company Branding, Branch & Tax Settings
**Goal:** Verify white-label theme, multi-branch setup, and tax/inventory policies persist.

1. Open **Company & Users** (`/admin`) from the sidebar.
2. Open the **Business & Tax Settings** tab, expand the **White-Label Theme & Branding** collapsible card, change Company Name or Primary Hex if desired, and click **Save Theme** *(or test **Revert Theme Snapshot** if needed)*.
3. Open the **Plan & Branches** tab, add a second branch (e.g., Name: `Warehouse Branch`, State: `27`), and click **Add Branch**.
   - Confirm the branch switcher dropdown at the top-left of the sidebar now lists both branches.
4. Return to **Business & Tax Settings**, expand **Tax Profile & Operational Settings**, verify GST Regime, Legal Business Name, Negative Stock policy, and Refund Precedence, then click **Save Tax & Policy Settings**.

**Expected Result:**
- Confirmation banner displays after each save.
- Reloading the page (`F5`) preserves the updated branding, branches, and settings.

---

### TC-04: Create Staff Users, Assign Roles & Test Role Updates
**Goal:** Verify Business Admin can create staff accounts directly from `/admin` and manage roles/status.

1. In **Company & Users** (`/admin`) → **Team Members & RBAC**:
2. **Create a Cashier:**
   - **Staff Email:** `cashier@anufashion.in`
   - **Phone:** `9876500002`
   - **Password:** `CashierPass#1`
   - **Role:** `CASHIER`
   - Click **Create / Assign**.
3. **Create an Inventory Manager:**
   - **Staff Email:** `inventory@anufashion.in`
   - **Phone:** `9876500003`
   - **Password:** `InvPass#123`
   - **Role:** `INVENTORY_MANAGER`
   - Click **Create / Assign**.
4. **Create an Accountant:**
   - **Staff Email:** `accounts@anufashion.in`
   - **Phone:** `9876500004`
   - **Password:** `AcctPass#123`
   - **Role:** `ACCOUNTANT`
   - Click **Create / Assign**.
5. **Test Custom Role Creation (Optional):**
   - Under **Custom Roles & TOTP MFA**, enter role name `STORE_SUPERVISOR`, select permissions, and save.
6. **Test Inline Role Reassignment, Branch Scope & Session Revocation:**
   - In the Team Members table, assign a specific **Branch Scope**, change `accounts@anufashion.in` role dropdown temporarily and verify (`Updated accounts@anufashion.in role to ...`), switch back to `ACCOUNTANT`, and click **Revoke Sessions** to verify active tokens are invalidated.
   - *(Note: Non-Platform admins cannot create or modify `TENANT_ADMIN` accounts.)*

**Expected Result:**
- Team Members table lists 4 active members (`admin@anufashion.in` + the 3 staff accounts) with their email, phone, role dropdown, and `ACTIVE` badge.

---

### TC-05: Inventory Manager Login — Add Catalog Items, Supplier & Purchase Bill
**Goal:** Verify `INVENTORY_MANAGER` sees only permitted menus and can stock inventory.

1. Click **Sign Out**.
2. Sign in on `/login` as **`inventory@anufashion.in`** / **`InvPass#123`** (with your `<tenant-code>`).
3. Verify the sidebar shows **Dashboard** and **Inventory** (POS, Audit, and Company & Users should be hidden).
4. Open **Inventory** (`/inventory`):
5. Under **Add Inventory SKU**, create an item:
   - **SKU:** `KURTI-001`
   - **Name:** `Cotton Kurti`
   - **Barcode / EAN:** *(optional)*
   - **UOM:** `pcs`
   - **HSN:** `6204`
   - **Selling Price (Rs):** `500`
   - **Cost Price (Rs):** `300`
   - **Opening Stock:** `10`
   - **GST (bps):** `500` *(5%)*, **Cess (bps):** `0`
   - **Item Image:** *(optional CDN upload)*
   - Submit the form and verify `Cotton Kurti` appears in **SKU Catalog** with stock `10 pcs`. Click **History** on the row to inspect **Stock Movement History**.
6. Under **Suppliers**, add a supplier (e.g., `Surat Textiles`, Phone `9811100001`, State `27`).
7. Under **Record Multi-Line Purchase Bill (WAC Recalculation)**, record a `CREDIT_PAYABLE` purchase of `5` units (`Qty (pcs)`: `5`) at `Unit Cost (INR)`: `320` for `Cotton Kurti` and verify stock increases to `15 pcs`, WAC updates, and `Surat Textiles` shows `₹1,680.00` payable balance (or click **Settle Payable** to record a partial/full `BANK_UPI` or `CASH` settlement).

**Expected Result:**
- Item, supplier, and purchase bill persist after page refresh (`F5`).

---

### TC-06: Cashier Login — Open Shift & Split Cash + Credit POS Sale
**Goal:** Verify `CASHIER` workflow end-to-end, including POS Quick Add and split Cash/Credit checkout.

1. Click **Sign Out**.
2. Sign in on `/login` as **`cashier@anufashion.in`** / **`CashierPass#1`**.
3. If prompted for **Select Today's Counter Branch**, choose your active branch (valid for max 1 day, also visible/locked in `/settings`).
4. Verify sidebar shows **Dashboard**, **Quick Sale (POS)**, **Online Orders**, **Sales & Returns**, **Khatabook Ledgers**, **Inventory**, and **Settings**.
5. Open **Quick Sale (POS)** (`/sales/pos`) and verify items across all store branches are searchable (no 200-SKU cap).
5. Click **Open Cash Shift** with an opening float (e.g., `1000` Rs).
6. Select or add a customer:
   - Click **Quick Add Customer**, enter Name `Rahul Traders`, Phone `9822200001`, Credit Limit `50000`, and save.
   - *(Optionally also test **Quick Add Item & Add to Bill** to add a second item directly from POS, e.g., `Pillsberry Atta` at `380` Rs with `15` bags.)*
7. Add **2 pcs** of `Cotton Kurti` to **Current Bill**.
8. Set **Split Payment**:
   - **Cash:** `400` Rs
   - **Credit (Khata):** remaining balance (`650` Rs if 5% GST exclusive on `1000` = `1050` total)
   - Make sure customer `Rahul Traders` is selected for the credit portion.
9. Click **Finalize & Issue GST Invoice (F9)**.

**Expected Result:**
- Toast/notice shows the created Invoice number and **Print Receipt** button works.
- Stock for `Cotton Kurti` decreases by `2 pcs` (`15` → `13 pcs`).
- Open shift expected cash increases by `400` Rs (`1000` → `1400` Rs).

---

### TC-07: Verify Khatabook Customer Balance, Payment & Reminder
**Goal:** Verify the credit split from POS immediately posted to Khatabook (`DEBIT`) and customer payments reduce balance (`CREDIT`).

1. While still logged in as `cashier@anufashion.in` (or `TENANT_ADMIN`), open **Khatabook Ledgers** (`/khatabook`).
2. Select customer **`Rahul Traders`**.
3. Verify:
   - A `DEBIT` (`CREDIT_SALE`) ledger entry exists for the credit portion of the POS invoice (`₹650.00`), linked to the invoice ID.
   - Customer net receivable balance matches that amount.
4. Record a partial Khata payment received from `Rahul Traders`:
   - Enter Payment Amount `250` Rs (`CREDIT` / `PAYMENT_IN`), Mode `CASH` or `UPI`, and submit.
5. Verify net balance drops (`650` → `400` Rs).
6. Click **Send Payment Reminder** and verify a receipt notification confirmation appears.
7. Click **Download Statement** to verify statement download works.

---

### TC-08: Sales History & Return / Refund
**Goal:** Verify invoice history and stock/khata reversal on sales return.

1. Open **Sales & Returns** (`/sales`).
2. Confirm the POS invoice from **TC-06** appears in **Sales Invoices & Returns** with payment breakdown and `Print Receipt`.
3. Click **Return** on the invoice, return `1` unit of `Cotton Kurti` with a reason (e.g., `Size issue`), and submit.

**Expected Result:**
- Return succeeds (`201 Created`).
- `Cotton Kurti` inventory increases back by `1 pcs` (`13` → `14 pcs`).
- `Rahul Traders` Khatabook balance adjusts according to the tenant's refund precedence (`KHATA_FIRST`).

---

### TC-09: Accountant / Admin Login — Daily Close (EOD), Profit & Monthly GST Exports
**Goal:** Verify `ACCOUNTANT` / `TENANT_ADMIN` reporting, expenses, GSTR-1 / GSTR-3B Monthly GST liability & ITC, EOD seal, and CSV/PDF/XLSX exports.

1. Sign out and sign in as **`admin@anufashion.in`** / **`AdminPass#1`** (or `accounts@anufashion.in` for read-only verification).
2. Open **Daily Close & Reports** (`/reports`).
3. Verify **Profit & Cash Basis Breakdown** tabs (`payment`, `item`, `category`, `cashier`) and **GSTR-1 Rate Summary** reflect today's sales.
4. Under **Monthly GST Return & Tax Payable (GSTR-3B Summary)**, pick the current month (`YYYY-MM`), verify **Output GST (Sales)** vs. **Input Tax Credit (Purchases)** and **Net GST Payable / ITC Carry-Forward**, then click **Download Monthly GST CSV**.
5. Under **Operating Expenses**, record a test expense (e.g., `UTILITIES`, `Electricity Bill`, `200` Rs) — *(perform as `TENANT_ADMIN` since `ACCOUNTANT` is read-only)*.
6. Click **Physical Stock Count**, review closing quantities, and click **Seal Daily EOD**.
7. Click **EOD CSV**, **EOD PDF**, **EOD XLSX**, **GSTR CSV**, and **Profit CSV**.

**Expected Result:**
- `Closed Day EOD for YYYY-MM-DD` confirmation appears.
- Formula-safe `.csv`, `.pdf`, and `.xlsx` report files download cleanly.

---

### TC-10: Verify Audit Trail, Payment Traceback & Notifications
**Goal:** Confirm every sensitive action produced an unbroken hash-chained audit trail.

1. Open **Audit & Traceability** (`/audit`) as `admin@anufashion.in` or `accounts@anufashion.in`.
2. Inspect **Immutable Hash-Chain Audit Trail** — verify entries exist for member creation, inventory updates, POS checkout, Khata entry, return, EOD close, and any `ORDER_PAYMENT_FAILED` / `ORDER_PAYMENT_UPDATED` events (including the **Details / Failure Traceback** and **Txn / Trace** columns).
3. Filter by `entity_type = customer_order` or click **View Audit Trace** on an order in `/orders` to verify deep-linked filtering.
4. Click **Verify Hash Chain** and confirm integrity passes.
5. Under **Dispatched Reminders & Notifications**, verify the Khata reminder queued in **TC-07** is listed.

---

### TC-11: RBAC Negative, Confirmation Dialog & Lockout Tests
**Goal:** Confirm role boundaries, destructive confirmations, brute-force lockout, and token revocation enforce access control.

1. **Suspended Staff Blocked:**
   - As `admin@anufashion.in`, go to `/admin` → **Team & RBAC**, click **Suspend** next to `cashier@anufashion.in`, and confirm the **`ConfirmDialog`** prompt (also verify **Revoke Sessions** requires `ConfirmDialog`).
   - Sign out and attempt to log in as `cashier@anufashion.in` → `/login` shows `"Your workspace access is currently suspended..."` (`needs_workspace_setup` with `SUSPENDED` notice, blocking tenant workspace entry).
   - Log back in as admin and click **Activate** to restore access.
2. **Brute-Force Lockout (`429 ACCOUNT_LOCKED`):**
   - Attempt 5 failed password logins for an account → the 6th attempt is locked for 15 minutes with `Too many failed authentication attempts; try again later`.
3. **Unauthorized Route Blocked:**
   - Sign in as `inventory@anufashion.in` (`INVENTORY_MANAGER`) and navigate directly in the address bar to `<APP_URL>/admin`.
   - Attempting any admin fetch/mutation must fail with `403 Forbidden` from backend RBAC middleware.

---

### TC-12: Multi-Tenant Data Isolation Check
**Goal:** Confirm businesses cannot see each other's data.

1. Sign out and open `/login` → **Onboard Business** and create a second business (`Sharma Electronics`, email `owner@sharmaelec.in`).
2. Check **Inventory**, **Sales & Returns**, **Khatabook Ledgers**, and **Company & Users** in the new workspace.

**Expected Result:**
- Zero items, customers, invoices, or staff from `Anu Fashion Mart` appear in `Sharma Electronics`.

---

### TC-13: Hyperlocal Storefront (`/shop`), OTP, Payment Failure Traceback & Fulfillment (`/orders`)
**Goal:** Verify a registered customer can browse PIN-matched shops, verify their phone via OTP, place an online/COD order (including payment failure/retry tracing), and the shop owner can cancel (with `ConfirmDialog`), discount, invoice, and deliver or fulfill pickup.

1. On `/login` → **Register User Only** → **Customer (Shop Nearby)**, create a customer user (`customer@test.in`, PIN `400001`, Password `CustPass#1`).
2. On `/shop`, verify `Anu Fashion Mart` appears in the responsive 3-column grid (`In Your PIN`).
3. Add an item to cart, enter your phone number, complete first-time **Phone OTP** verification, choose **Doorstep Delivery** or **Shop Pickup**, and submit (`PAY_ONLINE` via Razorpay/Cashfree or `PAY_ON_DELIVERY`).
   - If a test online payment fails or the checkout modal is closed early, verify **My Orders** shows the failure reason/source plus **Retry Payment** and **Verify Payment Status** buttons.
4. Sign in as `admin@anufashion.in` or `cashier@anufashion.in`, open **Online Orders** (`/orders`):
   - Inspect any **Payment Traceback** card (failure source, code, gateway order ID, payment ID, attempt history, and **View Audit Trace** link to `/audit`).
   - Verify cancelling an uninvoiced order prompts with a **`ConfirmDialog`** modal.
   - Click **Gather Ordered Items**, apply an extra bill discount if desired, click **Apply Offer & Generate GST Invoice**, and complete delivery/pickup.

**Expected Result:**
- Order generates an official GST invoice, deducts inventory, and reflects in **Sales & Returns** (`/sales`) and **Reports** (`/reports`).

---

## 4. Test Sign-Off Sheet

| Test Case | Scenario | Tester | Status (`PASS`/`FAIL`) | Notes / Trace ID |
| :--- | :--- | :--- | :---: | :--- |
| TC-01 | Business Onboarding, PIN & Default Admin | | | |
| TC-02 | Business Admin Login / Logout | | | |
| TC-03 | Branding, Multi-Branch & Tax Settings | | | |
| TC-04 | Create Staff Users, Branch Scope & Revoke Sessions | | | |
| TC-05 | Inventory Manager Login, Movements, Supplier Settlement & Multi-Line Purchase | | | |
| TC-06 | Cashier 1-Day Branch Lock, Shift, Quick Add & Split Cash/Credit POS | | | |
| TC-07 | Khatabook Customer Edit, Ledger, UPI/Cash Payment & Reminder | | | |
| TC-08 | Sales History Filters, Partial/Full Return & Void Reversal | | | |
| TC-09 | Expenses, Sealed EOD Viewer, GSTR/Profit CSV & EOD Exports | | | |
| TC-10 | Audit Hash-Chain Verification, WORM Archive & Notification Messages | | | |
| TC-11 | `SUSPENDED` Login Rejection & RBAC 403 Enforcement | | | |
| TC-12 | Multi-Tenant Workspace Isolation | | | |
| TC-13 | Hyperlocal `/shop` Storefront & `/orders` Fulfillment | | | |
