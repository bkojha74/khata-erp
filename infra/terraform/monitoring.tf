resource "google_monitoring_notification_channel" "ops_email" {
  count        = var.enable_monitoring_alerts && var.alert_notification_email != "" ? 1 : 0
  display_name = "Khata ERP Ops Email"
  type         = "email"
  labels = {
    email_address = var.alert_notification_email
  }
}

resource "google_monitoring_uptime_check_config" "gateway_health" {
  count        = var.enable_monitoring_alerts && length(var.domain_names) > 0 ? 1 : 0
  display_name = "Khata ERP Gateway Healthz"
  timeout      = "10s"
  period       = "60s"

  http_check {
    path         = "/healthz"
    port         = 443
    use_ssl      = true
    validate_ssl = true
  }

  monitored_resource {
    type = "uptime_url"
    labels = {
      project_id = var.project_id
      host       = var.domain_names[0]
    }
  }
}

resource "google_monitoring_alert_policy" "cloudrun_5xx_errors" {
  count        = var.enable_monitoring_alerts ? 1 : 0
  display_name = "Khata ERP Cloud Run High 5xx Error Rate"
  combiner     = "OR"

  conditions {
    display_name = "Cloud Run 5xx count > 5 over 5 minutes"
    condition_threshold {
      filter          = "resource.type = \"cloud_run_revision\" AND metric.type = \"run.googleapis.com/request_count\" AND metric.labels.response_code_class = \"5xx\""
      duration        = "300s"
      comparison      = "COMPARISON_GT"
      threshold_value = 5
      aggregations {
        alignment_period   = "60s"
        per_series_aligner = "ALIGN_SUM"
      }
    }
  }

  notification_channels = [for ch in google_monitoring_notification_channel.ops_email : ch.id]
}
