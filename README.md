# Khata-ERP SaaS Monorepo

Multi-tenant, white-label Khatabook + Inventory + Daily Sales + Daily Profit ERP built with **Go Microservices**, **MongoDB Atlas**, **Google Cloud Platform (GCP)**, **Next.js (Web)**, and **React Native (Android + iOS)**.

## Structure
- `backend/pkg` — Shared Go platform foundations (`tenant`, `auth`, `db`, `cache`, `httpx`, `gst`, `idempotency`, `audit`, `outbox`, `telemetry`, `payment`, `ratelimit`, `storage`, `ulid`, `gen`)
- `backend/services` — 8 Hexagonal Go microservices (`gateway-bff`, `tenant-service`, `iam-service`, `inventory-service` + gRPC `:9083`, `sales-service`, `khatabook-service` + gRPC `:9085`, `reporting-service`, `audit-service`)
- `frontend/packages` — Shared TypeScript packages (`@khata/shared-types`, `@khata/theme-tokens`, `@khata/api-client`)
- `frontend/apps/web` — Next.js ERP & Platform Console
- `frontend/apps/mobile` — React Native (Expo) Android/iOS Offline-First App
- `infra/` — Local Docker Compose stacks & GCP Cloud Run / Memorystore / Load Balancer Terraform (`infra/terraform/`)

---

## Documentation Index

| Guide | Purpose |
| :--- | :--- |
| [User & Local Operations Manual](docs/user_manual.md) | Run locally (`smart_deploy.ps1 -Mode local`, Docker Compose, Web & Mobile dev) |
| [GCP Staging Setup & Deployment Guide](docs/gcp_staging_setup_guide.md) | GCP project/billing, APIs, Secrets, Artifact Registry, Terraform apply, cost monitoring & teardown |
| [End-to-End UI Tester Guide](docs/staging_ui_tester_guide.md) | Step-by-step browser QA test cases (`TC-01`–`TC-13`) for both local & GCP staging |
| [Manual API, CLI & gRPC Testing Guide](docs/manual_testing_guide.md) | Go tests, Postman collection (`docs/postman/`), `curl.exe`, and BloomRPC gRPC payloads |
| [Requirements Document](docs/requirements_document.md) & [Technical Design](docs/technical_design.md) | Architecture, domain invariants, and security specs |

---

## Quick Start (Local)

1. Review `.env` (verify `MONGODB_URI`, or switch to local Docker MongoDB, and ensure Docker Desktop is running for Redis).
2. Start the 8 Go backend services (`:8080`–`:8087`, plus gRPC `:9083` / `:9085`):
   ```powershell
   .\scripts\smart_deploy.ps1 -Mode local
   ```
3. Start the Next.js Web UI (`http://localhost:3000`):
   ```powershell
   npm --prefix frontend run dev:web
   ```
4. Verify `curl.exe -s http://localhost:8080/healthz`, `curl.exe -s http://localhost:8080/readyz`, and `curl.exe -s http://localhost:8080/metrics`, then follow [docs/staging_ui_tester_guide.md](docs/staging_ui_tester_guide.md).

## Quick Verification (Tests & Terraform)

```powershell
# Backend formatting, vet & tests (from backend/)
gofmt -l backend/
Push-Location backend
go vet ./pkg/... ./services/gateway-bff/... ./services/tenant-service/... ./services/iam-service/... ./services/inventory-service/... ./services/sales-service/... ./services/khatabook-service/... ./services/reporting-service/... ./services/audit-service/... ./tests/...
go test -count=1 ./pkg/... ./services/gateway-bff/... ./services/tenant-service/... ./services/iam-service/... ./services/inventory-service/... ./services/sales-service/... ./services/khatabook-service/... ./services/reporting-service/... ./services/audit-service/... ./tests/...
Pop-Location

# Frontend, Next.js build & Terraform checks
npm --prefix frontend run typecheck
npm --prefix frontend --workspace=@khata/web run build
npm --prefix frontend audit --workspace=@khata/web --omit=dev --audit-level=critical
terraform "-chdir=infra/terraform" fmt -check -recursive
terraform "-chdir=infra/terraform" validate
```
