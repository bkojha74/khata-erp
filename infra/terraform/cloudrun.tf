resource "google_service_account" "erp_runtime" {
  account_id   = "khata-erp-runtime"
  display_name = "Khata ERP Cloud Run Microservices Runtime"
}

resource "google_service_account" "web_frontend" {
  account_id   = "khata-web-frontend"
  display_name = "Khata ERP Next.js Web Frontend (Least Privilege)"
}

resource "google_project_iam_member" "web_frontend_roles" {
  for_each = toset([
    "roles/cloudtrace.agent",
    "roles/logging.logWriter"
  ])
  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${google_service_account.web_frontend.email}"
}

resource "google_project_iam_member" "erp_runtime_roles" {
  for_each = toset([
    "roles/secretmanager.secretAccessor",
    "roles/pubsub.publisher",
    "roles/cloudkms.cryptoKeyEncrypterDecrypter",
    "roles/cloudtrace.agent",
    "roles/logging.logWriter"
  ])
  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${google_service_account.erp_runtime.email}"
}

resource "google_storage_bucket" "report_exports" {
  name                        = "${var.project_id}-khata-report-exports"
  location                    = var.region
  uniform_bucket_level_access = true
  versioning {
    enabled = true
  }
  encryption {
    default_kms_key_name = google_kms_crypto_key.cmek.id
  }
  lifecycle_rule {
    condition {
      age = 365
    }
    action {
      type          = "SetStorageClass"
      storage_class = "NEARLINE"
    }
  }
  depends_on = [google_kms_crypto_key_iam_member.gcs_cmek_access]
}

resource "google_storage_bucket_iam_member" "worm_writer" {
  bucket = google_storage_bucket.worm_audit_archive.name
  role   = "roles/storage.objectCreator"
  member = "serviceAccount:${google_service_account.erp_runtime.email}"
}

resource "google_storage_bucket_iam_member" "exports_rw" {
  bucket = google_storage_bucket.report_exports.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.erp_runtime.email}"
}

resource "google_storage_bucket_iam_member" "media_writer" {
  bucket = google_storage_bucket.media_cdn.name
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.erp_runtime.email}"
}

locals {
  redis_addr    = "${google_redis_instance.erp_cache[var.region].host}:${google_redis_instance.erp_cache[var.region].port}"
  redis_ca_cert = try(google_redis_instance.erp_cache[var.region].server_ca_certs[0].cert, "")
  base_secrets = merge(
    {
      JWT_SECRET           = google_secret_manager_secret.runtime_secrets["khata-jwt-signing-key"].secret_id
      INTERNAL_AUTH_SECRET = google_secret_manager_secret.runtime_secrets["khata-internal-auth-secret"].secret_id
      HMAC_BLIND_INDEX_KEY = google_secret_manager_secret.runtime_secrets["khata-hmac-blind-index-key"].secret_id
      MONGODB_URI          = google_secret_manager_secret.runtime_secrets["khata-mongodb-atlas-uri"].secret_id
    },
    var.data_encryption_key_secret != "" ? { DATA_ENCRYPTION_KEY = var.data_encryption_key_secret } : {}
  )
}

