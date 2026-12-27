resource "google_compute_region_network_endpoint_group" "gateway_neg" {
  name                  = "khata-gateway-neg"
  network_endpoint_type = "SERVERLESS"
  region                = var.region
  cloud_run {
    service = google_cloud_run_v2_service.gateway_bff.name
  }
}

resource "google_compute_region_network_endpoint_group" "web_neg" {
  name                  = "khata-web-neg"
  network_endpoint_type = "SERVERLESS"
  region                = var.region
  cloud_run {
    service = google_cloud_run_v2_service.web_frontend.name
  }
}

resource "google_compute_backend_service" "gateway_backend" {
  name                  = "khata-gateway-backend"
  protocol              = "HTTPS"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  security_policy       = var.enable_cloud_armor ? google_compute_security_policy.erp_edge_armor[0].id : null

  backend {
    group = google_compute_region_network_endpoint_group.gateway_neg.id
  }
}

resource "google_compute_backend_service" "web_backend" {
  name                  = "khata-web-backend"
  protocol              = "HTTPS"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  security_policy       = var.enable_cloud_armor ? google_compute_security_policy.erp_edge_armor[0].id : null

  backend {
    group = google_compute_region_network_endpoint_group.web_neg.id
  }
}

resource "google_compute_backend_bucket" "media_cdn_backend" {
  name        = "khata-media-cdn-backend"
  description = "Cloud CDN backend bucket for client shop/office photos and inventory item images"
  bucket_name = google_storage_bucket.media_cdn.name
  enable_cdn  = true

  cdn_policy {
    cache_mode       = "CACHE_ALL_STATIC"
    client_ttl       = 86400
    default_ttl      = 86400
    max_ttl          = 31536000
    negative_caching = true
  }
}

resource "google_compute_url_map" "erp_url_map" {
  name            = "khata-erp-url-map"
  default_service = google_compute_backend_service.web_backend.id

  host_rule {
    hosts        = ["*"]
    path_matcher = "erp-routes"
  }

  path_matcher {
    name            = "erp-routes"
    default_service = google_compute_backend_service.web_backend.id

    path_rule {
      paths   = ["/api/*"]
      service = google_compute_backend_service.gateway_backend.id
    }

    path_rule {
      paths   = ["/healthz"]
      service = google_compute_backend_service.gateway_backend.id
    }

    path_rule {
      paths   = ["/media/*"]
      service = google_compute_backend_bucket.media_cdn_backend.id
    }
  }
}

resource "google_compute_managed_ssl_certificate" "erp_tls" {
  count = length(var.domain_names) > 0 ? 1 : 0
  name  = "khata-erp-managed-cert"
  managed {
    domains = var.domain_names
  }
}

resource "google_compute_target_https_proxy" "erp_https_proxy" {
  count            = length(var.domain_names) > 0 ? 1 : 0
  name             = "khata-erp-https-proxy"
  url_map          = google_compute_url_map.erp_url_map.id
  ssl_certificates = [google_compute_managed_ssl_certificate.erp_tls[0].id]
}

resource "google_compute_global_forwarding_rule" "erp_https_rule" {
  count                 = length(var.domain_names) > 0 ? 1 : 0
  name                  = "khata-erp-https-fw"
  target                = google_compute_target_https_proxy.erp_https_proxy[0].id
  port_range            = "443"
  ip_protocol           = "TCP"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  ip_address            = google_compute_global_address.erp_anycast_ip.id
}

resource "google_compute_url_map" "erp_http_redirect" {
  count = length(var.domain_names) > 0 ? 1 : 0
  name  = "khata-erp-http-redirect"
  default_url_redirect {
    https_redirect         = true
    redirect_response_code = "MOVED_PERMANENTLY_DEFAULT"
    strip_query            = false
  }
}

resource "google_compute_target_http_proxy" "erp_http_proxy" {
  name    = "khata-erp-http-proxy"
  url_map = length(var.domain_names) > 0 ? google_compute_url_map.erp_http_redirect[0].id : google_compute_url_map.erp_url_map.id
}

resource "google_compute_global_forwarding_rule" "erp_http_rule" {
  name                  = "khata-erp-http-fw"
  target                = google_compute_target_http_proxy.erp_http_proxy.id
  port_range            = "80"
  ip_protocol           = "TCP"
  load_balancing_scheme = "EXTERNAL_MANAGED"
  ip_address            = google_compute_global_address.erp_anycast_ip.id
}
