# Khata-ERP Test & Manual Verification Reference Guide

**Baseline Version:** 2.0  
**Audience:** Backend Developers, QA Engineers, Architects  
**Related Docs:** [requirements_document.md](./requirements_document.md) | [technical_design.md](./technical_design.md)

---

## 1. Service Port & Transport Matrix

| Service | HTTP Port | Role / Bounded Context | Downstream Calls |
| :--- | :---: | :--- | :--- |
| `gateway-bff` | `:8080` | Edge API Gateway, JWT + Revocation check, Idempotency, `X-Khata-*` header injection | Proxies to `:8081`–`:8087` |
| `tenant-service` | `:8081` | Tenant onboarding, status lifecycle, branding, GST regime, quotas | — |
| `iam-service` | `:8082` | Registration, multi-workspace login, refresh rotation, RBAC roles, break-glass consent | — |
| `inventory-service` | `:8083` | Item master, suppliers, purchase bills (WAC), stock ledger, 2-phase Saga reservations | — |
| `sales-service` | `:8084` | POS invoices, durable Sale Saga, cash shifts, returns/voids, offline conflict quarantine | Calls `inventory-service` (`:8083`) & `khatabook-service` (`:8085`) |
| `khatabook-service` | `:8085` | Customer directory, append-only credit/debit ledger, reversals, FIFO aging | — |
| `reporting-service` | `:8086` | Operating expenses, EOD watermark snapshot, accrual vs. cash profit, CSV export | — |
| `audit-service` | `:8087` | Hash-chained WORM audit logs, integrity verification, WhatsApp/SMS/Email reminders | — |

---

## 2. Automated Verification (Unit & Integration Tests)

From `backend/` (or using the root `Makefile`):

```bat
cd backend
go test -count=1 ./pkg/... ./services/gateway-bff/... ./services/tenant-service/... ./services/iam-service/... ./services/inventory-service/... ./services/sales-service/... ./services/khatabook-service/... ./services/reporting-service/... ./services/audit-service/...
go vet ./pkg/... ./services/gateway-bff/... ./services/tenant-service/... ./services/iam-service/... ./services/inventory-service/... ./services/sales-service/... ./services/khatabook-service/... ./services/reporting-service/... ./services/audit-service/...
```

---

## 3. Starting Services Locally

### PowerShell (Windows `PS>` prompt)
> [!NOTE]
> In PowerShell, `start` is an alias for `Start-Process` (which does not accept `cmd.exe` syntax like `start "title" cmd /k ...`). Run the helper script or `Start-Process` loop below:

```powershell
# From repo root:
.\scripts\start_local.ps1

# Or directly from backend\:
foreach ($s in 'tenant-service','iam-service','inventory-service','sales-service','khatabook-service','reporting-service','audit-service','gateway-bff') {
  Start-Process powershell -ArgumentList "-NoExit", "-Command", "go run ./services/$s/cmd/server"
}
```

### Command Prompt (`cmd.exe`)
```bat
cd backend
start "tenant-service"    cmd /k go run ./services/tenant-service/cmd/server
start "iam-service"       cmd /k go run ./services/iam-service/cmd/server
start "inventory-service" cmd /k go run ./services/inventory-service/cmd/server
start "sales-service"     cmd /k go run ./services/sales-service/cmd/server
start "khatabook-service" cmd /k go run ./services/khatabook-service/cmd/server
start "reporting-service" cmd /k go run ./services/reporting-service/cmd/server
start "audit-service"     cmd /k go run ./services/audit-service/cmd/server
start "gateway-bff"       cmd /k go run ./services/gateway-bff/cmd/server
```

---

## 4. Manual Testing with Postman

Import both files from `docs/postman/`:
1. **Collection:** [khata-erp.postman_collection.json](./postman/khata-erp.postman_collection.json)
2. **Environment:** [khata-erp.local.postman_environment.json](./postman/khata-erp.local.postman_environment.json)

Select the **Khata-ERP Local (In-Memory Dev)** environment, then execute **Folder `0. Bootstrap & Auth`** requests `0.1` → `0.5` in order:
- `0.2` registers a user and auto-saves `user_id`.
- `0.3` calls `tenant-service` (`:8081`) directly with `X-Khata-Platform-Role: SOFTWARE_MANAGER` and auto-saves `tenant_id` and `tenant_code`.
- `0.4` calls `iam-service` (`:8082`) directly with `X-Khata-Permissions: *` to grant `TENANT_ADMIN` membership.
- `0.5` logs in through `gateway-bff` (`:8080`) and auto-saves `access_token` and `refresh_token`.

