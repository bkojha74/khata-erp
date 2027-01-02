# Security Policy

## Supported Versions

Security fixes and advisories apply to the current active release line of **Khata ERP**:

| Version | Status | Notes |
| :--- | :--- | :--- |
| `v1.1.x` (and upcoming `v1.2.x`) | Supported | Active branch and latest Docker Hub release tags |
| `v1.0.x` | Unsupported | Superseded by `v1.1.0`+ |
| `< v1.0.0` | Unsupported | Pre-release / development milestones |

---

## Reporting a Vulnerability

Please **do not** open public GitHub Issues for suspected security vulnerabilities, credential exposure, payment bypasses, or cross-tenant/cross-branch data access bugs.

- **How to report:** Use GitHub **Security Advisories** (**Security → Advisories → Report a vulnerability**) on `bkojha74/khata-erp` (or contact the repository owner privately if private advisory reporting is unavailable).
- **What to include:** Affected service or file path, reproduction steps or proof-of-concept request, potential impact, and any suggested mitigation.
- **Response targets:**
  - Initial acknowledgement within **48 hours**
  - Triage and severity assessment within **5 business days**
  - Coordinated remediation & advisory notice once a fix is verified and released

---

## Defense-in-Depth Architecture

1. **Identity, Authentication & Session Revocation (`pkg/auth`, `iam-service`, `gateway-bff`)**
   - Passwords hashed with **Argon2id** (capped at 256 bytes to bound verification CPU cost), with legacy **PBKDF2-SHA256** verification compatibility.
   - Compact HMAC-SHA256 JWT access tokens (`15m` staff TTL; `24h` marketplace customer TTL) validated strictly for `alg == "HS256"` and `typ == "JWT"`.
   - Rotating opaque refresh tokens with atomic single-use marking (`MarkRefreshUsed` checking `revoked_at: nil`) and automatic full token-family revocation on reuse detection.
   - Explicit session termination via `POST /api/v1/auth/logout` (incrementing `token_version` + revoking refresh family) and `POST /api/v1/iam/users/{userID}/revoke`.
   - TOTP MFA (`RFC 6238`) with staged pending secret enrollment (`MFAPendingSecretEnc` preserved separately from active `MFASecretEnc` until verified) and `last_totp_step` replay prevention; `SUPPORT_IMPERSONATOR` sessions are blocked from modifying MFA.
   - Account lockout after 5 consecutive authentication/MFA failures (`15m` lockout, backed by Redis via `cache.Store` when configured).
   - Distributed session revocation and tenant suspension/archival stored in Redis (`CacheRevocationChecker`) with fail-closed startup in `ENV=production` / `ENV=prod` when `REDIS_ADDR` fails ping (or is omitted in non-local/MongoDB-backed deployments) or when `LoadRuntimeSecrets()` keys (`JWT_SECRET`, `INTERNAL_AUTH_SECRET`, `HMAC_BLIND_INDEX_KEY`) are missing, short (`< 32` chars), or dev fallbacks.

2. **Multi-Tenant, Branch & Marketplace Isolation (`pkg/tenant`, `gateway-bff`, domain services)**
   - Every internal microservice call carries HMAC-SHA256 signed `SecurityContext` headers (`VerifySignedSecurityHeaders`, ±30s skew window) and enforces `tenant_id` (and `HasBranchAccess`) server-side.
   - Strict token scope separation: `PENDING_SETUP` (`"setup"`) tokens are rejected everywhere except `/api/v1/auth/setup-workspace` (and marked single-use upon completion); `CUSTOMER` (`"marketplace"`) tokens are rejected on all ERP staff/admin/media-upload routes and validated with `RevocationChecker` on marketplace routes.
   - Tenant suspensions and archives (`SUSPENDED` / `ARCHIVED`) are persisted without a 24h cache expiration in Redis.
   - Break-glass support impersonation (`AssumeSupportSession`) strips `PlatformRole` to `"NONE"`, enforces single-use `SupportConsent`, caps TTL at `60` minutes, and fails closed if audit logging fails.
   - Public `/api/v1/tenants/resolve` returns only non-sensitive branding/discovery metadata (omitting GSTINs, billing plan internals, and tenant settings); non-admin `/api/v1/tenant/branding` and `/api/v1/tenant/branches` omit GSTINs, billing plans, and branch manager email/IDs.

3. **Data Encryption, Redaction & Safe Exports (`pkg/auth`, `audit-service`, `reporting-service`)**
   - Configurable application-layer field encryption (`AES-256-GCM` default, `CHACHA20-POLY1305`, or `XCHACHA20-POLY1305`) via `auth.DataCipher` alongside `HMAC_BLIND_INDEX_KEY` blind-index search tokens.
   - Hash-chained immutable `audit_logs` where `RecordEvent` enforces caller `tenant_id` and unconditionally chains from the authoritative `LastHash`; PII fields (`customer_phone`, `customer_email`, `delivery_address`, `customer_gstin`, `gstin`, `password`, `otp`, `secret`) are redacted from audit payloads and GCS WORM archives.
   - Raw OTP digits are redacted (`[REDACTED OTP MESSAGE]`) before persisting `NotificationReceipt` records in `audit-service`, and `dev_otp` responses are suppressed outside explicit local/dev environments.
   - CSV and XLSX exports sanitize string cells (`csvSafe`) against spreadsheet formula injection (`=`, `+`, `-`, `@`, control/whitespace prefixes), and `statement.pdf` enforces `Content-Disposition: attachment`.

