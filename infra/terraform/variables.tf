variable "container_registry" {
  description = "Container image registry/namespace prefix (e.g. docker.io/bkojha or asia-south1-docker.pkg.dev/PROJECT/repo)"
  type        = string
  default     = "docker.io/bkojha"
}

variable "image_tag" {
  description = "Immutable container tag or release version to deploy across Cloud Run services"
  type        = string
  default     = "latest"
}

variable "domain_names" {
  description = "Custom domains for External HTTPS Load Balancer managed SSL certificate (empty skips managed cert)"
  type        = list(string)
  default     = []
}

variable "allowed_origins" {
  description = "Comma-separated CORS origins permitted by gateway-bff"
  type        = string
  default     = "*"
}

variable "public_gateway_url" {
  description = "Public origin URL used by Next.js web clients to reach gateway-bff (e.g. https://erp.example.com)"
  type        = string
  default     = "http://localhost:8080"
}

variable "media_cdn_base_url" {
  description = "Optional custom CDN base URL (Cloudflare / CloudFront / Cloud CDN) serving uploaded shop & item images (defaults to custom domain /media or GCS public URL)"
  type        = string
  default     = ""
}

variable "media_s3_endpoint" {
  description = "Optional S3-compatible / Cloudflare R2 endpoint URL (e.g. https://<account>.r2.cloudflarestorage.com)"
  type        = string
  default     = ""
}

variable "media_s3_bucket" {
  description = "Optional S3 / Cloudflare R2 bucket name for uploaded shop & item images"
  type        = string
  default     = ""
}

variable "media_s3_region" {
  description = "Region for S3 / R2 media bucket (use 'auto' for Cloudflare R2)"
  type        = string
  default     = "auto"
}

variable "media_s3_access_key_secret" {
  description = "Optional Secret Manager secret ID holding MEDIA_S3_ACCESS_KEY"
  type        = string
  default     = ""
}

variable "media_s3_secret_key_secret" {
  description = "Optional Secret Manager secret ID holding MEDIA_S3_SECRET_KEY"
  type        = string
  default     = ""
}

variable "whatsapp_webhook_url" {
  description = "Optional HTTP webhook endpoint for WhatsApp notification dispatch"
  type        = string
  default     = ""
}

variable "sms_webhook_url" {
  description = "Optional HTTP webhook endpoint for SMS notification dispatch"
  type        = string
  default     = ""
}

variable "email_webhook_url" {
  description = "Optional HTTP webhook endpoint for Email notification dispatch"
  type        = string
  default     = ""
}

variable "atlas_psc_service_attachment" {
  description = "MongoDB Atlas Private Service Connect GCP service attachment URI (non-empty creates PSC forwarding rule)"
  type        = string
  default     = ""
}

variable "enable_worm_lock" {
  description = "Permanently lock WORM audit bucket retention policy (keep false for staging; set true only for production)"
  type        = bool
  default     = false
}

variable "enable_cloud_armor" {
  description = "Attach Cloud Armor WAF, Adaptive Protection, and rate-limiting policy to Load Balancer (requires non-zero Cloud Armor CEL/WAF quota; keep false on Free Trial staging)"
  type        = bool
  default     = false
}

variable "enable_deletion_protection" {
  description = "Protect Cloud Run services from Terraform destroy (keep false for staging teardown; set true for production)"
  type        = bool
  default     = false
}

variable "data_encryption_algorithm" {
  description = "Configurable application-layer field encryption cipher algorithm (AES-256-GCM | CHACHA20-POLY1305 | XCHACHA20-POLY1305)"
  type        = string
  default     = "AES-256-GCM"
}

variable "otp_delivery_channel" {
  description = "Marketplace phone OTP delivery channel (SMS or WHATSAPP)"
  type        = string
  default     = "SMS"
}

variable "twilio_account_sid" {
  description = "Optional Twilio Account SID for direct SMS/WhatsApp dispatch"
  type        = string
  default     = ""
}

variable "twilio_from_number" {
  description = "Optional Twilio E.164 SMS sender number (e.g. +14155551234)"
  type        = string
  default     = ""
}

variable "twilio_whatsapp_from" {
  description = "Optional Twilio WhatsApp sender (e.g. whatsapp:+14155238886)"
  type        = string
  default     = ""
}

variable "twilio_auth_token_secret" {
  description = "Optional Secret Manager secret ID holding TWILIO_AUTH_TOKEN"
  type        = string
  default     = ""
}

variable "payment_provider" {
  description = "Configurable online payment gateway provider (none | razorpay | cashfree)"
  type        = string
  default     = "none"
}

variable "razorpay_key_id" {
  description = "Optional Razorpay public key_id (rzp_test_... or rzp_live_...)"
  type        = string
  default     = ""
}

variable "razorpay_key_secret_secret" {
  description = "Optional Secret Manager secret ID holding RAZORPAY_KEY_SECRET"
  type        = string
  default     = ""
}

variable "razorpay_webhook_secret_secret" {
  description = "Optional Secret Manager secret ID holding RAZORPAY_WEBHOOK_SECRET"
  type        = string
  default     = ""
}

variable "cashfree_app_id" {
  description = "Optional Cashfree App / Client ID"
  type        = string
  default     = ""
}

variable "cashfree_env" {
  description = "Cashfree PG environment (sandbox | production)"
  type        = string
  default     = "sandbox"
}

variable "cashfree_secret_key_secret" {
  description = "Optional Secret Manager secret ID holding CASHFREE_SECRET_KEY"
  type        = string
  default     = ""
}

variable "cashfree_webhook_secret_secret" {
  description = "Optional Secret Manager secret ID holding CASHFREE_WEBHOOK_SECRET"
  type        = string
  default     = ""
}

variable "require_admin_mfa" {
  description = "Enforce TOTP MFA for TENANT_ADMIN and SOFTWARE_MANAGER logins (set true for production)"
  type        = bool
  default     = false
}

variable "log_level" {
  description = "Structured JSON log level across services (debug | info | warn | error)"
  type        = string
  default     = "info"
}

variable "data_encryption_key_secret" {
  description = "Optional dedicated Secret Manager secret ID holding DATA_ENCRYPTION_KEY (falls back to HMAC_BLIND_INDEX_KEY if empty)"
  type        = string
  default     = ""
}

variable "pubsub_verification_token_secret" {
  description = "Optional Secret Manager secret ID holding PUBSUB_VERIFICATION_TOKEN for /internal/v1/events/pubsub"
  type        = string
  default     = ""
}

variable "enable_monitoring_alerts" {
  description = "Create Cloud Monitoring uptime check and 5xx alert policy (set true for production)"
  type        = bool
  default     = false
}

variable "alert_notification_email" {
  description = "Email address for Cloud Monitoring incident alerts when enable_monitoring_alerts is true"
  type        = string
  default     = ""
}
