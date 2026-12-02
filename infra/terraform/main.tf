terraform {
  required_version = ">= 1.7.0"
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
  default = "asia-south1" # Mumbai for India GST SaaS low latency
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
  name                     = "khata-erp-services-subnet"
  ip_cidr_range            = "10.10.0.0/20"
  region                   = var.region
  network                  = google_compute_network.erp_vpc.id
  private_ip_google_access = true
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

resource "google_storage_bucket" "worm_audit_archive" {
  name                        = "${var.project_id}-khata-audit-worm"
  location                    = var.region
  uniform_bucket_level_access = true
  retention_policy {
    is_locked        = true
    retention_period = 220752000 # 7 years statutory financial audit retention
  }
  encryption {
    default_kms_key_name = google_kms_crypto_key.cmek.id
  }
}

resource "google_pubsub_topic" "domain_events" {
  for_each = toset([
    "sales.invoice.finalized",
    "inventory.stock.moved",
    "khatabook.entry.posted",
    "reporting.eod.closed",
    "audit.events"
  ])
  name = each.value
}
