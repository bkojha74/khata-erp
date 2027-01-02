# GCP Compute Engine VM Deployment Guide (`docker-compose.deploy.yml` + Release CI/CD)

This runbook captures the exact end-to-end steps used to deploy **Khata ERP** onto a Google Cloud Platform (GCP) Compute Engine VM (`v1.0.0` -> `v1.0.2`) using [release-cicd.yml](../.github/workflows/release-cicd.yml) and [docker-compose.deploy.yml](../infra/docker-compose.deploy.yml).

*(For serverless Cloud Run + Memorystore Redis + Terraform deployment instead of a single VM, see [gcp_staging_setup_guide.md](./gcp_staging_setup_guide.md).)*

---

## 1. Create the GCP Compute Engine VM
1. Open **Google Cloud Console** -> select your project (e.g., `khata-erp-staging-bipin`).
2. Search **`VM instances`** -> **Compute Engine -> VM instances -> Create instance**:
   * **Name:** `khata-erp-vm`
   * **Region / Zone:** `asia-south1 (Mumbai)` / `asia-south1-a` *(or closest region)*
   * **Machine configuration:** **General-purpose -> `E2` -> `e2-medium` (`2 vCPU, 4 GB memory`)**
     *(Required headroom for 10 containers: Redis + 8 Go microservices + Next.js web).*
   * **OS and storage -> Change:**
     * **OS:** `Ubuntu` -> **`Ubuntu 24.04 LTS Minimal`**
     * **Size:** **`30 GB`** balanced persistent disk *(10 GB default fills up quickly once 9 Docker images + Redis are pulled)*.
   * **Networking -> Firewalls:** Check **Allow HTTP traffic** and **Allow HTTPS traffic**.
3. Click **Create** and note the VM's **External IP** (e.g., `35.200.243.177`).

---

## 2. Configure VPC Firewall Rules (`8080`, `3000`, `22`)
1. In GCP Console search **`Firewall`** -> open **VPC network / Network Security -> Firewall -> Create firewall rule**:
   * **Name:** `allow-khata-erp-web-api`
   * **Network:** `default`
   * **Direction of traffic:** `Ingress`
   * **Action on match:** `Allow`
   * **Targets:** `All instances in the network`
   * **Source IPv4 ranges:** `0.0.0.0/0` *(or restrict to trusted IPs/GitHub runner for tighter prod security)*
   * **Protocols and ports:** **Specified protocols and ports** -> check **TCP** -> **`8080, 3000`**
2. Confirm `default-allow-ssh` (`tcp:22`, `0.0.0.0/0`) is present in the firewall table.

---

## 3. Install Docker & Docker Compose on the VM
1. On **Compute Engine -> VM instances**, click **SSH** on the `khata-erp-vm` row.
2. Note your Linux SSH username shown at the shell prompt (e.g., `bkobaby2004`).
3. Install Docker Engine & Compose plugin:
   ```bash
   sudo apt-get update && sudo apt-get install -y curl
   curl -fsSL https://get.docker.com | sudo sh
   sudo usermod -aG docker $USER
   ```
4. Verify Docker Compose is available:
   ```bash
   docker compose version
   ```

---

## 4. Create a Dedicated Passphrase-Less Deploy SSH Key
GitHub Actions (`appleboy/scp-action` / `ssh-action`) needs a **passphrase-less** private key matching the **same Linux username** that has `docker` group permissions on the VM:

1. Run in **Windows PowerShell**:
   ```powershell
   ssh-keygen -t ed25519 -C "<VM_SSH_USERNAME>" -f "$env:USERPROFILE\.ssh\khata_gcp_deploy" -N '""'
   ```
2. View the public key:
   ```powershell
   Get-Content "$env:USERPROFILE\.ssh\khata_gcp_deploy.pub"
   ```
   Paste it into **GCP Console -> Compute Engine -> Settings -> Metadata -> SSH Keys -> Edit -> + Add item -> Save**.
3. Test SSH + Docker access from Windows PowerShell before running CI:
   ```powershell
   ssh -i "$env:USERPROFILE\.ssh\khata_gcp_deploy" <VM_SSH_USERNAME>@<VM_EXTERNAL_IP> "docker ps"
   ```
4. Copy the private key for GitHub Secrets:
   ```powershell
   Get-Content "$env:USERPROFILE\.ssh\khata_gcp_deploy" -Raw
   ```

---

## 5. Whitelist VM IP in MongoDB Atlas
1. Open **MongoDB Atlas -> Security -> Network Access**.
2. Click **Add IP Address** and add `<VM_EXTERNAL_IP>/32`.
3. Copy your `mongodb+srv://...` connection URI from **Database -> Connect -> Drivers**.

---

## 6. Configure GitHub Repository Secrets & Variables
Open **GitHub Repo -> `Settings` -> `Secrets and variables` -> `Actions`**.

### Generate 3 Strong App Secrets (Windows PowerShell)
Run this 3 times to generate three distinct 64-character hex secrets:
```powershell
-join ((1..32) | ForEach-Object { '{0:x2}' -f (Get-Random -Maximum 256) })
```

