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

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// otelLogsStub is a fake v4 OpenTelemetry export API holding one logs integration. Like the real
// API it keeps the secret apart, returns only its last four characters, leaves empty maps out
// and returns every redaction flag.
type otelLogsStub struct {
	mu          sync.Mutex
	integration map[string]any
	secret      string
	requests    []string
	puts        []map[string]any
}

func (s *otelLogsStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	case r.Method == http.MethodPost && r.URL.Path == base+"/logs":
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

func (s *otelLogsStub) store(body map[string]any) {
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

func (s *otelLogsStub) response() map[string]any {
	out := map[string]any{
		"id": otelMetricsId, "signal": "logs", "connectionStatus": "healthy",
		"audit": map[string]any{"createdAt": "2026-12-03T10:00:00Z", "createdBy": "someone", "modifiedAt": "2026-12-03T10:00:00Z", "modifiedBy": "someone", "version": 1},
	}
	for k, v := range s.integration {
		out[k] = v
	}

	return out
}

func otelLogsConfig(host, name, logSources, redaction, extra string, enabled bool) string {
	return fmt.Sprintf(`
provider "couchbase-capella" {
  host                 = %[1]q
  authentication_token = "test-token"
}

resource "couchbase-capella_otel_logs_export" "dd" {
  organization_id = %[2]q
  project_id      = %[3]q
  name            = %[4]q
  kind            = "datadog"
  enabled         = %[8]t

  destination = {
    endpoint   = "https://otlp.datadoghq.com/v1/logs"
    credential = { secret = "abcdef1234567890" }
  }

  targets = [{ cluster_id = %[5]q, log_sources = %[6]s }]

  redaction = { policy = { %[7]s } }
  %[9]s
}
`, host, otelMetricsOrgId, otelMetricsProjectId, name, otelMetricsClusterId, logSources, redaction, enabled, extra)
}

const allRedacted = `redact_query_text = true, redact_document_keys = true, redact_user_names = true`

// TestOtelLogsExportAgainstAFakeAPI runs Terraform against the fake API through create, update,
// import and delete, and checks both the state and the requests sent.
func TestOtelLogsExportAgainstAFakeAPI(t *testing.T) {
	stub := &otelLogsStub{}
	server := httptest.NewServer(stub)
	defer server.Close()

	const res = "couchbase-capella_otel_logs_export.dd"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: otelMetricsProviderFactories(),
		Steps: []resource.TestStep{
			{
				// Created disabled: the API creates enabled, so the provider disables it after.
				Config: otelLogsConfig(server.URL, "dd-logs", `["query", "audit"]`, allRedacted, `tags = { env = "prod" }`, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "id", otelMetricsId),
					resource.TestCheckResourceAttr(res, "enabled", "false"),
					resource.TestCheckResourceAttr(res, "destination.credential.header_name", "dd-api-key"),
					resource.TestCheckResourceAttr(res, "destination.credential.secret_last4", "7890"),
					resource.TestCheckResourceAttr(res, "targets.0.log_sources.#", "2"),
					resource.TestCheckResourceAttr(res, "redaction.policy.redact_query_text", "true"),
					resource.TestCheckResourceAttr(res, "redaction.policy.redact_document_keys", "true"),
					resource.TestCheckResourceAttr(res, "redaction.policy.redact_user_names", "true"),
					resource.TestCheckResourceAttr(res, "tags.env", "prod"),
					resource.TestCheckResourceAttr(res, "audit.created_at", "2026-12-03T10:00:00Z"),
				),
			},
			{
				// Query text no longer redacted, a log source added, tags removed, enabled.
				Config: otelLogsConfig(server.URL, "dd-logs", `["query", "audit", "http"]`,
					`redact_query_text = false, redact_document_keys = true, redact_user_names = true`, "", true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckResourceAttr(res, "targets.0.log_sources.#", "3"),
					resource.TestCheckResourceAttr(res, "redaction.policy.redact_query_text", "false"),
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

	require.Contains(t, stub.requests, "POST /logs")
	require.Contains(t, stub.requests, "DELETE /"+otelMetricsId)

	puts := stub.puts
	require.Len(t, puts, 2, "one update to disable after create, one for the change")
	assert.Equal(t, false, puts[0]["enabled"])
	assert.Equal(t, map[string]any{}, puts[1]["tags"], "removing tags sends an empty map")

	redaction, ok := puts[1]["redaction"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{"redactQueryText": false, "redactDocumentKeys": true, "redactUserNames": true},
		redaction["policy"], "every flag is sent, false included")
}

// A logs export without a full redaction policy, or with no or unknown log sources, is refused
// at plan time, before any request is sent.
func TestOtelLogsExportRefusesAnIncompleteConfiguration(t *testing.T) {
	stub := &otelLogsStub{}
	server := httptest.NewServer(stub)
	defer server.Close()

	for name, tc := range map[string]struct {
		logSources, redaction string
		err                   *regexp.Regexp
	}{
		"a redaction flag left out": {
			logSources: `["audit"]`,
			redaction:  `redact_query_text = true, redact_document_keys = true`,
			err:        regexp.MustCompile(`(?s)redact_user_names.*required`),
		},
		"no log sources": {
			logSources: `[]`,
			redaction:  allRedacted,
			err:        regexp.MustCompile(`(?s)set must contain at least 1 elements`),
		},
		"an unknown log source": {
			logSources: `["cluster_manager"]`,
			redaction:  allRedacted,
			err:        regexp.MustCompile(`(?s)value must be one\s+of`),
		},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: otelMetricsProviderFactories(),
				Steps: []resource.TestStep{{
					Config:      otelLogsConfig(server.URL, "dd-logs", tc.logSources, tc.redaction, "", true),
					ExpectError: tc.err,
				}},
			})
		})
	}

	assert.Empty(t, stub.requests, "an incomplete configuration is refused before any request is sent")
}
