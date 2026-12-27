# Khata-ERP User & Operations Manual

**Related Docs:** [GCP Staging Setup & Deploy Guide](./gcp_staging_setup_guide.md) | [UI E2E Tester Guide](./staging_ui_tester_guide.md) | [Manual API & CLI Testing Guide](./manual_testing_guide.md) | [Requirements Document](./requirements_document.md) | [Technical Design](./technical_design.md)

---

## 1. Architecture & Ports Overview

| Component | Port / Location | Purpose |
| :--- | :---: | :--- |
| **Web Application (`@khata/web`)** | `http://localhost:3000` | Next.js 15 ERP Workspace, POS Counter & Platform Console |
| **Mobile App (`@khata/mobile`)** | Expo Go / Emulator | React Native (Expo 52) Offline-First POS & Khatabook App (`expo-sqlite`) |
| **API Gateway (`gateway-bff`)** | `http://localhost:8080` | Single entry point for Web/Mobile (`JWT`, Redis revocation, idempotency, rate limiting) |
| **Microservices (7 domain services)** | `:8081` – `:8087` | `tenant`, `iam`, `inventory`, `sales`, `khatabook`, `reporting`, `audit` |

---

## 2. Starting the Backend Stack

### Option A: Smart Pre-Check Startup (Recommended)
Ensure `.env` has valid `MONGODB_URI` credentials (or comment it out / uncomment the local replica set URI in `.env`) and Docker Desktop is running. `smart_deploy.ps1` inspects your `.env`, running ports, and Docker containers/images **before** starting or pulling anything:

```powershell
# Start Redis (and local MongoDB/OTel if configured) + run 8 Go services locally with .env loaded:
.\scripts\smart_deploy.ps1 -Mode local

# Or run full Docker Compose stack (requires DOCKERHUB_USERNAME=bkojha in .env):
.\scripts\smart_deploy.ps1 -Mode docker

# Rebuild images from local source before starting containers:
.\scripts\smart_deploy.ps1 -Mode docker -BuildLocal
```

### Option B: Direct Docker Compose Stack
1. Ensure your root `.env` file is configured (MongoDB Atlas URI or local replica set, JWT/HMAC secrets, Docker Hub image prefix, and `ALLOWED_ORIGINS` allowing `http://localhost:3000`).
2. Start all services from the repository root (`pull_policy: if_not_present` prevents re-pulling existing local images):

```powershell
docker compose -f infra/docker-compose.deploy.yml --env-file .env up -d
```

3. Verify Gateway health:

```powershell
Invoke-RestMethod http://localhost:8080/healthz
```

4. Restart or rebuild containers when needed:

```powershell
# Quick restart (same images & .env)
docker compose -f infra/docker-compose.deploy.yml --env-file .env restart

# Full stop & recreate (required after .env edits)
docker compose -f infra/docker-compose.deploy.yml --env-file .env down
docker compose -f infra/docker-compose.deploy.yml --env-file .env up -d

# Rebuild & recreate just the web container after local frontend/apps/web changes
docker build -f frontend/Dockerfile --build-arg NEXT_PUBLIC_GATEWAY_URL=http://localhost:8080 -t bkojha/khata-erp-web:latest frontend
docker compose -f infra/docker-compose.deploy.yml --env-file .env up -d --force-recreate web
```

### Option C: Local Go Development Stack (Direct)
From the repository root:

```powershell
.\scripts\start_local.ps1
```

---

## 3. Running the Web Application (`@khata/web`)

### Prerequisites & Setup
Run once (already installed in this workspace):

```powershell
cd frontend
npm install
```

Optional environment override in `frontend/apps/web/.env.local`:

```env
NEXT_PUBLIC_GATEWAY_URL=http://localhost:8080
```

> Make sure `ALLOWED_ORIGINS` in the backend `.env` includes `http://localhost:3000` (or `*`) so browser requests from Next.js to `:8080` are permitted.

