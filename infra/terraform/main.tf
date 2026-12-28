terraform {
  required_version = ">= 1.7.0"
  # For multi-operator production runs, configure a versioned CMEK GCS state bucket:
  # backend "gcs" {
  #   bucket = "<project-id>-khata-tfstate"
  #   prefix = "prod"
  # }
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 6.0"
    }
  }
}

variable "project_id" {
  type = string
}

variable "region" {
  type    = string
  default = "asia-south1" # Primary launch region (Mumbai)
}

# Expandable list of deployment regions for international scaling (e.g. ["asia-south1", "europe-west1", "us-central1"])
variable "deployment_regions" {
  type    = list(string)
  default = ["asia-south1"]
}

provider "google" {
  project = var.project_id
  region  = var.region
}

resource "google_compute_network" "erp_vpc" {
  name                    = "khata-erp-vpc"
  auto_create_subnetworks = false
}

resource "google_compute_subnetwork" "erp_services" {
  for_each                 = toset(var.deployment_regions)
  name                     = "khata-erp-services-${each.value}"
  ip_cidr_range            = "10.${10 + index(var.deployment_regions, each.value)}.0.0/20"
  region                   = each.value
  network                  = google_compute_network.erp_vpc.id
  private_ip_google_access = true
}

# Serverless VPC Access Connector so Cloud Run reaches Memorystore Redis & Atlas PSC privately
resource "google_vpc_access_connector" "erp_connector" {
  for_each      = toset(var.deployment_regions)
  name          = "khata-vpc-${substr(replace(each.value, "-", ""), 0, 12)}"
  region        = each.value
  network       = google_compute_network.erp_vpc.id
  ip_cidr_range = "10.${200 + index(var.deployment_regions, each.value)}.0.0/28"
  min_instances = 2
  max_instances = 3
}

# Cloud NAT so Cloud Run services using VPC egress=ALL_TRAFFIC reach MongoDB Atlas & webhooks
resource "google_compute_router" "erp_router" {
  for_each = toset(var.deployment_regions)
  name     = "khata-erp-router-${each.value}"
  region   = each.value
  network  = google_compute_network.erp_vpc.id
}

resource "google_compute_router_nat" "erp_nat" {
  for_each                           = toset(var.deployment_regions)
  name                               = "khata-erp-nat-${each.value}"
  router                             = google_compute_router.erp_router[each.key].name
  region                             = each.value
  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "ALL_SUBNETWORKS_ALL_IP_RANGES"
}

# Distributed Redis Cache (Memorystore) for Rate Limiting, Session Revocation & Hot Idempotency
resource "google_redis_instance" "erp_cache" {
  for_each                = toset(var.deployment_regions)
  name                    = "khata-erp-redis-${each.value}"
  region                  = each.value
  tier                    = "STANDARD_HA"
  memory_size_gb          = 2
  redis_version           = "REDIS_7_0"
  authorized_network      = google_compute_network.erp_vpc.id
  auth_enabled            = true
  transit_encryption_mode = "SERVER_AUTHENTICATION"
  persistence_config {
    persistence_mode    = "RDB"
    rdb_snapshot_period = "TWELVE_HOURS"
  }
}

resource "google_kms_key_ring" "erp_keyring" {
  name     = "khata-erp-keyring"
  location = var.region
}

resource "google_kms_crypto_key" "cmek" {
  name            = "khata-erp-cmek"
  key_ring        = google_kms_key_ring.erp_keyring.id
  rotation_period = "7776000s" # 90 days
}

data "google_storage_project_service_account" "gcs_account" {}

resource "google_kms_crypto_key_iam_member" "gcs_cmek_access" {
  crypto_key_id = google_kms_crypto_key.cmek.id
  role          = "roles/cloudkms.cryptoKeyEncrypterDecrypter"
  member        = "serviceAccount:${data.google_storage_project_service_account.gcs_account.email_address}"
}

resource "google_storage_bucket" "worm_audit_archive" {
  name                        = "${var.project_id}-khata-audit-worm"
  location                    = var.region
  uniform_bucket_level_access = true
  versioning {
    enabled = true
  }
  retention_policy {
    is_locked        = var.enable_worm_lock
    retention_period = 220752000 # 7 years statutory financial audit retention
  }
  encryption {
    default_kms_key_name = google_kms_crypto_key.cmek.id
  }
  depends_on = [google_kms_crypto_key_iam_member.gcs_cmek_access]
}

