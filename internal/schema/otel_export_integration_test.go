package schema

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	otelexportapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/otelexport"
)

const metricsIntegrationJSON = `{
  "id": "ffffffff-aaaa-1414-eeee-000000000001",
  "name": "datadog-metrics",
  "kind": "datadog",
  "signal": "metrics",
  "destination": {
    "endpoint": "https://otlp.datadoghq.com/v1/metrics",
    "headers": {"X-Source": "capella"},
    "credential": {"headerName": "dd-api-key", "secretLast4": "7f2a"}
  },
  "targets": [{"clusterId": "ffffffff-aaaa-1414-eeee-000000000003", "services": ["data", "query"]}],
  "tags": {"env": "prod"},
  "metrics": [
    {"service": "data", "all": true},
    {"service": "query", "metricNames": ["n1ql_requests", "n1ql_errors"]}
  ],
  "metricsAsOf": "8.0.2",
  "enabled": true,
  "connectionStatus": "healthy",
  "audit": {
    "createdAt": "2026-11-20T10:00:00Z",
    "createdBy": "ffffffff-aaaa-1414-eeee-000000000009",
    "modifiedAt": "2026-11-21T10:00:00Z",
    "modifiedBy": "ffffffff-aaaa-1414-eeee-000000000009",
    "version": 2
  }
}`

const listedLogsIntegrationJSON = `{
  "id": "ffffffff-aaaa-1414-eeee-000000000002",
  "name": "collector-logs",
  "kind": "customEndpoint",
  "signal": "logs",
  "destination": {"endpoint": "https://collector.example.com/v1/logs"},
  "targets": [{"clusterId": "ffffffff-aaaa-1414-eeee-000000000003", "logSources": ["query", "audit"]}],
  "enabled": false,
  "connectionStatus": "failed",
  "connectionFailure": "credentialRejected",
  "audit": {
    "createdAt": "2026-11-20T10:00:00Z",
    "createdBy": "ffffffff-aaaa-1414-eeee-000000000009",
    "modifiedAt": "2026-11-20T10:00:00Z",
    "modifiedBy": "ffffffff-aaaa-1414-eeee-000000000009",
    "version": 1
  }
}`

func decodeIntegration(t *testing.T, body string) otelexportapi.GetOtelExportIntegrationResponse {
	t.Helper()

	var integration otelexportapi.GetOtelExportIntegrationResponse
	require.NoError(t, json.Unmarshal([]byte(body), &integration))

	return integration
}

func TestNewOtelExportIntegrationDataForMetrics(t *testing.T) {
	got := NewOtelExportIntegrationData(decodeIntegration(t, metricsIntegrationJSON))

	assert.Equal(t, "ffffffff-aaaa-1414-eeee-000000000001", got.Id.ValueString())
	assert.Equal(t, "datadog", got.Kind.ValueString())
	assert.Equal(t, "metrics", got.Signal.ValueString())
	assert.Equal(t, "https://otlp.datadoghq.com/v1/metrics", got.Destination.Endpoint.ValueString())
	assert.Equal(t, "capella", got.Destination.Headers["X-Source"].ValueString())
	require.NotNil(t, got.Destination)
	require.NotNil(t, got.Destination.Credential)
	assert.Equal(t, "dd-api-key", got.Destination.Credential.HeaderName.ValueString())
	assert.Equal(t, "7f2a", got.Destination.Credential.SecretLast4.ValueString())

	require.Len(t, got.Targets, 1)
	assert.Equal(t, "ffffffff-aaaa-1414-eeee-000000000003", got.Targets[0].ClusterId.ValueString())
	assert.Len(t, got.Targets[0].Services, 2)
	assert.Nil(t, got.Targets[0].LogSources, "a metrics target has no log sources")

	require.Len(t, got.Metrics, 2)
	assert.True(t, got.Metrics[0].All.ValueBool())
	assert.Nil(t, got.Metrics[0].MetricNames)
	assert.True(t, got.Metrics[1].All.IsNull(), "a named selection leaves all unset")
	assert.Equal(t, "n1ql_errors", got.Metrics[1].MetricNames[1].ValueString())

	assert.Equal(t, "prod", got.Tags["env"].ValueString())
	assert.Equal(t, "8.0.2", got.MetricsAsOf.ValueString())
	assert.True(t, got.Enabled.ValueBool())
	assert.Equal(t, "healthy", got.ConnectionStatus.ValueString())
	assert.True(t, got.ConnectionFailure.IsNull())
	assert.Equal(t, "2026-11-21T10:00:00Z", got.Audit.ModifiedAt.ValueString())
	assert.Equal(t, int64(2), got.Audit.Version.ValueInt64())
}

func TestNewOtelExportIntegrationDataForAListedLogsIntegration(t *testing.T) {
	got := NewOtelExportIntegrationData(decodeIntegration(t, listedLogsIntegrationJSON))

	assert.Equal(t, "logs", got.Signal.ValueString())
	assert.Nil(t, got.Destination.Credential, "a list response has no credential")
	assert.Nil(t, got.Destination.Headers)
	assert.Nil(t, got.Tags)
	assert.Nil(t, got.Metrics)
	assert.True(t, got.MetricsAsOf.IsNull())
	assert.Nil(t, got.Targets[0].Services)
	assert.Equal(t, "audit", got.Targets[0].LogSources[1].ValueString())
	assert.False(t, got.Enabled.ValueBool())
	assert.Equal(t, "credentialRejected", got.ConnectionFailure.ValueString())
}