### Development Mode
```powershell
cd frontend
npm run dev:web
```
Open **`http://localhost:3000`** in your browser.

### Production Build & Start
```powershell
cd frontend
npm --workspace=@khata/web run build
npm --workspace=@khata/web run start
```

### Web Workspace Modules (`/login` through `/platform`)
1. **Sign In, Onboarding & Registration (`/login`)**
   - **Sign In:** Enter email/phone identifier and password (TOTP MFA or workspace picker only appear when required). Suspended or pending memberships surface explicit `SUSPENDED` / `PENDING_APPROVAL` feedback.
   - **Onboard Business:** Provision a new tenant workspace with company name, GST state code, local **ZIP / PIN Code** (auto-detected or manual), GSTIN/regime, and optional **Shop/Office Photo** uploaded to CDN (`/api/v1/auth/onboard-media`).
   - **Register User:** Create a standalone user account (`email`, `phone`, `password`, optional `postal_code` / `city` / `address`). Unattached users can activate **Nearby Shops (`/shop`)** directly on first login.
   - Dynamically loads white-label branding colors, logos, shop photo, and authorized store branches (`CASHIER` users lock their active counter branch for max 1 day / until midnight).
2. **Daily Pulse Dashboard (`/`)**
   - Displays Daily Net Taxable Sales, Daily Net Profit, Total Khatabook Receivables, Low-Stock SKU count, Offline Sync Alerts, and Accrual Margin vs. Cash Collected split with interactive detail popups. *(Cashiers see their scoped Cashier Dashboard.)*
3. **POS Counter Terminal (`/sales/pos`)**
   - **Keyboard Shortcuts:** Press **`F2`** to focus SKU/barcode search; press **`Enter`** on barcode/SKU to scan-add; press **`F9`** to submit checkout.
   - **Cross-Branch Search & Invoice Slip Pickup:** Searches inventory **across all store branches** (`all_branches=true`) with full cursor pagination (`>200` SKUs supported), plus **Invoice / Slip Lookup** to collect payment for online pickup orders. Use **Refresh Stock** to pull latest quantities.
   - **Cart & GST:** Add SKUs, apply offers, hold/park a cart, select or quick-create a customer (`QuickCustomerModal`), and optionally attach Customer GSTIN for B2B invoices.
   - **Split Payment:** Split total (INR) across **Cash**, **Digital / UPI**, and **Credit to Khata**, respecting `/settings` defaults (`khata_counter_prefs_v1`).
   - **Cash Shift Drawer (`CashShiftBar`):** Open/close cash shifts and track variance (auto-updated by cash sales, cash Khata collections, cash refunds, and `CASH_DRAWER` expenses).
4. **Online Customer Orders (`/orders`) & Hyperlocal Storefront (`/shop`)**
   - **Customers (`/shop`):** Discover nearby shops matched by local PIN code, browse full paginated catalogs (`fetchShopInventory` iterates all cursor pages), choose **Doorstep Delivery** or **Shop Pickup** (`PAY_ONLINE` / `PAY_ON_DELIVERY`), and track status in **My Orders**.
   - **Store Staff (`/orders`):** Filter by status (`PLACED`, `PACKING`, `INVOICED`, `OUT_FOR_DELIVERY`, `READY_FOR_PICKUP`, `DELIVERED`, `PICKED_UP`), search/date/fulfillment type, apply item/bill offers, generate the GST invoice, and mark delivery or counter pickup complete.
5. **Sales Invoices, Returns & Offline Quarantine (`/sales`)**
   - Search and filter by business date and status (`FINALIZED`, `PARTIAL_RETURN`, `FULL_RETURN`, `VOIDED`, `NEEDS_RECONCILIATION`) with **Load More** cursor pagination, print GST receipts, process **Partial Return**, **Full Return**, or supervisor-approved **VOID** with explicit `refund_mode` (`CASH`, `DIGITAL`, `STORE_CREDIT`), and resolve items in the **Offline Sync Quarantine Queue**.
