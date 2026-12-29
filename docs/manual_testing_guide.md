# Khata-ERP Test & Manual Verification Reference Guide

**Baseline Version:** 2.0  
**Audience:** Backend Developers, QA Engineers, Architects  
**Related Docs:** [requirements_document.md](./requirements_document.md) | [technical_design.md](./technical_design.md)

---

## 1. Service Port & Transport Matrix

| Service | HTTP Port | Role / Bounded Context | Downstream Calls |
| :--- | :---: | :--- | :--- |
| `gateway-bff` | `:8080` | Edge API Gateway, JWT + Revocation check, Idempotency, `X-Khata-*` HMAC header signing, Marketplace/Payment/Media, `/readyz` & `/metrics` | Proxies to `:8081`–`:8087` |
| `tenant-service` | `:8081` | Tenant onboarding, status lifecycle, branding, branches, GST regime, quotas, `/readyz`, `/metrics` | — |
| `iam-service` | `:8082` | Registration, multi-workspace login, lockout (`429`), refresh rotation (`TokenVersion`), RBAC roles, break-glass consent, `/readyz`, `/metrics` | — |
| `inventory-service` | `:8083` / gRPC `:9083` | Item master, suppliers, purchase bills (WAC), stock ledger, 2-phase Saga reservations, `/readyz`, `/metrics` | — |
| `sales-service` | `:8084` | POS invoices, customer orders & `PaymentAttempt` tracking, durable Sale Saga, cash shifts, returns/voids, offline conflicts, `/readyz`, `/metrics` | Calls `inventory-service` (`:8083`/gRPC `:9083`) & `khatabook-service` (`:8085`/gRPC `:9085`) |
| `khatabook-service` | `:8085` / gRPC `:9085` | Customer directory, append-only credit/debit ledger, reversals, FIFO aging, `/readyz`, `/metrics` | — |
| `reporting-service` | `:8086` | Operating expenses, EOD watermark snapshot, accrual/cash profit, GSTR-1 & Monthly GST (GSTR-3B) ITC, formula-safe CSV/PDF/XLSX exports, `/readyz`, `/metrics` | Outbox relay loop (2s) + Pub/Sub consumer |
| `audit-service` | `:8087` | Hash-chained WORM audit logs, integrity verification, WhatsApp/SMS/Email/Twilio reminders, `/readyz`, `/metrics` | — |

---

## 2. Automated Verification (Unit & Integration Tests)

From `backend/` (or using the root `Makefile`):

```bat
cd backend
go test -count=1 ./pkg/... ./services/gateway-bff/... ./services/tenant-service/... ./services/iam-service/... ./services/inventory-service/... ./services/sales-service/... ./services/khatabook-service/... ./services/reporting-service/... ./services/audit-service/... ./tests/...
go vet ./pkg/... ./services/gateway-bff/... ./services/tenant-service/... ./services/iam-service/... ./services/inventory-service/... ./services/sales-service/... ./services/khatabook-service/... ./services/reporting-service/... ./services/audit-service/... ./tests/...
```