# Layer 1: Audit & Notification Service
resource "google_cloud_run_v2_service" "audit_service" {
  name                = "khata-audit-service"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.erp_runtime.email
    vpc_access {
      connector = google_vpc_access_connector.erp_connector[var.region].id
      egress    = "ALL_TRAFFIC"
    }
    containers {
      image = "${var.container_registry}/khata-erp-audit-service:${var.image_tag}"
      ports {
        container_port = 8087
      }
      dynamic "env" {
        for_each = {
          ENV                         = "production"
          LOG_LEVEL                   = var.log_level
          GCP_PROJECT_ID              = var.project_id
          DATA_ENCRYPTION_ALGORITHM   = var.data_encryption_algorithm
          AUDIT_WORM_BUCKET           = google_storage_bucket.worm_audit_archive.name
          WHATSAPP_WEBHOOK_URL        = var.whatsapp_webhook_url
          SMS_WEBHOOK_URL             = var.sms_webhook_url
          EMAIL_WEBHOOK_URL           = var.email_webhook_url
          TWILIO_ACCOUNT_SID          = var.twilio_account_sid
          TWILIO_FROM_NUMBER          = var.twilio_from_number
          TWILIO_WHATSAPP_FROM        = var.twilio_whatsapp_from
          TWILIO_DEFAULT_COUNTRY_CODE = "+91"
        }
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = merge(
          local.base_secrets,
          {
            NOTIFICATION_PROVIDER_TOKEN = google_secret_manager_secret.runtime_secrets["khata-notification-provider-token"].secret_id
          },
          var.twilio_auth_token_secret != "" ? { TWILIO_AUTH_TOKEN = var.twilio_auth_token_secret } : {},
          var.pubsub_verification_token_secret != "" ? { PUBSUB_VERIFICATION_TOKEN = var.pubsub_verification_token_secret } : {}
        )
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = env.value
              version = "latest"
            }
          }
        }
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 5
    }
  }
  depends_on = [google_compute_router_nat.erp_nat]
}

# Layer 2: Tenant & Platform Service
resource "google_cloud_run_v2_service" "tenant_service" {
  name                = "khata-tenant-service"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.erp_runtime.email
    vpc_access {
      connector = google_vpc_access_connector.erp_connector[var.region].id
      egress    = "ALL_TRAFFIC"
    }
    containers {
      image = "${var.container_registry}/khata-erp-tenant-service:${var.image_tag}"
      ports {
        container_port = 8081
      }
      dynamic "env" {
        for_each = {
          ENV                       = "production"
          GCP_PROJECT_ID            = var.project_id
          DATA_ENCRYPTION_ALGORITHM = var.data_encryption_algorithm
          AUDIT_SERVICE_URL         = google_cloud_run_v2_service.audit_service.uri
        }
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = local.base_secrets
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = env.value
              version = "latest"
            }
          }
        }
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 5
    }
  }
  depends_on = [google_compute_router_nat.erp_nat]
}

# Layer 3: IAM, Inventory & Khatabook Services
resource "google_cloud_run_v2_service" "iam_service" {
  name                = "khata-iam-service"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.erp_runtime.email
    vpc_access {
      connector = google_vpc_access_connector.erp_connector[var.region].id
      egress    = "ALL_TRAFFIC"
    }
    containers {
      image = "${var.container_registry}/khata-erp-iam-service:${var.image_tag}"
      ports {
        container_port = 8082
      }
      dynamic "env" {
        for_each = {
          ENV                       = "production"
          GCP_PROJECT_ID            = var.project_id
          DATA_ENCRYPTION_ALGORITHM = var.data_encryption_algorithm
          REQUIRE_ADMIN_MFA         = tostring(var.require_admin_mfa)
          TENANT_SERVICE_URL        = google_cloud_run_v2_service.tenant_service.uri
          AUDIT_SERVICE_URL         = google_cloud_run_v2_service.audit_service.uri
          REDIS_ADDR                = local.redis_addr
          REDIS_TLS                 = "true"
          REDIS_CA_CERT             = local.redis_ca_cert
        }
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = merge(local.base_secrets, {
          REDIS_PASSWORD = google_secret_manager_secret.redis_auth_string[var.region].secret_id
        })
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = env.value
              version = "latest"
            }
          }
        }
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 10
    }
  }
  depends_on = [
    google_secret_manager_secret_version.redis_auth_string_ver,
    google_compute_router_nat.erp_nat
  ]
}