6. **Khatabook Ledgers (`/khatabook`)**
   - Add or **Edit Customer** profiles (`PATCH`), filter paginated customer and ledger lists (**Load More**), post entries with `CASH` / `UPI` / `BANK_TRANSFER` modes (auto-updating open cash drawer on `CASH` receipts), filter by date range, download **Statement PDF**, reverse erroneous entries, and send **WhatsApp / SMS / Email** reminders.
7. **Inventory, Adjustments, Movements & Purchases (`/inventory`)**
   - Search branch-isolated SKUs (`barcode`, `hsn_code`, `cess_bps`, image upload to CDN), view **Stock Movement History** per item or branch (`GET /api/v1/inventory/movements`), apply decimal adjustments/damage write-offs, view the **Suppliers** payable table and settle balances (**Settle Payable** -> `POST /api/v1/suppliers/{id}/payments`), and record **Multi-Line Purchase Bills** (`PUR/...`, WAC recalculation) with **Load More** pagination.
8. **Reports, Daily Close (EOD) & GSTR (`/reports`)**
   - Record operating expenses with explicit payment modes (`CASH_DRAWER`, `PETTY_CASH`, `BANK_UPI`), inspect **Sealed Daily EOD Snapshots** (`GET /api/v1/reports/eod`), review **Profit & Cash Basis Breakdown** and **GSTR-1 / 3B Rate Summary**, seal EOD (`Seal Daily EOD`), and export **EOD CSV / PDF / XLSX**, **GSTR CSV**, and **Profit CSV**.
9. **Audit & Traceability (`/audit`)**
   - Filter immutable audit logs by `entity_type` and `Txn ID` with **Load More** pagination, run **Verify Hash Chain**, trigger **Archive to WORM** (`/api/v1/audit/archive`), and review notification receipts including dispatched **Message** bodies.
10. **Company, Branding & Users (`/admin`) & Counter Settings (`/settings`)**
    - **Admin (`/admin`):** Manage white-label theme colors/logos/headers/footers/shop photo (with one-click revert-back snapshot), multi-branch creation & branch managers (enforcing platform branch quotas), staff creation/role assignment with **Branch Scope**, **Revoke Sessions**, custom roles, support consent tokens, and `MfaEnrollmentCard` TOTP 2FA. *(Only the Application Owner / `SOFTWARE_MANAGER` can create or manage `TENANT_ADMIN` accounts.)*
    - **Settings (`/settings`):** Configure per-device counter defaults (`khata_counter_prefs_v1`), Cashier 1-day branch selection, and personal TOTP 2FA (`MfaEnrollmentCard`).
11. **Platform Console (`/platform`)** *(Platform Managers only)*
    - Configure global branch limits and pricing slabs, view/create/activate/suspend tenant workspaces, enter consent-gated impersonation sessions, and return cleanly via **Exit Support View**.

---

## 4. Running the Mobile App (`@khata/mobile`)

### Configure Gateway URL
Create `frontend/apps/mobile/.env` if running on an emulator or physical phone:

```env
# Android Emulator -> host PC localhost:8080
EXPO_PUBLIC_GATEWAY_URL=http://10.0.2.2:8080

# Or for a physical device on the same Wi-Fi network, use your PC's LAN IP:
# EXPO_PUBLIC_GATEWAY_URL=http://192.168.1.50:8080
```

### Start Android Emulator & Expo (Recommended Port `8090`)
> Because backend microservices occupy ports **`8080`–`8087`** (for example, `tenant-service` listens on `8081`), always start Expo Metro on a separate port such as **`8090`**.

