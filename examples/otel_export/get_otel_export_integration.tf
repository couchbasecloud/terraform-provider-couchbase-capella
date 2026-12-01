output "otel_export_integration" {
  value = data.couchbase-capella_otel_export_integration.existing_integration
}

data "couchbase-capella_otel_export_integration" "existing_integration" {
  organization_id = var.organization_id
  project_id      = var.project_id
  id              = var.otel_export_integration_id
}
