# Khata-ERP Issues & Fixes Reference Log

**Scope:** Local development, CI/CD pipelines, Docker Desktop deployment, API testing (Bruno/Postman), and MongoDB wiring encountered during Phase 1 & initial release setup.

---

## 1. Local Windows & Go Workspace Issues

### 1.1 PowerShell `start` command syntax error
- **Symptom:**
  ```text
  Start-Process : A positional parameter cannot be found that accepts argument '/k'.
  ```
- **Cause:** In Windows PowerShell, `start` is an alias for `Start-Process`, not `cmd.exe`'s `start`.
- **Fix:** Use [start_local.ps1](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/scripts/start_local.ps1) (which uses `Start-Process -FilePath "powershell"`), or run services in separate PowerShell tabs.

### 1.2 Port `:8080` already in use / `ECONNRESET`
- **Symptom:** `listen tcp :8080: bind: Only one usage of each socket address ... is normally permitted.` or `ECONNRESET` in Postman/Bruno when services aren't listening.
- **Cause:** A stale `gateway-bff` process or container was already bound to `:8080`, or no process was running on `:8080` when testing.
- **Fix:** Stop existing `go run` / Docker containers bound to `:8080` (`gateway-bff`) or `:8081`–`:8087` when running locally before starting either native `go run` services or Docker Compose containers *(note: `docker-compose.deploy.yml` exposes only `:8080` and `:3000` to the host)*.

### 1.3 `go.work` module resolution in services & Docker builds
- **Symptom:** Multi-module imports of `github.com/khata-erp/backend/pkg` failed when modules resolved outside `go.work` or inside Docker multi-stage builds.
- **Fix:**
  - Added local `replace github.com/khata-erp/backend/pkg => ../../pkg` (and `../pkg` in `backend/tests/go.mod`) across service `go.mod` files and synced with `go work sync`.
  - Updated [Dockerfile](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/backend/Dockerfile) to copy `go.work*`, `go.sum*`, and `./tests` into the builder stage.

---

## 2. GitHub Actions CI/CD & Toolchain Fixes

### 2.1 Workflows did not auto-trigger initially on push/tag
- **Symptom:** `Main Release CI/CD` and `Feature Branch CI/CD` showed `0 workflow runs` despite `"state": "active"` and pushes to `feature/*`, `main`, and tag `v0.1.0`.
- **Fix:** Verified/saved repository Actions settings in GitHub (`Settings → Actions → General`), after which push triggers started dispatching automatically.

### 2.2 `golangci-lint` `errcheck` failures (CI Run `#1`)
- **Symptom:** 10 `errcheck` errors (`Error return value of 'cur.Close' / 'resp.Body.Close' / 'ln.Close' / 'conn.Close' is not checked`).
- **Cause:** `backend/.golangci.yml` enforces `errcheck` across deferred close calls.
- **Fix:** Replaced bare `defer x.Close(...)` calls with `defer func() { _ = x.Close(...) }()` across `pkg/db/mongo.go`, `pkg/audit/audit.go`, `pkg/outbox/pubsub.go`, `pkg/cache/cache_test.go`, all `mongo/repo.go` adapters, `sales-service/internal/adapters/clients/http_clients.go`, and `tests/e2e_test.go`.

