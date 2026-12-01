package otelexport

import "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"

// GetOtelExportIntegrationResponse is an OpenTelemetry export integration as returned by the
// get and list endpoints. It never carries the credential's secret.
type GetOtelExportIntegrationResponse struct {
	Id          string              `json:"id"`
	Name        string              `json:"name"`
	Kind        string              `json:"kind"`
	Signal      string              `json:"signal"`
	Destination DestinationResponse `json:"destination"`
	Targets     []ExportTarget      `json:"targets"`
	Tags        map[string]string   `json:"tags,omitempty"`
	Metrics     []MetricSelection   `json:"metrics,omitempty"`
	MetricsAsOf *string             `json:"metricsAsOf,omitempty"`
	Enabled     bool                `json:"enabled"`

	// ConnectionStatus is what the data plane nodes report the export pipeline doing.
	ConnectionStatus  string                 `json:"connectionStatus"`
	ConnectionFailure *string                `json:"connectionFailure,omitempty"`
	Audit             api.CouchbaseAuditData `json:"audit"`
}

// DestinationResponse is where an integration sends telemetry.
type DestinationResponse struct {
	Endpoint string            `json:"endpoint"`
	Headers  map[string]string `json:"headers,omitempty"`

	// Credential is absent on a list response, which does not read the secret store.
	Credential *CredentialResponse `json:"credential,omitempty"`
}

// CredentialResponse is the stored credential without its secret.
type CredentialResponse struct {
	HeaderName  string `json:"headerName,omitempty"`
	SecretLast4 string `json:"secretLast4,omitempty"`
}

// ExportTarget is one cluster an integration collects from. Services applies to a metrics
// integration and LogSources to a logs integration.
type ExportTarget struct {
	ClusterId  string   `json:"clusterId"`
	Services   []string `json:"services,omitempty"`
	LogSources []string `json:"logSources,omitempty"`
}

// MetricSelection is the metrics exported for one service: every metric it emits, or a named list.
type MetricSelection struct {
	Service     string   `json:"service"`
	All         *bool    `json:"all,omitempty"`
	MetricNames []string `json:"metricNames,omitempty"`
}