Once `access_token` is set, run Folders **1 → 5** in order to test white-label branding, item & purchase WAC updates, Khatabook ledger entries, the cross-service Sale Saga (`sales-service` → `inventory-service` + `khatabook-service`), offline conflict quarantine (`X-Offline-Origin: true`), split-payment partial returns (`KHATA_FIRST`), cash shift close, EOD closing, and audit verification.

> [!NOTE]
> Because `reporting-service` currently wires an in-memory `outbox.MemoryStore` without a background relay loop, recording an expense creates a `PENDING` outbox event. In local testing without a relay worker, run `Close Day EOD Snapshot` before `Record Operating Expense`, or omit `Record Operating Expense` when verifying `POST /api/v1/reports/eod/close` on a clean in-memory run.

---

## 5. Manual Testing via Windows Command Prompt (`curl.exe`)

### 5.1 Bootstrap & Login
```bat
:: 1. Register user
curl.exe -s -X POST http://localhost:8080/api/v1/auth/register -H "Content-Type: application/json" -d "{\"email\":\"owner@sharma.in\",\"phone\":\"9876543210\",\"password\":\"StrongPass#1\"}"

:: 2. Onboard tenant (note tenant_id & tenant_code)
curl.exe -s -X POST http://localhost:8081/internal/v1/tenants -H "Content-Type: application/json" -H "X-Khata-Tenant-Id: platform" -H "X-Khata-Platform-Role: SOFTWARE_MANAGER" -d "{\"company_name\":\"Sharma Traders\",\"state_code\":\"27\",\"gstin\":\"27ABCDE1234F1Z5\"}"

:: 3. Link membership (replace USER_ID, TENANT_ID, TENANT_CODE)
curl.exe -s -X POST http://localhost:8082/api/v1/iam/members -H "Content-Type: application/json" -H "X-Khata-Tenant-Id: <TENANT_ID>" -H "X-Khata-Tenant-Code: <TENANT_CODE>" -H "X-Khata-Permissions: *" -d "{\"user_id\":\"<USER_ID>\",\"company_name\":\"Sharma Traders\",\"role_name\":\"TENANT_ADMIN\",\"branch_ids\":[\"*\"]}"

:: 4. Login via Gateway (copy access_token)
curl.exe -s -X POST http://localhost:8080/api/v1/auth/login -H "Content-Type: application/json" -d "{\"identifier\":\"owner@sharma.in\",\"password\":\"StrongPass#1\",\"tenant_code\":\"<TENANT_CODE>\",\"device_id\":\"cmd-1\"}"
```

### 5.2 Cross-Service Sale Saga & Idempotency Check
```bat
set TOKEN=<access_token>

:: Create Item (copy item_id)
curl.exe -s -X POST http://localhost:8080/api/v1/inventory/items -H "Authorization: Bearer %TOKEN%" -H "Content-Type: application/json" -d "{\"sku\":\"RICE-5KG\",\"name\":\"Basmati Rice 5kg\",\"hsn_code\":\"1006\",\"gst_rate_bps\":500,\"opening_stock_milli\":10000,\"opening_cost_paise\":38000,\"selling_price_paise\":50000}"

:: Create Customer (copy customer_id)
curl.exe -s -X POST http://localhost:8080/api/v1/khatabook/customers -H "Authorization: Bearer %TOKEN%" -H "Content-Type: application/json" -d "{\"name\":\"Ramesh Kirana\",\"phone\":\"9876500001\",\"state_code\":\"27\",\"credit_limit_paise\":200000}"

:: Create Split Credit Sale (replaying same Idempotency-Key returns X-Idempotent-Replay: true)
curl.exe -i -X POST http://localhost:8080/api/v1/sales -H "Authorization: Bearer %TOKEN%" -H "Idempotency-Key: sale-cmd-001" -H "Content-Type: application/json" -d "{\"customer_id\":\"<CUSTOMER_ID>\",\"seller_state_code\":\"27\",\"lines\":[{\"item_id\":\"<ITEM_ID>\",\"qty_milli\":2000,\"unit_price_paise\":50000,\"gst_rate_bps\":500}],\"payments\":{\"cash_paise\":50000,\"digital_paise\":0,\"credit_to_khata_paise\":55000}}"
```

---

## 6. gRPC Feasibility Assessment & BloomRPC Guide

