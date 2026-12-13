# Khata-ERP SaaS Monorepo

Multi-tenant, white-label Khatabook + Inventory + Daily Sales + Daily Profit ERP built with **Go Microservices**, **MongoDB Atlas**, **Google Cloud Platform (GCP)**, **Next.js (Web)**, and **React Native (Android + iOS)**.

## Structure
- `backend/pkg` — Shared Go platform foundations (`tenant`, `auth`, `db`, `gst`, `idempotency`, `audit`, `outbox`, `telemetry`, `ulid`)
- `backend/services` — 8 Hexagonal Go microservices (`gateway-bff`, `tenant-service`, `iam-service`, `inventory-service`, `sales-service`, `khatabook-service`, `reporting-service`, `audit-service`)
- `frontend/packages` — Shared TypeScript packages (`@khata/shared-types`, `@khata/theme-tokens`, `@khata/api-client`)
- `frontend/apps/web` — Next.js ERP & Platform Console
- `frontend/apps/mobile` — React Native (Expo) Android/iOS Offline-First App
- `infra/` — Local Docker Compose stack (MongoDB Replica Set + Pub/Sub Emulator + OTel) & GCP Terraform

## Quick Verification
```bash
cd backend
go test ./pkg/... ./services/tenant-service/... ./services/inventory-service/... ./services/khatabook-service/... ./services/sales-service/... ./services/reporting-service/...
```
isir