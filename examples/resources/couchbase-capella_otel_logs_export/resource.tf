resource "couchbase-capella_otel_logs_export" "datadog" {
  organization_id = "<organization_id>"
  project_id      = "<project_id>"
  name            = "datadog-logs"
  kind            = "datadog"

  destination = {
    endpoint = "https://otlp.datadoghq.com/v1/logs"
    credential = {
      secret = "<datadog_api_key>"
    }
  }

  targets = [
    {
      cluster_id  = "<cluster_id>"
      log_sources = ["query", "audit"]
    }
  ]

  redaction = {
    policy = {
      redact_query_text    = true
      redact_document_keys = true
      redact_user_names    = true
    }
  }

  tags = {
    env = "prod"
  }
}
