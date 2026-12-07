output "new_otel_metrics_export" {
  value     = couchbase-capella_otel_metrics_export.new_otel_metrics_export
  sensitive = true
}

output "otel_metrics_export_id" {
  value = couchbase-capella_otel_metrics_export.new_otel_metrics_export.id
}

resource "couchbase-capella_otel_metrics_export" "new_otel_metrics_export" {
  organization_id = var.organization_id
  project_id      = var.project_id
  name            = var.otel_metrics_export.name
  kind            = var.otel_metrics_export.kind
  enabled         = var.otel_metrics_export.enabled

  destination = {
    endpoint = var.otel_metrics_export.endpoint
    credential = {
      secret = var.otel_export_secret
    }
  }

  targets = [
    {
      cluster_id = var.cluster_id
      services   = var.otel_metrics_export.services
    }
  ]

  metrics = [for service in var.otel_metrics_export.services : { service = service, all = true }]

  tags = var.otel_metrics_export.tags
}
