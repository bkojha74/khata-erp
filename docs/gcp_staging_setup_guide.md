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
  cloudtrace.googleapis.com
```

---

## 5. Staging Safety Checklist Before `terraform apply`

1. **WORM Bucket Lock (`infra/terraform/main.tf` line 83):**
   - `google_storage_bucket.worm_audit_archive` sets `is_locked = true` with a **7-year** (`220752000s`) retention policy.
   - If `audit-service` uploads even one test archive to this bucket while `is_locked = true`, GCP blocks deleting that object, the bucket, and the project for 7 years.
   - **For staging/testing:** set `is_locked = false` before `terraform apply` (restore `is_locked = true` only for real production).
2. **Admin MFA Flag (`infra/terraform/cloudrun.tf`):**
   - `iam-service` sets `REQUIRE_ADMIN_MFA = "true"` by default in Terraform.
   - For first-time UI testing before enrolling TOTP MFA, either set `REQUIRE_ADMIN_MFA = "false"` temporarily or enroll MFA via `/admin` → **Account TOTP 2FA Security**.
3. **MongoDB Atlas Network Access:**
   - If testing without Private Service Connect (`atlas_psc_service_attachment = ""`), ensure your MongoDB Atlas project Network Access temporarily allows `0.0.0.0/0` (or configure Cloud NAT / Atlas PSC for production).

---

## 6. Deploy & Test Staging Stack

```powershell
# 1. Create the Global Anycast IP and Secret Manager secret definitions first
terraform -chdir=infra/terraform apply `
  -var="project_id=$PROJECT_ID" `
  -target=google_compute_global_address.erp_anycast_ip `
  -target=google_secret_manager_secret.runtime_secrets

# 2. Populate all 5 Secret Manager secret versions
"REPLACE_WITH_64_CHAR_JWT_SECRET"            | gcloud secrets versions add khata-jwt-signing-key --data-file=-
"REPLACE_WITH_64_CHAR_INTERNAL_AUTH_SECRET"  | gcloud secrets versions add khata-internal-auth-secret --data-file=-
"REPLACE_WITH_64_CHAR_BLIND_INDEX_KEY"       | gcloud secrets versions add khata-hmac-blind-index-key --data-file=-
"mongodb+srv://USER:PASS@CLUSTER.mongodb.net/khata_erp?retryWrites=true&w=majority" | gcloud secrets versions add khata-mongodb-atlas-uri --data-file=-
"placeholder-notification-token"             | gcloud secrets versions add khata-notification-provider-token --data-file=-

# 3. Deploy Cloud Run services, Redis, VPC Connector, Pub/Sub, Cloud Armor & Global LB
$EDGE_IP = (gcloud compute addresses describe khata-erp-global-ip --global --format="value(address)")

terraform -chdir=infra/terraform apply `
  -var="project_id=$PROJECT_ID" `
  -var="container_registry=docker.io/YOUR_DOCKERHUB_USERNAME" `
  -var="image_tag=main" `
  -var="public_gateway_url=http://$EDGE_IP" `
  -var="allowed_origins=http://$EDGE_IP"
```

After `apply` completes (wait 2–3 minutes for Global Load Balancer edge propagation):
- API Health: `http://$EDGE_IP/healthz` → `{"status":"ok","service":"gateway-bff"}`
- Web ERP UI: `http://$EDGE_IP/`

---

## 7. Tear Down Staging Resources When Done

HA Memorystore Redis (`STANDARD_HA`), VPC Connector, Global LB, and 9 always-warm (`min_instance_count = 1`) Cloud Run instances incur hourly billing while running. Destroy staging resources when finished testing:

```powershell
terraform -chdir=infra/terraform destroy `
  -var="project_id=$PROJECT_ID" `
  -var="container_registry=docker.io/YOUR_DOCKERHUB_USERNAME" `
  -var="image_tag=main" `
  -var="public_gateway_url=http://$EDGE_IP" `
  -var="allowed_origins=http://$EDGE_IP"
```