### 6.1 Feasibility Check (Current Environment)
gRPC communication between internal microservices (`sales-service` → `inventory-service` and `sales-service` → `khatabook-service`) is **100% feasible immediately**:
- **Compiler & Codegen Installed:** `protoc.exe` (`D:\protoc-33.2\bin\protoc.exe`), `protoc-gen-go.exe`, and `protoc-gen-go-grpc.exe` (`C:\Users\bkojh\go\bin\`) are installed on this machine.
- **Go Modules Cached Locally:** `google.golang.org/grpc` (up to `v1.84.0`) and `google.golang.org/protobuf` (up to `v1.36.12`) are present in the local Go module cache (`C:\Users\bkojh\go\pkg\mod`).
- **Hexagonal Readiness:** `sales-service` already isolates downstream calls behind `InventoryClient` and `KhatabookClient` interfaces ([application/service.go](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/backend/services/sales-service/internal/application/service.go)), so adding a gRPC adapter alongside the HTTP adapter requires zero domain or application logic changes.
- **Current Runtime State:** All 8 services currently expose **HTTP/JSON** only (`:8080`–`:8087`). Live BloomRPC calls require adding `google.golang.org/grpc` listeners (e.g., `:9083` on `inventory-service` and `:9085` on `khatabook-service`) and running `protoc` codegen on the contracts in `docs/proto/`.

### 6.2 BloomRPC Import & Payload Dump
1. Open **BloomRPC** and import the two Proto3 files:
   - [inventory.proto](./proto/inventory/v1/inventory.proto)
   - [khatabook.proto](./proto/khatabook/v1/khatabook.proto)
2. Use the sample payloads and metadata headers in [bloomrpc_requests.json](./bloomrpc/bloomrpc_requests.json):
   - **Inventory gRPC Target (once enabled):** `localhost:9083`
   - **Khatabook gRPC Target (once enabled):** `localhost:9085`
   - **Required Metadata Tab JSON:** `x-khata-tenant-id`, `x-khata-branch-id`, `x-khata-actor-id`, `x-khata-role-name`, `x-khata-permissions`, and `traceparent`.
3. Generate Go gRPC stubs when ready to wire live gRPC transport:
   ```bat
   protoc -I docs/proto --go_out=backend --go_opt=module=github.com/khata-erp/backend --go-grpc_out=backend --go-grpc_opt=module=github.com/khata-erp/backend docs/proto/inventory/v1/inventory.proto docs/proto/khatabook/v1/khatabook.proto
   ```

---

## 7. Distributed Cache, Rate-Limit & DDoS Hardening Verification

- Start local Redis (`infra/docker-compose.yml` -> `docker compose up -d redis`), then set `REDIS_ADDR=localhost:6379` before starting `gateway-bff`, `iam-service`, and `sales-service`.
- **Rate-Limit Headers:** Every request through `gateway-bff` (`:8080`) returns `X-RateLimit-Limit`, `X-RateLimit-Remaining`, and `X-RateLimit-Reset`, plus security headers (`X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Strict-Transport-Security`, `Content-Security-Policy`).
- **Brute-Force Check:** Sending >20 requests/min to `POST /api/v1/auth/login` from the same IP triggers `429 Too Many Requests` with `Retry-After`.
- **Payload Cap Check:** Sending a >1 MB request body is rejected by `http.MaxBytesReader` (`httpx.BodyLimitMiddleware`).

---

## 8. GitHub Actions Feature CI/CD Pipeline

The workflow [feature-cicd.yml](../.github/workflows/feature-cicd.yml) triggers on pushes to `feature/**` and `feat/**` (plus `workflow_dispatch`) and runs 4 stages:
1. **`coding-standards-and-tests`**: `gofmt -l`, `go vet`, `golangci-lint` ([.golangci.yml](../backend/.golangci.yml)), `govulncheck`, and `go test -race -count=1`.
2. **`build-and-push-dockerhub`**: Builds all 8 services via [backend/Dockerfile](../backend/Dockerfile) and pushes `:${{ github.sha }}` and `:${{ github.ref_slug }}` tags to Docker Hub.
3. **`deploy-to-server`**: Copies [docker-compose.deploy.yml](../infra/docker-compose.deploy.yml) to the deployment host over SSH, pulls the new images, and restarts the stack.
4. **`e2e-testing`**: Runs [scripts/e2e_smoke.sh](../scripts/e2e_smoke.sh) against the deployed server.

### Required GitHub Repository Secrets
- `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN`
- `DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_SSH_KEY`, `DEPLOY_PORT` (optional, default `22`)
- `DEPLOY_JWT_SECRET`, `DEPLOY_INTERNAL_AUTH_SECRET` (32+ char production signing keys used by the deployed services)