resource "google_cloud_run_v2_service" "inventory_service" {
  name                = "khata-inventory-service"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.erp_runtime.email
    vpc_access {
      connector = google_vpc_access_connector.erp_connector[var.region].id
      egress    = "ALL_TRAFFIC"
    }
    containers {
      image = "${var.container_registry}/khata-erp-inventory-service:${var.image_tag}"
      ports {
        container_port = 8083
      }
      dynamic "env" {
        for_each = {
          ENV                       = "production"
          GCP_PROJECT_ID            = var.project_id
          DATA_ENCRYPTION_ALGORITHM = var.data_encryption_algorithm
          GRPC_PORT                 = "off"
          TENANT_SERVICE_URL        = google_cloud_run_v2_service.tenant_service.uri
          AUDIT_SERVICE_URL         = google_cloud_run_v2_service.audit_service.uri
          REDIS_ADDR                = local.redis_addr
          REDIS_TLS                 = "true"
          REDIS_CA_CERT             = local.redis_ca_cert
        }
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = merge(local.base_secrets, {
          REDIS_PASSWORD = google_secret_manager_secret.redis_auth_string[var.region].secret_id
        })
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = env.value
              version = "latest"
            }
          }
        }
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 10
    }
  }
  depends_on = [
    google_secret_manager_secret_version.redis_auth_string_ver,
    google_compute_router_nat.erp_nat
  ]
}

resource "google_cloud_run_v2_service" "khatabook_service" {
  name                = "khata-khatabook-service"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.erp_runtime.email
    vpc_access {
      connector = google_vpc_access_connector.erp_connector[var.region].id
      egress    = "ALL_TRAFFIC"
    }
    containers {
      image = "${var.container_registry}/khata-erp-khatabook-service:${var.image_tag}"
      ports {
        container_port = 8085
      }
      dynamic "env" {
        for_each = {
          ENV                       = "production"
          GCP_PROJECT_ID            = var.project_id
          DATA_ENCRYPTION_ALGORITHM = var.data_encryption_algorithm
          GRPC_PORT                 = "off"
          AUDIT_SERVICE_URL         = google_cloud_run_v2_service.audit_service.uri
          REDIS_ADDR                = local.redis_addr
          REDIS_TLS                 = "true"
          REDIS_CA_CERT             = local.redis_ca_cert
        }
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = merge(local.base_secrets, {
          REDIS_PASSWORD = google_secret_manager_secret.redis_auth_string[var.region].secret_id
        })
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = env.value
              version = "latest"
            }
          }
        }
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 10
    }
  }
  depends_on = [
    google_secret_manager_secret_version.redis_auth_string_ver,
    google_compute_router_nat.erp_nat
  ]
}

# Layer 4: Sales Saga & Reporting Services
resource "google_cloud_run_v2_service" "sales_service" {
  name                = "khata-sales-service"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.erp_runtime.email
    vpc_access {
      connector = google_vpc_access_connector.erp_connector[var.region].id
      egress    = "ALL_TRAFFIC"
    }
    containers {
      image = "${var.container_registry}/khata-erp-sales-service:${var.image_tag}"
      ports {
        container_port = 8084
      }
      dynamic "env" {
        for_each = {
          ENV                       = "production"
          GCP_PROJECT_ID            = var.project_id
          DATA_ENCRYPTION_ALGORITHM = var.data_encryption_algorithm
          TENANT_SERVICE_URL        = google_cloud_run_v2_service.tenant_service.uri
          INVENTORY_SERVICE_URL     = google_cloud_run_v2_service.inventory_service.uri
          KHATABOOK_SERVICE_URL     = google_cloud_run_v2_service.khatabook_service.uri
          AUDIT_SERVICE_URL         = google_cloud_run_v2_service.audit_service.uri
          REDIS_ADDR                = local.redis_addr
          REDIS_TLS                 = "true"
          REDIS_CA_CERT             = local.redis_ca_cert
        }
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = merge(local.base_secrets, {
          REDIS_PASSWORD = google_secret_manager_secret.redis_auth_string[var.region].secret_id
        })
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = env.value
              version = "latest"
            }
          }
        }
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 15
    }
  }
  depends_on = [
    google_secret_manager_secret_version.redis_auth_string_ver,
    google_compute_router_nat.erp_nat
  ]
}