Frontend & Terraform verification (from repo root):
```powershell
npm --prefix frontend run typecheck
npm --prefix frontend --workspace=@khata/web run build
npm --prefix frontend audit --workspace=@khata/web --omit=dev --audit-level=critical
terraform "-chdir=infra/terraform" fmt -check -recursive
terraform "-chdir=infra/terraform" validate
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
- `0.3` provisions a tenant through `gateway-bff` (`{{gateway_url}}/api/v1/platform/tenants`) with signed platform manager Bearer JWT (`sm_token`) and auto-saves `tenant_id` and `tenant_code`.
- `0.4` assigns `TENANT_ADMIN` membership through `gateway-bff` (`{{gateway_url}}/api/v1/iam/members`) with `admin_bootstrap_token`.
- `0.5` logs in through `gateway-bff` (`:8080`) and auto-saves `access_token` and `refresh_token`.

Once `access_token` is set, run Folders **1 → 5** in order to test white-label branding, item & purchase WAC updates, Khatabook ledger entries, the cross-service Sale Saga (`sales-service` → `inventory-service` + `khatabook-service`), offline conflict quarantine (`X-Offline-Origin: true`), split-payment partial returns (`KHATA_FIRST`), cash shift close, EOD closing, Monthly GST (`GSTR-3B Summary`), and audit verification. *(Note: `reporting-service` runs `outbox.StartRelayLoop` every 2 seconds.)*

---

## 5. Manual Testing via Windows Command Prompt (`curl.exe`)

### 5.1 Bootstrap & Login (via `gateway-bff` — Internal Ports Reject Unsigned Calls)
> All backend microservices enforce signed `X-Khata-Internal-Sig` headers (`InternalContextMiddlewareWithSigning` fails closed when `INTERNAL_AUTH_SECRET` is configured). Always call external `/api/v1/*` routes through `gateway-bff` (`:8080`):

```bat
:: 1. Self-serve onboard a business & admin via Gateway (returns 201 with access_token, refresh_token, tenant_id, tenant_code)
curl.exe -s -X POST http://localhost:8080/api/v1/auth/onboard -H "Content-Type: application/json" -d "{\"company_name\":\"Sharma Traders\",\"state_code\":\"27\",\"postal_code\":\"400001\",\"gstin\":\"27ABCDE1234F1Z5\",\"email\":\"owner@sharma.in\",\"phone\":\"9876543210\",\"password\":\"StrongPass#1\"}"

:: 2. Sign in via Gateway (note 5 consecutive failed logins trigger 15m 429 ACCOUNT_LOCKED)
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

### 5.3 Monthly GST (GSTR-3B) & Payment Failure Traceback
```bat
:: Monthly GST Output vs. Purchase ITC summary & CSV
curl.exe -s "http://localhost:8080/api/v1/reports/gstr/monthly?month=2026-12" -H "Authorization: Bearer %TOKEN%"
curl.exe -s "http://localhost:8080/api/v1/reports/gstr/monthly/export.csv?month=2026-12" -H "Authorization: Bearer %TOKEN%"

:: Record client payment failure / request fresh retry session (Customer Bearer token)
curl.exe -s -X POST http://localhost:8080/api/v1/marketplace/payments/failure -H "Authorization: Bearer %CUST_TOKEN%" -H "Content-Type: application/json" -d "{\"order_id\":\"<ORDER_ID>\",\"error_code\":\"GATEWAY_ERROR\",\"error_reason\":\"issuer_bank_down\",\"error_source\":\"bank\",\"error_description\":\"Bank UPI server busy\"}"
curl.exe -s -X POST http://localhost:8080/api/v1/marketplace/orders/<ORDER_ID>/retry-payment -H "Authorization: Bearer %CUST_TOKEN%" -H "Content-Type: application/json" -d "{}"
```

---

## 6. gRPC Runtime & BloomRPC Guide

### 6.1 Current gRPC Architecture
gRPC communication between internal microservices (`sales-service` → `inventory-service` and `sales-service` → `khatabook-service`) is **live by default**:
- **Pre-Generated Stubs (`backend/pkg/gen/`):** `inventory/v1` and `khatabook/v1` stubs compiled from `docs/proto/` are already checked into `backend/pkg/gen/`.
- **Live gRPC Listeners:** `inventory-service` binds `:9083` (`GRPC_PORT`, disable with `off`) and `khatabook-service` binds `:9085`, both protected by `auth.UnaryServerAuthInterceptor` (`X-Khata-Internal-Ts` + `X-Khata-Internal-Sig` HMAC-SHA256 verification).
- **`sales-service` Downstream Transport:** Configurable via `INVENTORY_GRPC_ADDR` / `KHATABOOK_GRPC_ADDR` (`inventory-service:9083`, `khatabook-service:9085` in `docker-compose.deploy.yml`).

### 6.2 BloomRPC Import & Payload Dump
1. Open **BloomRPC** and import the two Proto3 files:
   - [inventory.proto](./proto/inventory/v1/inventory.proto)
   - [khatabook.proto](./proto/khatabook/v1/khatabook.proto)
2. Use the sample payloads and metadata headers in [bloomrpc_requests.json](./bloomrpc/bloomrpc_requests.json):
   - **Inventory gRPC Target:** `localhost:9083`
   - **Khatabook gRPC Target:** `localhost:9085`
   - **Required Metadata Tab JSON:** `x-khata-tenant-id`, `x-khata-branch-id`, `x-khata-actor-id`, `x-khata-role-name`, `x-khata-permissions`, `x-khata-internal-ts`, `x-khata-internal-sig` (signed with `INTERNAL_AUTH_SECRET`), and `traceparent`.
3. Regenerate Go gRPC stubs if modifying `.proto` contracts:
   ```bat
   protoc -I docs/proto --go_out=backend --go_opt=module=github.com/khata-erp/backend --go-grpc_out=backend --go-grpc_opt=module=github.com/khata-erp/backend docs/proto/inventory/v1/inventory.proto docs/proto/khatabook/v1/khatabook.proto
   ```

---

## 7. Distributed Cache, Rate-Limit, Probes & Security Hardening Verification

- Start local Redis (`docker compose -f infra/docker-compose.yml up -d redis`), then set `REDIS_ADDR=localhost:6379` before starting `gateway-bff`, `iam-service`, and `sales-service`.
- **Probes, Metrics & Tracing:** Verify `GET /healthz`, `GET /readyz` (Redis ping on `gateway-bff`), `GET /metrics` (Prometheus format `khata_http_requests_total`), and W3C `traceparent` / `X-Trace-Id` response headers across all 8 services.
- **Rate-Limit & Security Headers:** Every request through `gateway-bff` (`:8080`) returns `X-RateLimit-Limit`, `X-RateLimit-Remaining`, and `X-RateLimit-Reset`, plus security headers (`X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Strict-Transport-Security`, `Cache-Control: no-store`, and `Content-Security-Policy`; `/api/v1/media/*` sends `Content-Security-Policy: sandbox`). Production CORS (`TrustedCORSMiddlewareWithEnv`) rejects `*` and empty allowlists, while Next.js emits browser CSP/frame headers (`next.config.mjs`).
- **Brute-Force Check:** Sending >20 requests/min to `POST /api/v1/auth/login` from the same IP triggers `429 Too Many Requests` with `Retry-After`; 5 consecutive failed password or MFA attempts for the same account trigger a 15-minute `429 ACCOUNT_LOCKED`.
- **Payload Cap Check:** Sending a >1 MB JSON request body (or >5 MB media upload) is rejected by `http.MaxBytesReader` (`httpx.BodyLimitWithOverrides`).

---

## 8. GitHub Actions Feature CI/CD Pipeline

The workflow [feature-cicd.yml](../.github/workflows/feature-cicd.yml) triggers on pushes to `feature/**` and `feat/**` (plus `workflow_dispatch`) and runs 4 jobs:
1. **`coding-standards-and-tests`**: `gofmt -l`, `go vet`, `golangci-lint` v2.15 ([.golangci.yml](../backend/.golangci.yml)), `govulncheck`, and `go test -race -count=1`.
2. **`frontend-and-infra-checks`**: `npm run typecheck`, strict `@khata/web` prod `npm audit --omit=dev --audit-level=critical` (+ advisory full-monorepo audit), mobile/shared-types `node --test`, `next build`, `terraform fmt`/`validate`, and `aquasecurity/trivy-action@v0.36.0` IaC scan.
3. **`build-and-push-dockerhub`**: Builds all 8 Go services via [backend/Dockerfile](../backend/Dockerfile) and pushes `:${{ github.sha }}` and branch tags to Docker Hub.
4. **`build-and-push-web-image`**: Builds [frontend/Dockerfile](../frontend/Dockerfile) and pushes `khata-erp-web` to Docker Hub.

*(VM SSH deployment and `scripts/e2e_smoke.sh` run on `v*.*.*` release tags in [release-cicd.yml](../.github/workflows/release-cicd.yml).)*

### Required GitHub Repository Secrets (Feature CI/CD)
- `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN`
