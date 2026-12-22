resource "google_service_account" "pubsub_invoker" {
  account_id   = "khata-pubsub-invoker"
  display_name = "Khata ERP Pub/Sub Push Invoker"
}

data "google_project" "current" {
  project_id = var.project_id
}

resource "google_service_account_iam_member" "pubsub_token_creator" {
  service_account_id = google_service_account.pubsub_invoker.name
  role               = "roles/iam.serviceAccountTokenCreator"
  member             = "serviceAccount:service-${data.google_project.current.number}@gcp-sa-pubsub.iam.gserviceaccount.com"
}

resource "google_cloud_run_v2_service_iam_member" "pubsub_push_invoker" {
  for_each = {
    "khata-gateway-bff"       = google_cloud_run_v2_service.gateway_bff.name
    "khata-reporting-service" = google_cloud_run_v2_service.reporting_service.name
    "khata-audit-service"     = google_cloud_run_v2_service.audit_service.name
  }
  project  = var.project_id
  location = var.region
  name     = each.value
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.pubsub_invoker.email}"
}

locals {
  pubsub_push_targets = {
    "sales-to-reporting" = {
      topic    = "sales.invoice.finalized"
      endpoint = "${google_cloud_run_v2_service.reporting_service.uri}/internal/v1/events/pubsub"
    }
    "eod-to-reporting" = {
      topic    = "reporting.eod.closed"
      endpoint = "${google_cloud_run_v2_service.reporting_service.uri}/internal/v1/events/pubsub"
    }
    "audit-stream-sink" = {
      topic    = "audit.events"
      endpoint = "${google_cloud_run_v2_service.audit_service.uri}/internal/v1/events/pubsub"
    }
    "inventory-to-audit" = {
      topic    = "inventory.stock.moved"
      endpoint = "${google_cloud_run_v2_service.audit_service.uri}/internal/v1/events/pubsub"
    }
    "khata-to-audit" = {
      topic    = "khatabook.entry.posted"
      endpoint = "${google_cloud_run_v2_service.audit_service.uri}/internal/v1/events/pubsub"
    }
    "revocation-to-gateway" = {
      topic    = "iam.session.revoked"
      endpoint = "${google_cloud_run_v2_service.gateway_bff.uri}/internal/v1/events/pubsub"
    }
    "tenant-to-gateway" = {
      topic    = "tenant.lifecycle"
      endpoint = "${google_cloud_run_v2_service.gateway_bff.uri}/internal/v1/events/pubsub"
    }
  }
}

resource "google_pubsub_subscription" "domain_push" {
  for_each = local.pubsub_push_targets
  name     = "khata-${each.key}"
  topic    = google_pubsub_topic.domain_events[each.value.topic].name

  ack_deadline_seconds       = 20
  message_retention_duration = "604800s" # 7 days

  retry_policy {
    minimum_backoff = "5s"
    maximum_backoff = "300s"
  }

  push_config {
    push_endpoint = each.value.endpoint
    oidc_token {
      service_account_email = google_service_account.pubsub_invoker.email
    }
  }

  depends_on = [
    google_service_account_iam_member.pubsub_token_creator,
    google_cloud_run_v2_service_iam_member.pubsub_push_invoker
  ]
}

# GCP Private Service Connect (PSC) endpoint to MongoDB Atlas
resource "google_compute_address" "atlas_psc_ip" {
  count        = var.atlas_psc_service_attachment != "" ? 1 : 0
  name         = "khata-atlas-psc-ip"
  subnetwork   = google_compute_subnetwork.erp_services[var.region].id
  address_type = "INTERNAL"
  region       = var.region
}

resource "google_compute_forwarding_rule" "atlas_psc_endpoint" {
  count                 = var.atlas_psc_service_attachment != "" ? 1 : 0
  name                  = "khata-atlas-psc-endpoint"
  region                = var.region
  network               = google_compute_network.erp_vpc.id
  ip_address            = google_compute_address.atlas_psc_ip[0].id
  target                = var.atlas_psc_service_attachment
  load_balancing_scheme = ""
}