4. **Payment, OTP, Media & Edge Controls (`pkg/payment`, `pkg/httpx`, `gateway-bff`, `frontend`)**
   - Marketplace `PAY_ONLINE` orders always initialize as `PENDING_ONLINE` (ignoring client-supplied payment statuses) with server-recomputed line totals; order reads and payment updates enforce customer ownership (`ord.CustomerUserID == sc.ActorID`) and prevent tampering/regressions after `PAID_ONLINE`.
   - Payment gateway verification and webhooks (`Razorpay`, `Cashfree`) require matching `ord.GatewayOrderID`, verify captured payment amounts/currency (`INR`) against `ord.EstimatedTotal`, accept only `"captured"` Razorpay payments on fallback verification, and deduplicate webhooks atomically via `IncrWithTTL`.
   - `return_url` parameters on payment flows reject protocol-relative (`//`, `/\`) and unallowlisted external origins; item `ImageURL` inputs validate safe schemes (`https://`, `/...`, `data:image/*`) and block loopback/private/link-local hosts.
   - Marketplace phone OTP checks use atomic attempt counters preserving original expiry, normalized digit keys, 15s resend cooldowns, and hourly caps per user-phone, destination phone, and customer account.
   - Next.js Web UI (`next.config.mjs`) applies `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `X-Permitted-Cross-Domain-Policies: none`, `Referrer-Policy`, `Permissions-Policy`, `Strict-Transport-Security` (production), scoped `connect-src` CSP, `sanitizeMediaUrl()` checks on rendered media, fail-closed `[]` default UI permissions, and Web Crypto (`crypto.getRandomValues`) idempotency/traceparent generation.

5. **Infrastructure & CI/CD Hardening (`infra/`, `.github/`)**
   - GitHub Actions workflows run with least-privilege `permissions: contents: read`, automated Go checks (`gofmt`, `go vet`, `golangci-lint`, `govulncheck`, `go test -race`), Web production `npm audit --omit=dev --audit-level=critical`, JS unit tests, `next build`, Terraform fmt/validate, and Trivy IaC scanning.
   - `.github/dependabot.yml` schedules weekly dependency update checks for Go modules, npm packages, Dockerfiles, and GitHub Actions.
   - Production VM deployment (`release-cicd.yml`) requires explicit non-wildcard `ALLOWED_ORIGINS`, gates SSH deploy behind `vars.ENABLE_VM_DEPLOY == 'true'`, and runs containers in `docker-compose.deploy.yml` with `cap_drop: [ALL]`, `security_opt: [no-new-privileges:true]`, and `read_only: true` root filesystems across Go microservices.
   - Terraform Cloud Run provisions a dedicated least-privilege `khata-web-frontend` Service Account with no Secret Manager, KMS, Pub/Sub, or Storage IAM access.

---

## Remaining Architectural & Operational Recommendations

Operators and contributors planning future security milestones (`v1.2.0`+) should prioritize these items requiring architectural or native-build changes:

1. **Web Token Storage (`HttpOnly` Cookies):** Move web `access_token` / `refresh_token` storage out of `localStorage` / `sessionStorage` (`AuthContext.tsx`) into `HttpOnly; Secure; SameSite=Lax` cookies managed by `gateway-bff`.
2. **Mobile Native Encryption & Biometric Lock (`@khata/mobile`):** Integrate `expo-secure-store` (for tokens and local encryption keys), SQLite payload encryption for offline customer PII, and `expo-local-authentication` app lock on resume (paired with `https://`-only builds).
3. **Production Nonce-Based CSP:** Migrate `frontend/apps/web/next.config.mjs` away from `'unsafe-inline'` in `script-src` using per-request Next.js middleware nonces.
4. **Full Database-Level Pagination & Branch Enforcement Audit:** Push cursor pagination directly into MongoDB queries (`FindOptions.SetLimit`) across list endpoints and enforce uniform `HasBranchAccess` checks across secondary supplier/ledger/report helpers.
5. **Production Infrastructure Toggles (`infra/`):** Add a TLS reverse proxy (Caddy/Nginx/Cloud LB) and Redis `--requirepass` / TLS on single-VM Docker deployments, enable `enable_cloud_armor = true` / `require_admin_mfa = true` / `enable_worm_lock = true` / GCS remote state in production Terraform `tfvars`, and further split `erp_runtime` into per-service Cloud Run service accounts.