# Public Cloud Storage bucket fronted by Cloud CDN for client shop photos & inventory item images
resource "google_storage_bucket" "media_cdn" {
  name                        = "${var.project_id}-khata-media-cdn"
  location                    = var.region
  uniform_bucket_level_access = true

  cors {
    origin          = ["*"]
    method          = ["GET", "HEAD", "OPTIONS"]
    response_header = ["Content-Type", "Cache-Control"]
    max_age_seconds = 3600
  }
}

resource "google_storage_bucket_iam_member" "media_public_viewer" {
  bucket = google_storage_bucket.media_cdn.name
  role   = "roles/storage.objectViewer"
  member = "allUsers"
}

resource "google_pubsub_topic" "domain_events" {
  for_each = toset([
    "tenant.lifecycle",
    "sales.invoice.finalized",
    "inventory.stock.moved",
    "khatabook.entry.posted",
    "reporting.eod.closed",
    "audit.events",
    "iam.session.revoked"
  ])
  name = each.value
}

# Edge DDoS, WAF & Rate-Limit Protection via Google Cloud Armor
resource "google_compute_security_policy" "erp_edge_armor" {
  count       = var.enable_cloud_armor ? 1 : 0
  name        = "khata-erp-edge-armor"
  description = "Global WAF, Adaptive L7 DDoS defense, and IP rate-based bans for Khata-ERP"

  adaptive_protection_config {
    layer_7_ddos_defense_config {
      enable = true
    }
  }

  # Rule 1000: Block SQLi / NoSQLi / Command Injection / Scanner probes
  rule {
    action   = "deny(403)"
    priority = 1000
    match {
      expr {
        expression = "evaluatePreconfiguredWaf('sqli-v33-stable') || evaluatePreconfiguredWaf('xss-v33-stable') || evaluatePreconfiguredWaf('rce-v33-stable') || evaluatePreconfiguredWaf('scannerdetection-v33-stable')"
      }
    }
    description = "OWASP Top 10 & Scanner WAF rules"
  }

  # Rule 2000: Strict IP rate-based ban on public authentication endpoints (credential stuffing protection)
  rule {
    action   = "rate_based_ban"
    priority = 2000
    match {
      expr {
        expression = "request.path == '/api/v1/auth/login' || request.path == '/api/v1/auth/register' || request.path == '/api/v1/auth/refresh' || request.path == '/api/v1/auth/onboard' || request.path == '/api/v1/auth/onboard-media' || request.path == '/api/v1/auth/setup-workspace'"
      }
    }
    rate_limit_options {
      conform_action = "allow"
      exceed_action  = "deny(429)"
      enforce_on_key = "IP"
      rate_limit_threshold {
        count        = 30
        interval_sec = 60
      }
      ban_duration_sec = 300
      ban_threshold {
        count        = 100
        interval_sec = 60
      }
    }
    description = "Auth endpoint anti-brute-force rate limit & 5m ban"
  }

  # Rule 3000: Global per-IP flood throttle across API Gateway
  rule {
    action   = "throttle"
    priority = 3000
    match {
      versioned_expr = "SRC_IPS_V1"
      config {
        src_ip_ranges = ["*"]
      }
    }
    rate_limit_options {
      conform_action = "allow"
      exceed_action  = "deny(429)"
      enforce_on_key = "IP"
      rate_limit_threshold {
        count        = 600
        interval_sec = 60
      }
    }
    description = "Global edge per-IP flood protection"
  }

  # Default rule
  rule {
    action   = "allow"
    priority = 2147483647
    match {
      versioned_expr = "SRC_IPS_V1"
      config {
        src_ip_ranges = ["*"]
      }
    }
    description = "Default allow after WAF & rate-limit checks"
  }
}

# Global Static IP for Multi-Region Anycast External HTTPS Load Balancer
resource "google_compute_global_address" "erp_anycast_ip" {
  name = "khata-erp-global-ip"
}

# GCP Secret Manager entries for runtime cryptographic keys & connection strings
resource "google_secret_manager_secret" "runtime_secrets" {
  for_each = toset([
    "khata-jwt-signing-key",
    "khata-internal-auth-secret",
    "khata-hmac-blind-index-key",
    "khata-mongodb-atlas-uri",
    "khata-notification-provider-token"
  ])
  secret_id = each.value

  replication {
    auto {}
  }
}

resource "google_secret_manager_secret" "redis_auth_string" {
  for_each  = toset(var.deployment_regions)
  secret_id = "khata-redis-auth-${each.value}"

  replication {
    auto {}
  }
}

resource "google_secret_manager_secret_version" "redis_auth_string_ver" {
  for_each    = toset(var.deployment_regions)
  secret      = google_secret_manager_secret.redis_auth_string[each.key].id
  secret_data = google_redis_instance.erp_cache[each.key].auth_string
}
