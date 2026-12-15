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

variable "cluster_id" {
  description = "Capella Cluster ID to export metrics or logs from"
}

variable "otel_export_secret" {
  description = "Secret the destination authenticates with, such as a Datadog API key"
  sensitive   = true
}

variable "otel_metrics_export" {
  description = "OpenTelemetry metrics export configuration"

  type = object({
    name     = string
    kind     = string
    endpoint = string
    services = list(string)
    enabled  = optional(bool, true)
    tags     = optional(map(string))
  })
}

variable "otel_logs_export" {
  description = "OpenTelemetry logs export configuration"

  type = object({
    name        = string
    kind        = string
    endpoint    = string
    log_sources = list(string)
    redaction = object({
      redact_query_text    = bool
      redact_document_keys = bool
      redact_user_names    = bool
    })
    enabled = optional(bool, true)
    tags    = optional(map(string))
  })
}
