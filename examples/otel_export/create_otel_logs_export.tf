output "new_otel_logs_export" {
  value     = couchbase-capella_otel_logs_export.new_otel_logs_export
  sensitive = true
}

output "otel_logs_export_id" {
  value = couchbase-capella_otel_logs_export.new_otel_logs_export.id
}

resource "couchbase-capella_otel_logs_export" "new_otel_logs_export" {
  organization_id = var.organization_id
  project_id      = var.project_id
  name            = var.otel_logs_export.name
  kind            = var.otel_logs_export.kind
  enabled         = var.otel_logs_export.enabled

  destination = {
    endpoint = var.otel_logs_export.endpoint
    credential = {
      secret = var.otel_export_secret
    }
  }

  targets = [
    {
      cluster_id  = var.cluster_id
      log_sources = var.otel_logs_export.log_sources
    }
  ]

  redaction = {
    policy = var.otel_logs_export.redaction
  }

  tags = var.otel_logs_export.tags
}
