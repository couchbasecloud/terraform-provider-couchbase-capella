package resources_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/provider"
)

const (
	otelMetricsOrgId     = "ffffffff-aaaa-1414-eeee-000000000000"
	otelMetricsProjectId = "ffffffff-aaaa-1414-eeee-000000000002"
	otelMetricsClusterId = "ffffffff-aaaa-1414-eeee-000000000003"
	otelMetricsId        = "ffffffff-aaaa-1414-eeee-000000000001"
)

// otelMetricsStub is a fake v4 OpenTelemetry export API holding one metrics integration. It
// stores what create and update send and returns it the way the real API does: without the
// secret, with the last four characters of it, and with empty maps left out.
type otelMetricsStub struct {
	mu          sync.Mutex
	integration map[string]any
	secret      string
	requests    []string
	puts        []map[string]any
}

func (s *otelMetricsStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	base := fmt.Sprintf("/v4/organizations/%s/projects/%s/otelExportIntegrations", otelMetricsOrgId, otelMetricsProjectId)
	s.requests = append(s.requests, r.Method+" "+strings.TrimPrefix(r.URL.Path, base))
	w.Header().Set("Content-Type", "application/json")

	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	if r.Method == http.MethodPut {
		var sent map[string]any
		_ = json.Unmarshal(raw, &sent)
		s.puts = append(s.puts, sent)
	}

	switch {
	case r.Method == http.MethodPost && r.URL.Path == base+"/metrics":
		s.integration = body
		s.integration["enabled"] = true
		s.store(body)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"id":%q}`, otelMetricsId)
	case r.Method == http.MethodPut && r.URL.Path == base+"/"+otelMetricsId && s.integration != nil:
		for k, v := range body {
			s.integration[k] = v
		}
		s.store(body)
		_ = json.NewEncoder(w).Encode(s.response())
	case r.Method == http.MethodGet && r.URL.Path == base+"/"+otelMetricsId && s.integration != nil:
		_ = json.NewEncoder(w).Encode(s.response())
	case r.Method == http.MethodDelete && r.URL.Path == base+"/"+otelMetricsId && s.integration != nil:
		s.integration = nil
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":404,"httpStatusCode":404,"message":"not found"}`))
	}
}

// store moves the credential out of the integration the way the API does: the secret is kept
// apart and only its last four characters and header name are returned.
func (s *otelMetricsStub) store(body map[string]any) {
	destination, _ := body["destination"].(map[string]any)
	credential, _ := destination["credential"].(map[string]any)
	if secret, ok := credential["secret"].(string); ok {
		s.secret = secret
	}
	header, _ := credential["headerName"].(string)
	if header == "" {
		header = "dd-api-key"
	}
	destination["credential"] = map[string]any{"headerName": header, "secretLast4": s.secret[len(s.secret)-4:]}
	if headers, _ := destination["headers"].(map[string]any); len(headers) == 0 {
		delete(destination, "headers")
	}
	if tags, _ := body["tags"].(map[string]any); len(tags) == 0 {
		delete(s.integration, "tags")
	}
}

func (s *otelMetricsStub) response() map[string]any {
	out := map[string]any{
		"id": otelMetricsId, "signal": "metrics", "connectionStatus": "healthy", "metricsAsOf": "8.0.2",
		"audit": map[string]any{"createdAt": "2026-12-03T10:00:00Z", "createdBy": "someone", "modifiedAt": "2026-12-03T10:00:00Z", "modifiedBy": "someone", "version": 1},
	}
	for k, v := range s.integration {
		out[k] = v
	}
	// The API always returns all, true or false.
	if metrics, ok := out["metrics"].([]any); ok {
		for _, m := range metrics {
			selection, _ := m.(map[string]any)
			if _, ok := selection["all"]; !ok {
				selection["all"] = false
			}
		}
	}

	return out
}

func otelMetricsProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"couchbase-capella": providerserver.NewProtocol6WithError(provider.New()()),
	}
}

func otelMetricsConfig(host, name, extra string, enabled bool) string {
	return fmt.Sprintf(`
provider "couchbase-capella" {
  host                 = %[1]q
  authentication_token = "test-token"
}

resource "couchbase-capella_otel_metrics_export" "dd" {
  organization_id = %[2]q
  project_id      = %[3]q
  name            = %[4]q
  kind            = "datadog"
  enabled         = %[6]t

  destination = {
    endpoint   = "https://otlp.datadoghq.com/v1/metrics"
    credential = { secret = "abcdef1234567890" }
  }

  targets = [{ cluster_id = %[5]q, services = ["query", "data"] }]

  metrics = [
    { service = "data", all = true },
    { service = "query", metric_names = ["n1ql_requests", "n1ql_errors"] },
  ]
  %[7]s
}
`, host, otelMetricsOrgId, otelMetricsProjectId, name, otelMetricsClusterId, enabled, extra)
}

