package datasources_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/stretchr/testify/assert"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/provider"
)

const (
	otelTestOrganizationId = "ffffffff-aaaa-1414-eeee-000000000000"
	otelTestProjectId      = "ffffffff-aaaa-1414-eeee-000000000002"
	otelTestMetricsId      = "ffffffff-aaaa-1414-eeee-000000000001"
	otelTestLogsId         = "ffffffff-aaaa-1414-eeee-000000000004"
)

const otelTestAudit = `{"createdAt":"2026-11-20T10:00:00Z","createdBy":"someone","modifiedAt":"2026-11-21T10:00:00Z","modifiedBy":"someone","version":2}`

var (
	otelTestMetricsIntegration = `{"id":"` + otelTestMetricsId + `","name":"datadog-metrics","kind":"datadog","signal":"metrics",
"destination":{"endpoint":"https://otlp.datadoghq.com/v1/metrics","headers":{"X-Source":"capella"}%s},
"targets":[{"clusterId":"ffffffff-aaaa-1414-eeee-000000000003","services":["data","query"]}],
"tags":{"env":"prod"},
"metrics":[{"service":"data","all":true},{"service":"query","metricNames":["n1ql_requests"]}],
"metricsAsOf":"8.0.2","enabled":true,"connectionStatus":"healthy","audit":` + otelTestAudit + `}`

	otelTestLogsIntegration = `{"id":"` + otelTestLogsId + `","name":"collector-logs","kind":"customEndpoint","signal":"logs",
"destination":{"endpoint":"https://collector.example.com/v1/logs"},
"targets":[{"clusterId":"ffffffff-aaaa-1414-eeee-000000000003","logSources":["query","audit"]}],
"redaction":{"policy":{"redactQueryText":true,"redactDocumentKeys":false,"redactUserNames":true}},
"enabled":false,"connectionStatus":"failed","connectionFailure":"credentialRejected","audit":` + otelTestAudit + `}`
)

// otelExportStub is a fake v4 OpenTelemetry export API. A get returns the credential without its
// secret; a list leaves the credential out, as the real endpoint does.
type otelExportStub struct {
	mu      sync.Mutex
	queries []string
}

