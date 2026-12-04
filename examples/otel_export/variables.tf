variable "organization_id" {
  description = "Capella Organization ID"
}

variable "project_id" {
  description = "Capella Project ID"
}

variable "auth_token" {
  description = "Authentication API Key"
  sensitive   = true
}

variable "otel_export_integration_id" {
  description = "ID of the OpenTelemetry export integration to read"
}

variable "otel_export_signal" {
  description = "Lists only integrations carrying this signal: metrics or logs. Leave null to list all."
  type        = string
  default     = null
}