resource "google_cloud_run_v2_service" "reporting_service" {
  name                = "khata-reporting-service"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_ONLY"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.erp_runtime.email
    vpc_access {
      connector = google_vpc_access_connector.erp_connector[var.region].id
      egress    = "ALL_TRAFFIC"
    }
    containers {
      image = "${var.container_registry}/khata-erp-reporting-service:${var.image_tag}"
      ports {
        container_port = 8086
      }
      dynamic "env" {
        for_each = {
          ENV                       = "production"
          GCP_PROJECT_ID            = var.project_id
          DATA_ENCRYPTION_ALGORITHM = var.data_encryption_algorithm
          EOD_CRON_ENABLED          = "true"
          REPORT_EXPORT_BUCKET      = google_storage_bucket.report_exports.name
          TENANT_SERVICE_URL        = google_cloud_run_v2_service.tenant_service.uri
          INVENTORY_SERVICE_URL     = google_cloud_run_v2_service.inventory_service.uri
          SALES_SERVICE_URL         = google_cloud_run_v2_service.sales_service.uri
          AUDIT_SERVICE_URL         = google_cloud_run_v2_service.audit_service.uri
        }
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = merge(
          local.base_secrets,
          var.pubsub_verification_token_secret != "" ? { PUBSUB_VERIFICATION_TOKEN = var.pubsub_verification_token_secret } : {}
        )
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = env.value
              version = "latest"
            }
          }
        }
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 5
    }
  }
  depends_on = [google_compute_router_nat.erp_nat]
}

resource "google_cloud_run_v2_service_iam_member" "internal_invoker" {
  for_each = {
    "khata-audit-service"     = google_cloud_run_v2_service.audit_service.name
    "khata-tenant-service"    = google_cloud_run_v2_service.tenant_service.name
    "khata-iam-service"       = google_cloud_run_v2_service.iam_service.name
    "khata-inventory-service" = google_cloud_run_v2_service.inventory_service.name
    "khata-khatabook-service" = google_cloud_run_v2_service.khatabook_service.name
    "khata-sales-service"     = google_cloud_run_v2_service.sales_service.name
    "khata-reporting-service" = google_cloud_run_v2_service.reporting_service.name
  }
  project  = var.project_id
  location = var.region
  name     = each.value
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.erp_runtime.email}"
}

