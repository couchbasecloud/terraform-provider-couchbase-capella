resource "couchbase-capella_otel_metrics_export" "datadog" {
  organization_id = "<organization_id>"
  project_id      = "<project_id>"
  name            = "datadog-metrics"
  kind            = "datadog"

  destination = {
    endpoint = "https://otlp.datadoghq.com/v1/metrics"
    credential = {
      secret = "<datadog_api_key>"
    }
  }

  targets = [
    {
      cluster_id = "<cluster_id>"
      services   = ["data", "query"]
    }
  ]

  metrics = [
    { service = "data", all = true },
    { service = "query", metric_names = ["n1ql_requests", "n1ql_errors"] },
  ]

  tags = {
    env = "prod"
  }
}
