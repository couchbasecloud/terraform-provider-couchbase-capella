# Audit logging must be enabled on the App Service before audit log streaming is configured.
resource "couchbase-capella_app_service_audit_logging" "new_app_service_audit_logging" {
  organization_id = "<organization_id>"
  project_id      = "<project_id>"
  cluster_id      = "<cluster_id>"
  app_service_id  = "<app_service_id>"
}

resource "couchbase-capella_app_service_audit_log_streaming" "new_app_service_audit_log_streaming" {
  organization_id = "<organization_id>"
  project_id      = "<project_id>"
  cluster_id      = "<cluster_id>"
  app_service_id  = "<app_service_id>"

  streaming_enabled      = true
  output_type            = "datadog"
  disabled_app_endpoints = ["<app_endpoint_name>"]

  credentials = {
    datadog = {
      url     = "<datadog_url>"
      api_key = "<datadog_api_key>"
    }
  }

  # Terraform enables audit logging first. On destroy, Terraform removes audit log streaming first.
  depends_on = [couchbase-capella_app_service_audit_logging.new_app_service_audit_logging]
}
