# GCP Staging Project, Billing & Deployment Guide (`khata-erp-staging`)

This guide walks through creating the **`khata-erp-staging`** Google Cloud Platform project, linking a Cloud Billing account, setting budget alerts, and deploying the Khata ERP Terraform stack (`infra/terraform/`).

---

## 1. Prerequisites

1. A Google account (`@gmail.com` or Google Workspace).
2. Payment method for Google Cloud Billing (INR/USD credit/debit card; new Google Cloud accounts typically qualify for **\$300 / 90-day Free Trial** credits).
3. Local tools installed:
   - `gcloud` CLI (Google Cloud SDK)
   - `terraform` (`>= 1.7.0`)
4. A **MongoDB Atlas** cluster (created in Mumbai `asia-south1` for low latency) with a database user and connection string (`mongodb+srv://...`).
5. Built Docker images pushed by GitHub Actions (`.github/workflows/feature-cicd.yml` or `.github/workflows/release-cicd.yml`) to `docker.io/<your-dockerhub-username>`.

> **Important Note on GCP Project IDs:**
> Google Cloud **Project Names** (display name: `khata-erp-staging`) do not have to be unique, but **Project IDs** (`khata-erp-staging`) must be **globally unique across all of Google Cloud**. If `khata-erp-staging` is already taken globally, use e.g. `khata-erp-staging-01` or `khata-erp-staging-<your-initials>` as the Project ID and keep `khata-erp-staging` as the display name.

---

## 2. Create the Project & Attach Billing (Option A: GCP Console Web UI)