// TestOtelMetricsExportAgainstAFakeAPI runs Terraform against the fake API through create,
// update, import and delete, and checks both the state and the requests sent.
func TestOtelMetricsExportAgainstAFakeAPI(t *testing.T) {
	stub := &otelMetricsStub{}
	server := httptest.NewServer(stub)
	defer server.Close()

	const res = "couchbase-capella_otel_metrics_export.dd"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: otelMetricsProviderFactories(),
		Steps: []resource.TestStep{
			{
				// Created disabled: the API creates enabled, so the provider disables it after.
				Config: otelMetricsConfig(server.URL, "dd-metrics", `tags = { env = "prod" }`, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", otelMetricsId),
					resource.TestCheckResourceAttr(res, "enabled", "false"),
					resource.TestCheckResourceAttr(res, "destination.credential.header_name", "dd-api-key"),
					resource.TestCheckResourceAttr(res, "destination.credential.secret_last4", "7890"),
					resource.TestCheckResourceAttr(res, "destination.credential.secret", "abcdef1234567890"),
					resource.TestCheckResourceAttr(res, "metrics.1.all", "false"),
					resource.TestCheckResourceAttr(res, "metrics.1.metric_names.#", "2"),
					resource.TestCheckResourceAttr(res, "tags.env", "prod"),
					resource.TestCheckResourceAttr(res, "connection_status", "healthy"),
					resource.TestCheckResourceAttr(res, "audit.version", "1"),
				),
			},
			{
				// Renamed, enabled, tags removed: the update sends an empty tags map.
				Config: otelMetricsConfig(server.URL, "dd-metrics-renamed", "", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", "dd-metrics-renamed"),
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckNoResourceAttr(res, "tags"),
				),
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return fmt.Sprintf("id=%s,organization_id=%s,project_id=%s", otelMetricsId, otelMetricsOrgId, otelMetricsProjectId), nil
				},
				// The API never returns the secret.
				ImportStateVerifyIgnore: []string{"destination.credential.secret"},
			},
		},
	})

	require.Contains(t, stub.requests, "POST /metrics")
	require.Contains(t, stub.requests, "DELETE /"+otelMetricsId)

	puts := stub.puts
	require.Len(t, puts, 2, "one update to disable after create, one for the rename")
	assert.Equal(t, false, puts[0]["enabled"])
	assert.Equal(t, map[string]any{}, puts[1]["tags"], "removing tags sends an empty map")

	destination, ok := puts[1]["destination"].(map[string]any)
	require.True(t, ok)
	credential, ok := destination["credential"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "abcdef1234567890", credential["secret"], "every update sends the secret")
}

// An explicitly empty set is refused at plan time. The API drops an empty list from its
// response, so accepting one would fail the apply with an inconsistent result.
func TestOtelMetricsExportRefusesEmptySets(t *testing.T) {
	stub := &otelMetricsStub{}
	server := httptest.NewServer(stub)
	defer server.Close()

	config := func(targets, metrics string) string {
		return fmt.Sprintf(`
provider "couchbase-capella" {
  host                 = %q
  authentication_token = "test-token"
}

resource "couchbase-capella_otel_metrics_export" "dd" {
  organization_id = %q
  project_id      = %q
  name            = "dd-metrics"
  kind            = "datadog"

  destination = {
    endpoint   = "https://otlp.datadoghq.com/v1/metrics"
    credential = { secret = "abcdef1234567890" }
  }

  targets = [%s]
  metrics = [%s]
}
`, server.URL, otelMetricsOrgId, otelMetricsProjectId, targets, metrics)
	}

	target := fmt.Sprintf(`{ cluster_id = %q, services = ["data"] }`, otelMetricsClusterId)
	emptySet := regexp.MustCompile(`(?s)set must contain at least 1 elements`)

	for name, cfg := range map[string]string{
		"empty metric_names":          config(target, `{ service = "data", metric_names = [] }`),
		"empty metric_names with all": config(target, `{ service = "data", all = true, metric_names = [] }`),
		"empty services":              config(fmt.Sprintf(`{ cluster_id = %q, services = [] }`, otelMetricsClusterId), `{ service = "data", all = true }`),
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: otelMetricsProviderFactories(),
				Steps:                    []resource.TestStep{{Config: cfg, ExpectError: emptySet}},
			})
		})
	}

	assert.Empty(t, stub.requests, "an empty set is refused before any request is sent")
}
