data "couchbase-capella_otel_export_integrations" "existing_integrations" {
  organization_id = "<organization_id>"
  project_id      = "<project_id>"
  signal          = "metrics"
}