### Step A: Create or Verify Your Billing Account
1. Open [Google Cloud Console — Billing](https://console.cloud.google.com/billing).
2. If you do not yet have an active Billing Account:
   - Click **Create Account** (or **Activate Free Trial** if shown at the top banner).
   - Select **Country** (e.g., `India`) and **Currency**.
   - Complete **Business / Individual Tax Profile** and add a card for verification (no automatic charge during Free Trial unless you upgrade).
3. Once created, confirm your Billing Account status is **Active** and copy its **Billing Account ID** (format: `012345-6789AB-CDEF01`).

### Step B: Create Project `khata-erp-staging`
1. Open [Google Cloud Console — Create Project](https://console.cloud.google.com/projectcreate).
2. Fill in:
   - **Project name:** `khata-erp-staging`
   - **Project ID:** Click **Edit** and enter `khata-erp-staging` (if GCP says *"Project ID unavailable"*, append digits/initials, e.g., `khata-erp-staging-bko`).
   - **Organization / Location:** Leave as **No organization** (for personal accounts) or pick your Workspace organization.
3. Click **Create**. Wait ~10–15 seconds for project creation to complete.
4. Select `khata-erp-staging` from the top-left project switcher dropdown.

### Step C: Attach Billing to `khata-erp-staging`
1. Open **Navigation Menu (☰) → Billing** while `khata-erp-staging` is selected.
   - If a popup says **"This project has no billing account"**, click **Link a billing account**.
   - Alternatively, go to [Billing → Manage Billing Accounts](https://console.cloud.google.com/billing/projects), click the `⋮` action menu next to your billing account (or find `khata-erp-staging` under **Projects with no billing** → **Actions → Change billing**).
2. Select your active **Billing Account** and click **Set account**.
3. Verify on **Billing → Overview** that `khata-erp-staging` now appears under linked projects.

### Step D: Set a Monthly Budget & Alert (Recommended)
1. In **Billing → Budgets & alerts**, click **Create Budget**.
2. Scope it to Project `khata-erp-staging`, set a target cap (e.g., **₹2,000 / \$25** for staging tests), keep 50% / 90% / 100% email thresholds checked, and click **Finish**.

---

## 3. Create the Project & Attach Billing (Option B: `gcloud` CLI in PowerShell)

Run these commands directly in PowerShell:

```powershell
# 1. Authenticate both gcloud CLI and Terraform Application Default Credentials (ADC)
gcloud auth login
gcloud auth application-default login

# 2. List available billing accounts and copy the ACCOUNT_ID (e.g. 012345-6789AB-CDEF01)
gcloud billing accounts list

# 3. Create the project (use a unique suffix if khata-erp-staging is already taken globally)
$PROJECT_ID = "khata-erp-staging"
gcloud projects create $PROJECT_ID --name="khata-erp-staging"

# 4. Link your billing account to the new project
$BILLING_ACCOUNT_ID = "REPLACE_WITH_YOUR_BILLING_ACCOUNT_ID"
gcloud billing projects link $PROJECT_ID --billing-account=$BILLING_ACCOUNT_ID

# 5. Set default project and verify billing is enabled
gcloud config set project $PROJECT_ID
gcloud billing projects describe $PROJECT_ID
```

Expected output from `gcloud billing projects describe`:
```text
billingAccountName: billingAccounts/012345-6789AB-CDEF01
billingEnabled: true
name: projects/khata-erp-staging/billingInfo
projectId: khata-erp-staging
```

---

## 4. Enable Required GCP APIs

Before running Terraform, enable all APIs consumed by `infra/terraform/`:

```powershell
gcloud services enable `
  run.googleapis.com `
  compute.googleapis.com `
  vpcaccess.googleapis.com `
  redis.googleapis.com `
  pubsub.googleapis.com `
  cloudkms.googleapis.com `
  secretmanager.googleapis.com `
  storage.googleapis.com `
  cloudtrace.googleapis.com `
  monitoring.googleapis.com `
  artifactregistry.googleapis.com
```

---

## 5. Staging Safety Checklist Before `terraform apply`

1. **WORM Bucket Lock (`infra/terraform/main.tf` / `enable_worm_lock`):**
   - `google_storage_bucket.worm_audit_archive` sets `is_locked = var.enable_worm_lock` with a **7-year** (`220752000s`) retention policy.
   - `enable_worm_lock` defaults to `false` for safe staging teardown. Only set `-var='enable_worm_lock=true'` in production (once locked, GCP blocks deleting objects, the bucket, and the project for 7 years).
2. **Cloud Run Deletion Protection (`enable_deletion_protection`):**
   - Defaults to `false` across all 9 Cloud Run services so `terraform destroy` can cleanly tear down staging. Set `-var='enable_deletion_protection=true'` in production.
3. **Cloud Armor WAF Quota (`enable_cloud_armor`):**
   - Free Trial GCP projects often have `SECURITY_POLICY_CEVAL_RULES = 0`, which rejects Cloud Armor WAF/CEL rules during `apply`. `enable_cloud_armor` defaults to `false` for staging; set `-var='enable_cloud_armor=true'` once your production project has Cloud Armor quota enabled.
4. **Admin MFA Flag (`var.require_admin_mfa`):**
   - `iam-service` reads `REQUIRE_ADMIN_MFA = tostring(var.require_admin_mfa)` (`false` default for initial bootstrap; set `-var='require_admin_mfa=true'` for production after enrolling TOTP MFA via `/admin` → **Account TOTP 2FA Security**).
5. **Production CORS & Encryption Keys:**
   - `var.allowed_origins` defaults to `"*"`, which is **rejected** under `ENV=production` by `TrustedCORSMiddlewareWithEnv`. Always pass explicit comma-separated origins via `-var="allowed_origins=http://$EDGE_IP"` (or `https://your-domain`).
   - `HMAC_BLIND_INDEX_KEY` is **mandatory** in `ENV=production` (`>=32` chars). Optionally wire dedicated `DATA_ENCRYPTION_KEY`, `PUBSUB_VERIFICATION_TOKEN`, `LOG_LEVEL`, and `enable_monitoring_alerts = true` (`infra/terraform/monitoring.tf`) via `-var='data_encryption_key_secret=...'`, `-var='pubsub_verification_token_secret=...'`, `-var='enable_monitoring_alerts=true'`, and `-var='alert_notification_email=ops@...'`.
6. **MongoDB Atlas Cluster & Network Access:**
   - Confirm your Atlas cluster is **ACTIVE** (not paused) and temporarily allow `0.0.0.0/0` under **Security → Network Access** when `atlas_psc_service_attachment = ""` (Cloud Run routes outbound traffic via VPC `ALL_TRAFFIC` + Cloud NAT).
7. **Billing Verification Banner:**
   - If **Billing → Overview** shows *"To avoid losing access to Google Cloud services, an administrator must verify this account"*, click **Verify account** so Free Trial services are not suspended.

---

## 6. Mirror Images to Artifact Registry (Recommended)

Google Cloud Run pulls `docker.io/...` images through `mirror.gcr.io`, which can return `not found` if Docker Hub rate-limits shared mirror IPs. Mirroring your release tag into a regional **Artifact Registry** repository in `asia-south1` avoids external mirror failures and speeds up Cloud Run cold pulls:

1. **Check that CI/CD pushed your release tag to Docker Hub:**
   ```powershell
   (Invoke-RestMethod "https://hub.docker.com/v2/repositories/bkojha/khata-erp-web/tags?page_size=5").results | Select-Object name, last_updated
   ```
2. **Enable Artifact Registry and create a regional Docker repo (run once per project or after teardown):**
   ```powershell
   $PROJECT_ID = "khata-erp-staging-bipin" # replace with your Project ID
   $TAG = "main" # or an immutable build tag such as main-2bb005f
   $AR_REPO = "asia-south1-docker.pkg.dev/$PROJECT_ID/khata-erp"

   gcloud config set project $PROJECT_ID
   gcloud services enable artifactregistry.googleapis.com
   gcloud artifacts repositories create khata-erp --repository-format=docker --location=asia-south1
   gcloud auth configure-docker asia-south1-docker.pkg.dev --quiet

   # Mirror all 9 images from Docker Hub (requires Docker Desktop running locally)
   $services = @("web", "gateway-bff", "tenant-service", "iam-service", "inventory-service", "sales-service", "khatabook-service", "reporting-service", "audit-service")

   foreach ($svc in $services) {
     $src = "docker.io/bkojha/khata-erp-$($svc):$TAG"
     $dst = "$AR_REPO/khata-erp-$($svc):$TAG"
     docker pull $src ; if ($LASTEXITCODE -ne 0) { break }
     docker tag $src $dst ; if ($LASTEXITCODE -ne 0) { break }
     docker push $dst ; if ($LASTEXITCODE -ne 0) { break }
   }
   ```

---

## 7. Deploy & Verify Staging Stack

```powershell
# 1. Create the Global Anycast IP and Secret Manager secret definitions first
terraform "-chdir=infra/terraform" init
terraform "-chdir=infra/terraform" apply `
  "-var=project_id=$PROJECT_ID" `
  '-target=google_compute_global_address.erp_anycast_ip' `
  '-target=google_secret_manager_secret.runtime_secrets'

# 2. Populate all 5 Secret Manager secret versions (without trailing \r\n newlines)
function Set-KhataSecret($Name, $Value) {
  $tmp = [System.IO.Path]::GetTempFileName()
  [System.IO.File]::WriteAllText($tmp, $Value)
  gcloud secrets versions add $Name --data-file="$tmp"
  Remove-Item $tmp -Force
}

function New-HexSecret {
  $bytes = New-Object byte[] 32
  [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
  ($bytes | ForEach-Object { $_.ToString("x2") }) -join ""
}

$ATLAS_URI = (Select-String -Path .env -Pattern '^MONGODB_URI=').Line -replace '^MONGODB_URI=', ''
Set-KhataSecret "khata-jwt-signing-key" (New-HexSecret)
Set-KhataSecret "khata-internal-auth-secret" (New-HexSecret)
Set-KhataSecret "khata-hmac-blind-index-key" (New-HexSecret)
Set-KhataSecret "khata-mongodb-atlas-uri" $ATLAS_URI
Set-KhataSecret "khata-notification-provider-token" "placeholder-notification-token"

# 2b. Only if re-deploying to an existing project after an earlier `terraform destroy`:
# GCP Cloud KMS KeyRings cannot be deleted, and their key version enters KEY_DESTROY_SCHEDULED.
# Import the existing KeyRing/Key and create an enabled primary key version before running `apply`:
terraform "-chdir=infra/terraform" import `
  "-var=project_id=$PROJECT_ID" `
  google_kms_key_ring.erp_keyring `
  "projects/$PROJECT_ID/locations/asia-south1/keyRings/khata-erp-keyring"

terraform "-chdir=infra/terraform" import `
  "-var=project_id=$PROJECT_ID" `
  google_kms_crypto_key.cmek `
  "projects/$PROJECT_ID/locations/asia-south1/keyRings/khata-erp-keyring/cryptoKeys/khata-erp-cmek"

gcloud kms keys versions create `
  --location=asia-south1 `
  --keyring=khata-erp-keyring `
  --key=khata-erp-cmek `
  --primary

# 3. Preview and deploy Cloud Run services, Redis, VPC Connector, Cloud NAT, Pub/Sub & Global LB
$EDGE_IP = (gcloud compute addresses describe khata-erp-global-ip --global --format="value(address)")

terraform "-chdir=infra/terraform" plan `
  "-var=project_id=$PROJECT_ID" `
  "-var=container_registry=$AR_REPO" `
  "-var=image_tag=$TAG" `
  "-var=public_gateway_url=http://$EDGE_IP" `
  "-var=allowed_origins=http://$EDGE_IP"

terraform "-chdir=infra/terraform" apply `
  "-var=project_id=$PROJECT_ID" `
  "-var=container_registry=$AR_REPO" `
  "-var=image_tag=$TAG" `
  "-var=public_gateway_url=http://$EDGE_IP" `
  "-var=allowed_origins=http://$EDGE_IP"
```

After `apply` completes, wait **3–6 minutes** for Google Global External Application Load Balancer edge propagation, then verify:

```powershell
# Gateway health & readiness checks (Cloud Run liveness probe monitors /readyz; startup checks /healthz)
curl.exe -s "http://$EDGE_IP/healthz"
curl.exe -s "http://$EDGE_IP/readyz"

# Internal service routing check (expected: JSON {"code":"NOT_FOUND",...}, NOT HTML)
curl.exe -i "http://$EDGE_IP/api/v1/tenants/resolve?code=test"

# Web UI check (expected: HTTP/1.1 200 OK)
curl.exe -I "http://$EDGE_IP/"
```

Then run the browser QA suite in [staging_ui_tester_guide.md](./staging_ui_tester_guide.md) against `http://$EDGE_IP` *(and on `@khata/mobile`, tap the **Onboard Business** tab to set **Gateway API URL** to `http://$EDGE_IP`, then switch back to **Sign In** to test mobile against GCP staging)*.

---

## 8. Monitor GCP Costs

- **Billing Overview & Credits:** `https://console.cloud.google.com/billing/<BILLING_ACCOUNT_ID>?project=<PROJECT_ID>`
- **Daily Per-Service Reports:** **Billing → Cost management → Reports** (filter **Projects** to `khata-erp-staging`, **Group by → Service**, uncheck **Credits** to monitor gross Free Trial burn; billing metrics lag ~2–6 hours).
- **Budgets & Caps:** **Billing → Cost control → Budgets & caps** → create a budget scoped to `khata-erp-staging` with 50% / 90% / 100% email alerts.

Main hourly cost drivers while staging runs:
- HA Memorystore Redis (`STANDARD_HA`, 2 GB)
- 9 Cloud Run services with `min_instance_count = 1`
- Serverless VPC Access Connector (`min_instances = 2` `e2-micro` VMs)
- Cloud NAT + Global External Load Balancer forwarding rule

---

## 9. Tear Down Staging Resources & Verify Zero Billing

```powershell
# 0. Ensure variables are set (safe to run in a brand-new PowerShell window)
$PROJECT_ID = "khata-erp-staging-bipin" # replace with your Project ID
$TAG = "main"                           # match the tag you deployed (e.g. main-2bb005f)
$AR_REPO = "asia-south1-docker.pkg.dev/$PROJECT_ID/khata-erp"
$EDGE_IP = (gcloud compute addresses describe khata-erp-global-ip --global --format="value(address)")

gcloud config set project $PROJECT_ID

# 1. Destroy all Terraform-managed resources
terraform "-chdir=infra/terraform" destroy `
  "-var=project_id=$PROJECT_ID" `
  "-var=container_registry=$AR_REPO" `
  "-var=image_tag=$TAG" `
  "-var=public_gateway_url=http://$EDGE_IP" `
  "-var=allowed_origins=http://$EDGE_IP"

# 2. Delete the Artifact Registry repository created outside Terraform
gcloud artifacts repositories delete khata-erp --location=asia-south1 --quiet

# 3. Verify 0 billable resources remain (all commands should return "Listed 0 items.")
gcloud run services list --region=asia-south1
gcloud redis instances list --region=asia-south1
gcloud compute networks vpc-access connectors list --region=asia-south1
gcloud compute forwarding-rules list --global
gcloud compute addresses list --global
gcloud artifacts repositories list --location=asia-south1
```

*(Optionally remove the temporary `0.0.0.0/0` allowlist entry from MongoDB Atlas **Network Access** when done.)*
