output "otel_export_integrations" {
  value = data.couchbase-capella_otel_export_integrations.existing_integrations
}

data "couchbase-capella_otel_export_integrations" "existing_integrations" {
  organization_id = var.organization_id
  project_id      = var.project_id
  signal          = var.otel_export_signal
}
