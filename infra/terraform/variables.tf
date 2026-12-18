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