func (s *otelExportStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	base := fmt.Sprintf("/v4/organizations/%s/projects/%s/otelExportIntegrations", otelTestOrganizationId, otelTestProjectId)
	w.Header().Set("Content-Type", "application/json")

	switch {
	case r.Method == http.MethodGet && r.URL.Path == base+"/"+otelTestMetricsId:
		_, _ = fmt.Fprintf(w, otelTestMetricsIntegration, `,"credential":{"headerName":"dd-api-key","secretLast4":"7f2a"}`)
	case r.Method == http.MethodGet && r.URL.Path == base+"/"+otelTestLogsId:
		_, _ = w.Write([]byte(otelTestLogsIntegration))
	case r.Method == http.MethodGet && r.URL.Path == base:
		s.queries = append(s.queries, r.URL.RawQuery)
		var items []string
		signal := r.URL.Query().Get("signal")
		if signal == "" || signal == "metrics" {
			items = append(items, fmt.Sprintf(otelTestMetricsIntegration, ""))
		}
		if signal == "" || signal == "logs" {
			items = append(items, otelTestLogsIntegration)
		}
		_, _ = fmt.Fprintf(w, `{"data":[%s],"cursor":{"pages":{"page":1,"last":1,"perPage":25,"totalItems":%d},"hrefs":{}}}`,
			strings.Join(items, ","), len(items))
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"httpStatusCode":404,"message":"not found"}`))
	}
}

func otelExportProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"couchbase-capella": providerserver.NewProtocol6WithError(provider.New()()),
	}
}

func otelExportProviderConfig(host string) string {
	return fmt.Sprintf(`
provider "couchbase-capella" {
  host                 = %q
  authentication_token = "test-token"
}
`, host)
}

// TestOtelExportDataSourcesAgainstAFakeAPI runs Terraform against the fake API and checks both
// data sources end to end: the request each one sends and the state it stores.
func TestOtelExportDataSourcesAgainstAFakeAPI(t *testing.T) {
	stub := &otelExportStub{}
	server := httptest.NewServer(stub)
	defer server.Close()

	const single = "data.couchbase-capella_otel_export_integration.one"
	const logsOne = "data.couchbase-capella_otel_export_integration.logs_one"
	const all = "data.couchbase-capella_otel_export_integrations.all"
	const logs = "data.couchbase-capella_otel_export_integrations.logs"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: otelExportProviderFactories(),
		Steps: []resource.TestStep{{
			Config: otelExportProviderConfig(server.URL) + fmt.Sprintf(`
data "couchbase-capella_otel_export_integration" "one" {
  organization_id = %[1]q
  project_id      = %[2]q
  id              = %[3]q
}

data "couchbase-capella_otel_export_integration" "logs_one" {
  organization_id = %[1]q
  project_id      = %[2]q
  id              = %[4]q
}

data "couchbase-capella_otel_export_integrations" "all" {
  organization_id = %[1]q
  project_id      = %[2]q
}

data "couchbase-capella_otel_export_integrations" "logs" {
  organization_id = %[1]q
  project_id      = %[2]q
  signal          = "logs"
}
`, otelTestOrganizationId, otelTestProjectId, otelTestMetricsId, otelTestLogsId),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(single, "name", "datadog-metrics"),
				resource.TestCheckResourceAttr(single, "kind", "datadog"),
				resource.TestCheckResourceAttr(single, "signal", "metrics"),
				resource.TestCheckResourceAttr(single, "destination.endpoint", "https://otlp.datadoghq.com/v1/metrics"),
				resource.TestCheckResourceAttr(single, "destination.headers.X-Source", "capella"),
				resource.TestCheckResourceAttr(single, "destination.credential.header_name", "dd-api-key"),
				resource.TestCheckResourceAttr(single, "destination.credential.secret_last4", "7f2a"),
				resource.TestCheckResourceAttr(single, "targets.0.services.#", "2"),
				resource.TestCheckNoResourceAttr(single, "targets.0.log_sources"),
				resource.TestCheckResourceAttr(single, "metrics.0.all", "true"),
				resource.TestCheckResourceAttr(single, "metrics.1.metric_names.0", "n1ql_requests"),
				resource.TestCheckResourceAttr(single, "tags.env", "prod"),
				resource.TestCheckResourceAttr(single, "metrics_as_of", "8.0.2"),
				resource.TestCheckResourceAttr(single, "enabled", "true"),
				resource.TestCheckResourceAttr(single, "connection_status", "healthy"),
				resource.TestCheckResourceAttr(single, "audit.version", "2"),
				resource.TestCheckNoResourceAttr(single, "redaction"),

				resource.TestCheckResourceAttr(logsOne, "signal", "logs"),
				resource.TestCheckResourceAttr(logsOne, "redaction.policy.redact_query_text", "true"),
				resource.TestCheckResourceAttr(logsOne, "redaction.policy.redact_document_keys", "false"),
				resource.TestCheckResourceAttr(logsOne, "redaction.policy.redact_user_names", "true"),

				resource.TestCheckResourceAttr(all, "data.#", "2"),
				resource.TestCheckNoResourceAttr(all, "data.0.destination.credential"),
				resource.TestCheckResourceAttr(all, "data.1.signal", "logs"),
				resource.TestCheckResourceAttr(all, "data.1.connection_failure", "credentialRejected"),
				resource.TestCheckResourceAttr(all, "data.1.targets.0.log_sources.1", "audit"),
				resource.TestCheckNoResourceAttr(all, "data.0.redaction"),
				resource.TestCheckResourceAttr(all, "data.1.redaction.policy.redact_query_text", "true"),
				resource.TestCheckResourceAttr(all, "data.1.redaction.policy.redact_document_keys", "false"),
				resource.TestCheckResourceAttr(all, "data.1.redaction.policy.redact_user_names", "true"),

				resource.TestCheckResourceAttr(logs, "data.#", "1"),
				resource.TestCheckResourceAttr(logs, "data.0.id", otelTestLogsId),
				resource.TestCheckResourceAttr(logs, "data.0.redaction.policy.redact_document_keys", "false"),
			),
		}},
	})

	for _, q := range stub.queries {
		if strings.Contains(q, "signal=") {
			assert.Contains(t, q, "signal=logs")
		}
	}
	assert.Contains(t, strings.Join(stub.queries, " "), "signal=logs", "the logs data source sends its signal filter")
}
