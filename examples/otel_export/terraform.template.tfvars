auth_token                 = "<v4-api-key-secret>"
organization_id            = "<organization_id>"
project_id                 = "<project_id>"
otel_export_integration_id = "<otel_export_integration_id>"

# Optional: list only metrics or only logs integrations.
# otel_export_signal = "metrics"

cluster_id         = "<cluster_id>"
otel_export_secret = "<datadog_api_key>"

otel_metrics_export = {
  name     = "datadog-metrics"
  kind     = "datadog"
  endpoint = "https://otlp.datadoghq.com/v1/metrics"
  services = ["data", "query"]
  tags     = { env = "dev" }
}

otel_logs_export = {
  name        = "datadog-logs"
  kind        = "datadog"
  endpoint    = "https://otlp.datadoghq.com/v1/logs"
  log_sources = ["query", "audit"]
  redaction = {
    redact_query_text    = true
    redact_document_keys = true
    redact_user_names    = true
  }
  tags = { env = "dev" }
}