```powershell
# 1. Add Android SDK platform-tools & emulator to PATH for the current PowerShell session
$env:ANDROID_HOME = "$env:LOCALAPPDATA\Android\Sdk"
$env:PATH = "$env:ANDROID_HOME\platform-tools;$env:ANDROID_HOME\emulator;$env:PATH"

# 2. List available AVDs and launch one (e.g. Medium_Phone_API_36.1)
& "$env:ANDROID_HOME\emulator\emulator.exe" -list-avds
Start-Process "$env:ANDROID_HOME\emulator\emulator.exe" -ArgumentList "-avd", "Medium_Phone_API_36.1"

# 3. Verify the emulator shows as "device" (if "offline", run: adb kill-server; adb start-server)
adb devices

# 4. Start Metro on port 8090 (if port 8090 was left held by a frozen terminal, free it first)
Get-NetTCPConnection -LocalPort 8090 -State Listen -ErrorAction SilentlyContinue | ForEach-Object { Stop-Process -Id $_.OwningProcess -Force }
npm --prefix frontend/apps/mobile run start -- --port 8090 --clear
```
- When Metro starts, press **`a`** to launch **Expo Go** on the Android emulator (or press **`r`** to reload). *(A transient boot-time `Unable to connect to adb daemon on port: 5037` warning in the emulator window is normal as long as `* daemon started successfully` appears and `adb devices` lists `device`.)*

### Stop Android Emulator & Expo
```powershell
# 1. Gracefully shut down the running Android emulator (or click the X close button)
& "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe" -s emulator-5554 emu kill

# 2. Force-stop if the emulator window is frozen/unresponsive
Get-Process -Name "qemu-system-x86_64*", "emulator*" -ErrorAction SilentlyContinue | Stop-Process -Force
& "$env:LOCALAPPDATA\Android\Sdk\platform-tools\adb.exe" kill-server

# 3. Stop Expo Metro (press Ctrl + C in its PowerShell terminal, or kill port 8090 if stuck)
Get-NetTCPConnection -LocalPort 8090 -ErrorAction SilentlyContinue | ForEach-Object { Stop-Process -Id $_.OwningProcess -Force }
```

### Mobile Tabs & Offline-First Behavior
- **Merchant / Staff Bottom Tabs (role-gated):**
  - **Home:** Shows tenant branding header with active branch, **1-day Cashier counter branch picker** (or **Manager branch switcher**), Today's Net Profit / Sales summary, live catalog & customer counts, and **Refresh Catalog & Sync**.
  - **POS:** Search cached catalog (`local_items`), tap **Refresh Stock** for live quantities, tap **`+ Add / Search Customer`** (under Customer Account) to search or onboard customers in-flow, select **Full Cash**, **Full UPI**, or **Full Khata Credit**, and tap **Finalize Bill (Works Offline)** (`expo-sqlite` queue + `OFFREC-...` receipt preview & WhatsApp/text share).
  - **Orders:** View incoming storefront orders and update order status / fulfillment / extra discounts.
  - **Bills (`SALES`):** Open/Close Cash Shifts, search finalized sales history, and process **Partial Return**, **Full Return**, or supervisor-approved **Void** with `refund_mode`.
  - **Khata:** Shows **Total Khata Credit Receivable** across all customers (initialized automatically with any customer selected/created on **POS**), records **You Got (-Due)** / **You Gave (+Udhaar)** entries, and launches WhatsApp reminders (`wa.me`).
  - **Stock:** Browse, add, or **Edit** inventory items (including `barcode` and Gallery/Camera CDN image upload) and adjust stock.
  - **Admin:** Manage staff users/roles/branch scope & **Revoke** sessions, add branches, upload Shop/Logo photos in **Branding**, and seal Daily EOD.
  - **Sync (`CONFLICTS`):** Non-blocking local queue quarantine (`sync_conflicts`) plus **Server Reconciliation Queue** resolution (`/api/v1/sales/offline-conflicts`).
  - **Sign Out:** Checks unsynced offline bills first and signs out cleanly from the bottom tab bar.