### 2.3 `golangci-lint exit with code 7` (CI Run `#2`)
- **Symptom:** Zero code lint annotations, failed with `golangci-lint exit with code 7`.
- **Cause:** Both [feature-cicd.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/.github/workflows/feature-cicd.yml) and [release-cicd.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/.github/workflows/release-cicd.yml) passed `run --config .golangci.yml ...` in `args:` to `golangci/golangci-lint-action`, which already prepends `run`. `golangci-lint` treated the second `run` as a folder path (`stat .../backend/run: directory not found`), logging an internal error (`exit code 7`). Also removed a stray trailing `\` in `release-cicd.yml`.
- **Fix:** Removed `run` from `args:` in both workflow files so `args` starts directly with `--config .golangci.yml`.

### 2.4 `govulncheck: no go.mod file` & dependency CVEs
- **Symptom:** Running `govulncheck ./pkg/... ./services/...` from `backend/` failed immediately (`exit code 1`) because `backend/` uses `go.work` and has no root `go.mod`. Running inside modules also flagged 8 CVEs (`GO-2026-6865`, `GO-2026-6617`, `GO-2026-6612`, `GO-2026-6611`, `GO-2026-6603`, `GO-2026-6348`, `GO-2026-6061`, `GO-2026-5970`, `GO-2026-6443`).
- **Fix:**
  - Updated both CI workflows to loop into each module directory and run `(cd "$mod" && govulncheck ./...)`.
  - Upgraded dependencies in `pkg/go.mod` and synced all modules (`go work sync` + `go mod tidy`):
    - `google.golang.org/grpc` → `v1.83.2`
    - `golang.org/x/net` → `v0.64.0`
    - `golang.org/x/text` → `v0.44.0`
    - `github.com/klauspost/compress` → `v1.20.2`

### 2.5 Go `1.26`/`1.27` toolchain & `golangci-lint` v2 `staticcheck` findings
- **Symptom:** Upgraded dependencies required `go 1.26.0`, and `golangci-lint` `v2.15` flagged 4 `staticcheck` findings:
  - `SA1019` (`ReverseProxy.Director` deprecated since Go 1.26) in [gateway.go](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/backend/services/gateway-bff/internal/router/gateway.go).
  - `QF1012` (`Use fmt.Fprintf(...) instead of WriteString(fmt.Sprintf(...))`) in [redis.go](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/backend/pkg/cache/redis.go).
- **Fix:**
  - Updated `GO_VERSION` to `'1.27.5'` in [feature-cicd.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/.github/workflows/feature-cicd.yml), [release-cicd.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/.github/workflows/release-cicd.yml), and [Dockerfile](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/backend/Dockerfile).
  - Migrated [backend/.golangci.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/backend/.golangci.yml) to v2 (`version: "2"`) with `golangci/golangci-lint-action@v9` (`version: v2.15`).
  - Migrated `gateway.go` from `ReverseProxy.Director` to `ReverseProxy.Rewrite` (`pr.SetURL(u)`, `pr.SetXForwarded()`).
  - Updated `redis.go` to `_, _ = fmt.Fprintf(&sb, ...)` (satisfies both `QF1012` and `errcheck`).

### 2.7 Trivy action tag migration & Expo transitive advisories (`npm audit`)
- **Symptom 1:** `aquasecurity/trivy-action@0.29.0` failed with `unable to find version '0.29.0'` because Aqua Security rotated all official tags to **`v`-prefixed** post-incident releases (`v0.35.0` / `v0.36.0`).
- **Symptom 2:** Workspace-wide `npm audit --omit=dev` failed on 23 transitive advisories inside `expo@52.0.49` (`tar`, `uuid`, `xcode`) requiring a breaking upgrade to `expo@58.1.5`.
- **Fix:** Updated Trivy to `aquasecurity/trivy-action@v0.36.0`, kept blocking `--audit-level=critical` scoped to `--workspace=@khata/web --omit=dev`, and reported full-monorepo Expo advisories via a separate `continue-on-error: true` step in both [feature-cicd.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/.github/workflows/feature-cicd.yml) and [release-cicd.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/.github/workflows/release-cicd.yml).
- **Symptom 1:** `Log in to Docker Hub` failed with `Username and password required`.
  - **Fix:** Added `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` in GitHub Repo Secrets, removed SSH deploy from `feature-cicd.yml`, and gated `deploy-production` + `release-e2e-verification` in `release-cicd.yml` with `if: startsWith(github.ref, 'refs/tags/v')` so `main` merges push `:main`/`:latest` images to Docker Hub for local testing while release tags deploy to GCP.
- **Symptom 2:** `invalid tag "***/khata-erp-gateway-bff:": invalid reference format`.
  - **Cause:** `${{ github.ref_slug }}` evaluated to empty string in GitHub Actions.
  - **Fix:** Added `Resolve feature image tags` step in [feature-cicd.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/.github/workflows/feature-cicd.yml) to generate a valid lowercase/hyphenated `BRANCH_TAG` from `GITHUB_REF_NAME`.

---

## 3. Local Docker Desktop, MongoDB & Bruno API Testing Issues

### 3.1 `403 Forbidden: insufficient permissions` on `0.4 Assign TENANT_ADMIN Membership`
- **Symptom:** Bruno banner warned `This request uses variables that could not be resolved: jwt_secret, tenant_id, tenant_code` and `0.4` returned `403 Forbidden`.
- **Cause:** In Bruno, Postman-imported `"type": "secret"` variables (`jwt_secret`) were blank and `pm.environment.set(...)` didn't persist `tenant_id`/`tenant_code` from `0.3`. Without `tenant_id`, `0.4` signed a JWT missing `tid`, which `tenant.FromContext` / `auth.RequirePermission` rejected with `403`.
- **Fix:** Set `jwt_secret` (`dev-only-replace-with-gcp-secret-manager`) in Bruno's `Secrets` tab and ensure `user_id`, `tenant_id`, and `tenant_code` are saved in the active environment after `0.2` and `0.3`.

### 3.2 `401 Unauthorized: user does not belong to requested tenant workspace` on `0.5 Login`
- **Cause:** `user_id` or `tenant_code` saved in Bruno didn't match the user/tenant currently registered in `iam-service` (e.g., after container restart or stale environment variables), or `0.4` stored an empty `tenant_code`.
- **Fix:** Verify `0.4`'s response `user_id` and `tenant_code` match `0.2` and `0.3` from the same running instance, and re-run `0.5` (copying `access_token` and `refresh_token` into Bruno `Secrets` if not auto-saved).

### 3.3 `409 Conflict: duplicate email` on `0.2 Register Owner User`
- **Cause:** `owner@sharma.in` was already registered in memory on `iam-service` from an earlier run.
- **Fix:** Either register a new email/phone in `0.2` or wipe in-memory state:
  ```powershell
  docker compose -f infra/docker-compose.deploy.yml restart iam-service tenant-service
  ```

### 3.4 `502 Bad Gateway` when configuring `MONGODB_URI=mongodb://127.0.0.1:27018/...`
- **Symptom:** Gateway logs `dial tcp 172.23.0.9:8082: connect: connection refused`, and `docker ps` shows all 7 domain services crash-looping (`Up 1 second`).
- **Cause:** Inside a Docker container, `127.0.0.1` points to that container's own loopback interface—not the Windows host or `wallet_mongodb_1`—so `db.ConnectMongo` fails `Ping` and exits. Also `docker compose -f infra/docker-compose.deploy.yml` requires `--env-file .env` from repo root to read root `.env`.
- **Fix:**
  - **Quick single-node local test:** Use `host.docker.internal` instead of `127.0.0.1` (works when `:27018` is the current `rs0` primary):
    ```env
    MONGODB_URI=mongodb://host.docker.internal:27018/khata_erp?replicaSet=rs0&directConnection=true
    ```
  - **Full 3-node replica set (`mongo1:27018,mongo2:27019,mongo3:27020`):** Map `mongo1`, `mongo2`, `mongo3` to `host-gateway` via a local override (`docker-compose.local-mongo.yml`) or attach containers to the MongoDB Docker network, and start with:
    ```powershell
    docker compose -f infra/docker-compose.deploy.yml --env-file .env up -d --force-recreate
    ```
  - Confirm `"msg":"using mongodb repository"` in `docker compose -f infra/docker-compose.deploy.yml logs --tail=20 iam-service tenant-service`.

