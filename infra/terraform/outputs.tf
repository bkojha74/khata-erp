output "global_anycast_ip" {
  description = "External Anycast IPv4 for Cloud Armor Global Load Balancer"
  value       = google_compute_global_address.erp_anycast_ip.address
}

output "gateway_bff_uri" {
  description = "Internal/LB Cloud Run URI for API Gateway BFF"
  value       = google_cloud_run_v2_service.gateway_bff.uri
}

output "web_frontend_uri" {
  description = "Internal/LB Cloud Run URI for Next.js Web UI"
  value       = google_cloud_run_v2_service.web_frontend.uri
}

output "worm_audit_bucket" {
  description = "7-year CMEK-encrypted GCS WORM Audit bucket"
  value       = google_storage_bucket.worm_audit_archive.name
}

output "report_exports_bucket" {
  description = "CMEK-encrypted GCS bucket for EOD PDF/CSV/XLSX exports"
  value       = google_storage_bucket.report_exports.name
}

output "media_cdn_bucket" {
  description = "Public Cloud CDN GCS bucket for client shop photos and inventory item images"
  value       = google_storage_bucket.media_cdn.name
}

output "redis_host" {
  description = "Private Memorystore Redis host in primary region"
  value       = google_redis_instance.erp_cache[var.region].host
}