# API Gateway / BFF (behind External HTTPS Load Balancer + Cloud Armor WAF)
resource "google_cloud_run_v2_service" "gateway_bff" {
  name                = "khata-gateway-bff"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.erp_runtime.email
    vpc_access {
      connector = google_vpc_access_connector.erp_connector[var.region].id
      egress    = "ALL_TRAFFIC"
    }
    containers {
      image = "${var.container_registry}/khata-erp-gateway-bff:${var.image_tag}"
      ports {
        container_port = 8080
      }
      dynamic "env" {
        for_each = {
          ENV                   = "production"
          LOG_LEVEL             = var.log_level
          TRUST_PROXY_HOPS      = "1"
          ALLOWED_ORIGINS       = var.allowed_origins
          REDIS_ADDR            = local.redis_addr
          REDIS_TLS             = "true"
          REDIS_CA_CERT         = local.redis_ca_cert
          TENANT_SERVICE_URL    = google_cloud_run_v2_service.tenant_service.uri
          IAM_SERVICE_URL       = google_cloud_run_v2_service.iam_service.uri
          INVENTORY_SERVICE_URL = google_cloud_run_v2_service.inventory_service.uri
          SALES_SERVICE_URL     = google_cloud_run_v2_service.sales_service.uri
          KHATABOOK_SERVICE_URL = google_cloud_run_v2_service.khatabook_service.uri
          REPORTING_SERVICE_URL = google_cloud_run_v2_service.reporting_service.uri
          AUDIT_SERVICE_URL     = google_cloud_run_v2_service.audit_service.uri
          OTP_DELIVERY_CHANNEL  = var.otp_delivery_channel
          PAYMENT_PROVIDER      = var.payment_provider
          RAZORPAY_KEY_ID       = var.razorpay_key_id
          CASHFREE_APP_ID       = var.cashfree_app_id
          CASHFREE_ENV          = var.cashfree_env
          MEDIA_BUCKET          = google_storage_bucket.media_cdn.name
          MEDIA_CDN_BASE_URL    = var.media_cdn_base_url != "" ? var.media_cdn_base_url : (length(var.domain_names) > 0 ? "https://${var.domain_names[0]}/media" : "https://storage.googleapis.com/${google_storage_bucket.media_cdn.name}/media")
          MEDIA_S3_ENDPOINT     = var.media_s3_endpoint
          MEDIA_S3_BUCKET       = var.media_s3_bucket
          MEDIA_S3_REGION       = var.media_s3_region
        }
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = merge(
          {
            JWT_SECRET           = google_secret_manager_secret.runtime_secrets["khata-jwt-signing-key"].secret_id
            INTERNAL_AUTH_SECRET = google_secret_manager_secret.runtime_secrets["khata-internal-auth-secret"].secret_id
            REDIS_PASSWORD       = google_secret_manager_secret.redis_auth_string[var.region].secret_id
          },
          var.media_s3_access_key_secret != "" ? { MEDIA_S3_ACCESS_KEY = var.media_s3_access_key_secret } : {},
          var.media_s3_secret_key_secret != "" ? { MEDIA_S3_SECRET_KEY = var.media_s3_secret_key_secret } : {},
          var.razorpay_key_secret_secret != "" ? { RAZORPAY_KEY_SECRET = var.razorpay_key_secret_secret } : {},
          var.razorpay_webhook_secret_secret != "" ? { RAZORPAY_WEBHOOK_SECRET = var.razorpay_webhook_secret_secret } : {},
          var.cashfree_secret_key_secret != "" ? { CASHFREE_SECRET_KEY = var.cashfree_secret_key_secret } : {},
          var.cashfree_webhook_secret_secret != "" ? { CASHFREE_WEBHOOK_SECRET = var.cashfree_webhook_secret_secret } : {},
          var.pubsub_verification_token_secret != "" ? { PUBSUB_VERIFICATION_TOKEN = var.pubsub_verification_token_secret } : {}
        )
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = env.value
              version = "latest"
            }
          }
        }
      }
      startup_probe {
        http_get {
          path = "/healthz"
          port = 8080
        }
        initial_delay_seconds = 3
        period_seconds        = 5
      }
      liveness_probe {
        http_get {
          path = "/readyz"
          port = 8080
        }
        period_seconds = 15
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 20
    }
  }
  depends_on = [
    google_secret_manager_secret_version.redis_auth_string_ver,
    google_compute_router_nat.erp_nat
  ]
}

# Next.js 15 Web Application
resource "google_cloud_run_v2_service" "web_frontend" {
  name                = "khata-web-frontend"
  location            = var.region
  ingress             = "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER"
  deletion_protection = var.enable_deletion_protection

  template {
    service_account = google_service_account.web_frontend.email
    containers {
      image = "${var.container_registry}/khata-erp-web:${var.image_tag}"
      ports {
        container_port = 3000
      }
      env {
        name  = "NODE_ENV"
        value = "production"
      }
      env {
        name  = "NEXT_PUBLIC_GATEWAY_URL"
        value = var.public_gateway_url
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
      }
    }
    scaling {
      min_instance_count = 1
      max_instance_count = 10
    }
  }
}

resource "google_cloud_run_v2_service_iam_member" "public_edge_invoker" {
  for_each = {
    "khata-gateway-bff"  = google_cloud_run_v2_service.gateway_bff.name
    "khata-web-frontend" = google_cloud_run_v2_service.web_frontend.name
  }
  project  = var.project_id
  location = var.region
  name     = each.value
  role     = "roles/run.invoker"
  member   = "allUsers"
}