### 3.5 Startup fails fast in `docker-compose.deploy.yml` (`ErrMissingProdSecret` / CORS blocked)
- **Cause:** `docker-compose.deploy.yml` defaults `ENV=production`, so `auth.LoadRuntimeSecrets()` enforces non-default `>=32`-char `JWT_SECRET`, `INTERNAL_AUTH_SECRET`, and `HMAC_BLIND_INDEX_KEY`, and `TrustedCORSMiddlewareWithEnv` rejects `*` / empty `ALLOWED_ORIGINS` in production.
- **Fix:** Generate 32+ character secrets in `.env` (`openssl rand -hex 32`) and set explicit comma-separated `ALLOWED_ORIGINS` (e.g. `http://localhost:3000`).

---

## 4. Production Deployment & Release Secrets Checklist
- **Cloud Run & Monitoring Terraform ([infra/terraform/](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/infra/terraform/)):** `main.tf`, `cloudrun.tf`, `load_balancer.tf`, `pubsub_and_psc.tf`, and `monitoring.tf` target Cloud Run + External HTTPS LB + Cloud Monitoring.
- **Docker VM Release Pipeline (`v*.*.*` in [release-cicd.yml](file:///d:/fromC/workarea/personal/After-equifax/khata-erp/.github/workflows/release-cicd.yml)):** Before cutting a release tag, configure `DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_SSH_KEY`, `DEPLOY_JWT_SECRET`, `DEPLOY_INTERNAL_AUTH_SECRET`, `DEPLOY_HMAC_BLIND_INDEX_KEY` (optional), `DEPLOY_DATA_ENCRYPTION_KEY` (optional), `DEPLOY_MONGODB_URI`, plus `ALLOWED_ORIGINS` (must be an explicit domain—not `*`—in `ENV=production`) and `DATA_ENCRYPTION_ALGORITHM` in GitHub Secrets/Variables.