- **Customer Storefront Bottom Tabs (`CUSTOMER` role):**
  - **NEARBY SHOPS:** Capture locality PIN code during setup, browse debounced PIN/name shop search results, add items to cart, and place doorstep delivery or pickup orders.
  - **MY ORDERS:** Track submitted order status and pickup/delivery details.
  - **Sign Out:** Signs out from the bottom tab bar.

---

## 5. Frontend & Backend Verification Commands

### Frontend Checks (`frontend/`)
```powershell
cd frontend
npm run typecheck
npm --workspace=@khata/web run build
```

### Backend Checks (`backend/`)
```powershell
gofmt -l backend
# Run inside each module (or loop over all 10 go.mod folders):
cd backend\tests
go vet ./...
go test -v -count=1 ./...
```

---

## 6. Deploying to GCP

- **Cloud Run + Memorystore Redis + Global Load Balancer (Terraform Staging & Prod):** Follow [gcp_staging_setup_guide.md](./gcp_staging_setup_guide.md) for project setup, Secret Manager, Artifact Registry image mirroring, `terraform apply`, cost monitoring, and `terraform destroy`.
- **UI End-to-End Test Playbook (Local & GCP):** Follow [staging_ui_tester_guide.md](./staging_ui_tester_guide.md).
- **Automated Docker VM Release Pipeline (`v*.*.*`):** Releases triggered on version tags (`v*.*.*` via [release-cicd.yml](../.github/workflows/release-cicd.yml)) run four stages:
1. `release-quality-gate` (`gofmt`, `go vet`, `golangci-lint`, `govulncheck`, `go test -race`)
2. `build-and-push-release-images` (pushes 8 Docker images to Docker Hub)
3. `deploy-production` (copies `infra/docker-compose.deploy.yml` & `scripts/e2e_smoke.sh` over SSH/SCP to your GCP VM and starts containers)
4. `release-e2e-verification` (runs `./scripts/e2e_smoke.sh` against the live gateway)

If **`Deploy Release to GCP Target Server`** fails with `Error: can't connect without a private SSH key or password`, configure these in your GitHub repository under:

**GitHub Repo -> `Settings` -> `Secrets and variables` -> `Actions`**

### Required Repository Secrets (`Secrets` tab)
| Secret Name | Value |
| :--- | :--- |
| `DOCKERHUB_USERNAME` | Docker Hub username owning `khata-erp-*` images |
| `DOCKERHUB_TOKEN` | Docker Hub access token |
| `DEPLOY_HOST` | Public IP or hostname of your GCP Compute Engine VM |
| `DEPLOY_USER` | SSH username on the GCP VM (e.g., `ubuntu`) |
| `DEPLOY_SSH_KEY` | Private SSH key (`-----BEGIN OPENSSH PRIVATE KEY----- ...`) matching the public key on the VM |
| `DEPLOY_PORT` | *(Optional)* SSH port (defaults to `22` if omitted) |
| `DEPLOY_JWT_SECRET` | Production JWT secret (32+ random characters) |
| `DEPLOY_INTERNAL_AUTH_SECRET` | Production internal HMAC secret (32+ random characters) |
| `DEPLOY_MONGODB_URI` | Production MongoDB Atlas connection URI (`mongodb+srv://...`) |

### Optional Repository Variables (`Variables` tab)
| Variable Name | Value |
| :--- | :--- |
| `ALLOWED_ORIGINS` | Allowed CORS origins (e.g., your web app domain; defaults to `*`) |
| `DEPLOY_GATEWAY_URL` | Full URL for post-release smoke tests (defaults to `http://<DEPLOY_HOST>:8080`) |

### GCP Target VM Prerequisites
- Install Docker Engine & Docker Compose plugin on the Compute Engine VM.
- Ensure your SSH public key is added to `~/.ssh/authorized_keys` (or GCP VM Metadata SSH keys).
- Allow TCP port **`8080`** (and `22` for GitHub Actions SSH/SCP) in the GCP VPC firewall rules.