### Secrets Tab (`Repository secrets`)
| Secret | Value |
| :--- | :--- |
| `DOCKERHUB_USERNAME` | Docker Hub username |
| `DOCKERHUB_TOKEN` | Docker Hub access token |
| `DEPLOY_HOST` | VM External IP (e.g., `35.200.243.177`) |
| `DEPLOY_USER` | VM Linux SSH user in the `docker` group (e.g., `bkobaby2004`) |
| `DEPLOY_SSH_KEY` | Full private key from `khata_gcp_deploy` (`-----BEGIN OPENSSH PRIVATE KEY----- ...`) |
| `DEPLOY_JWT_SECRET` | Unique random secret (**32+ characters** required in `ENV=production`) |
| `DEPLOY_INTERNAL_AUTH_SECRET` | Unique random secret (**32+ characters** required in `ENV=production`) |
| `DEPLOY_HMAC_BLIND_INDEX_KEY` | Unique random secret (**32+ characters** required in `ENV=production`) |
| `DEPLOY_MONGODB_URI` | Cloud MongoDB Atlas URI (`mongodb+srv://...`) |

### Variables Tab (`Repository variables`)
| Variable | Value | Why It Matters |
| :--- | :--- | :--- |
| `ENABLE_VM_DEPLOY` | `true` | Opt-in switch for `deploy-production` & `release-e2e-verification` on `v*.*.*` tags (leave unset or `false` when the VM is paused/deleted so Docker Hub releases still pass) |
| `DEPLOY_GATEWAY_URL` | `http://<VM_EXTERNAL_IP>:8080` | Baked into `khata-erp-web` at build time + CSP `connect-src`/`img-src` + E2E smoke test target |
| `ALLOWED_ORIGINS` | `http://<VM_EXTERNAL_IP>:3000` | Required by `gateway-bff` CORS in `ENV=production` (`*` is rejected in production) |

> **Important:** Always set `DEPLOY_GATEWAY_URL` **before** running the release build (or click **Re-run all jobs** after changing it) so `build-and-push-release-web` bakes the exact URL into Next.js and its Content-Security-Policy header.

---

## 7. Trigger a Release Deployment
Tag `origin/main` with a semantic version tag (`v*.*.*`):
```powershell
git fetch origin main
git tag -a v1.0.2 origin/main -m "Release v1.0.2"
git push origin v1.0.2
```

GitHub Actions ([release-cicd.yml](../.github/workflows/release-cicd.yml)) automatically runs:
1. Quality & security gates (Go `gofmt`, `go vet`, `golangci-lint`, `govulncheck`, `go test -race`, frontend `typecheck`, `npm audit`, JS unit tests, `next build`, Terraform validate & Trivy)
2. Builds and pushes **9** Docker images (`8` Go services + `web`)
3. Copies `infra/docker-compose.deploy.yml` and `scripts/e2e_smoke.sh` to `~/khata-erp` on the VM and runs `docker compose up -d` *(runs when `ENABLE_VM_DEPLOY` is `true`)*
4. Runs `scripts/e2e_smoke.sh` against `http://<VM_EXTERNAL_IP>:8080` *(runs when `ENABLE_VM_DEPLOY` is `true`)*

Once green:
* **Web UI:** `http://<VM_EXTERNAL_IP>:3000/login` *(use **Onboard Business** if connecting to a fresh cloud MongoDB Atlas database)*
* **Gateway Health:** `http://<VM_EXTERNAL_IP>:8080/healthz`

---

## 8. Troubleshooting Notes from Live Setup
* **Containers restarting with exit code `1` (`security configuration error`):** Check `docker logs infra-gateway-bff-1 --tail 20` and `docker logs infra-tenant-service-1 --tail 20`. In `ENV=production`, `auth.LoadRuntimeSecrets()` fails fast if `JWT_SECRET`, `INTERNAL_AUTH_SECRET`, or `HMAC_BLIND_INDEX_KEY` is missing or `< 32` characters.
* **Browser shows `Failed to fetch` on `/login`:** Verify `http://<VM_EXTERNAL_IP>:8080/healthz` returns `200`, check `Access-Control-Allow-Origin` matches `ALLOWED_ORIGINS`, and verify the `Content-Security-Policy` header includes `http://<VM_EXTERNAL_IP>:8080` in `connect-src` (fixed in [next.config.mjs](../frontend/apps/web/next.config.mjs) and [gatewayUrl.ts](../frontend/apps/web/src/lib/gatewayUrl.ts)).

---

## 9. Pausing or Completely Shutting Down GCP Resources

### Temporary Pause (Stop VM — Keeps Disk & Containers)
* **Compute Engine -> VM instances -> `⋮` on `khata-erp-vm` -> Stop**.
* Set GitHub Repository Variable `ENABLE_VM_DEPLOY` to `false` (or remove it) while paused if you want `v*.*.*` release tags to build & push Docker images without failing on SSH.
* Stops hourly compute charges (`e2-medium` vCPU/RAM); only the `30 GB` disk (`~$3.60/mo`) remains billed.
* When started again later, check if GCP assigned a new External IP; if so, update Atlas Network Access, GitHub `DEPLOY_HOST`/`DEPLOY_GATEWAY_URL`/`ALLOWED_ORIGINS`, set `ENABLE_VM_DEPLOY=true`, and re-run release jobs.

### Complete Shutdown ($0/month — Delete Everything)
1. Set GitHub Repository Variable `ENABLE_VM_DEPLOY` to `false` (or delete it).
2. **Compute Engine -> VM instances -> `⋮` on `khata-erp-vm` -> Delete**.
3. **Compute Engine -> Storage -> Disks** -> verify the `khata-erp-vm` disk was deleted (delete manually if orphaned).
4. **VPC network -> IP addresses** -> verify no static external IPs remain reserved (`unattached` static IPs incur charges).
5. **VPC network -> Firewall** *(optional)* -> delete `allow-khata-erp-web-api` if desired (firewall rules themselves are free).
6. **Billing -> Overview / Cost breakdown** -> confirm zero active Compute Engine, Cloud Run, Redis, or Load Balancer charges remain.
