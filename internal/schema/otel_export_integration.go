package schema

import (
	"github.com/hashicorp/terraform-plugin-framework/types"

	otelexportapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/otelexport"
)

// OtelExportIntegration is the Terraform data source model for one OpenTelemetry export integration.
type OtelExportIntegration struct {
	OrganizationId types.String `tfsdk:"organization_id"`
	ProjectId      types.String `tfsdk:"project_id"`
	OtelExportIntegrationData
}

// OtelExportIntegrations is the Terraform data source model for the OpenTelemetry export
// integrations in a project. Signal is an optional filter.
type OtelExportIntegrations struct {
	OrganizationId types.String                `tfsdk:"organization_id"`
	ProjectId      types.String                `tfsdk:"project_id"`
	Signal         types.String                `tfsdk:"signal"`
	Data           []OtelExportIntegrationData `tfsdk:"data"`
}

// OtelExportIntegrationData is the read-only view of an integration shared by both data sources.
// The nested objects are pointers because the single integration data source reads its
// configuration into this model, where every computed attribute is null.
type OtelExportIntegrationData struct {
	Id                types.String                    `tfsdk:"id"`
	Name              types.String                    `tfsdk:"name"`
	Kind              types.String                    `tfsdk:"kind"`
	Signal            types.String                    `tfsdk:"signal"`
	Destination       *OtelExportDestinationData      `tfsdk:"destination"`
	Targets           []OtelExportTargetData          `tfsdk:"targets"`
	Tags              map[string]types.String         `tfsdk:"tags"`
	Metrics           []OtelExportMetricSelectionData `tfsdk:"metrics"`
	Redaction         *OtelExportRedaction            `tfsdk:"redaction"`
	MetricsAsOf       types.String                    `tfsdk:"metrics_as_of"`
	Enabled           types.Bool                      `tfsdk:"enabled"`
	ConnectionStatus  types.String                    `tfsdk:"connection_status"`
	ConnectionFailure types.String                    `tfsdk:"connection_failure"`
	Audit             *CouchbaseAuditData             `tfsdk:"audit"`
}

// OtelExportDestinationData is where an integration sends telemetry. Credential is null on a
// list, which does not read the secret store.
type OtelExportDestinationData struct {
	Endpoint   types.String              `tfsdk:"endpoint"`
	Headers    map[string]types.String   `tfsdk:"headers"`
	Credential *OtelExportCredentialData `tfsdk:"credential"`
}

// OtelExportCredentialData is the stored credential without its secret.
type OtelExportCredentialData struct {
	HeaderName  types.String `tfsdk:"header_name"`
	SecretLast4 types.String `tfsdk:"secret_last4"`
}

// OtelExportTargetData is one cluster an integration collects from.
type OtelExportTargetData struct {
	ClusterId  types.String   `tfsdk:"cluster_id"`
	Services   []types.String `tfsdk:"services"`
	LogSources []types.String `tfsdk:"log_sources"`
}

// OtelExportMetricSelectionData is the metrics exported for one service.
type OtelExportMetricSelectionData struct {
	Service     types.String   `tfsdk:"service"`
	All         types.Bool     `tfsdk:"all"`
	MetricNames []types.String `tfsdk:"metric_names"`
}

// NewOtelExportIntegrationData converts an integration from the API into its Terraform model.
func NewOtelExportIntegrationData(integration otelexportapi.GetOtelExportIntegrationResponse) OtelExportIntegrationData {
	destination := OtelExportDestinationData{
		Endpoint: types.StringValue(integration.Destination.Endpoint),
		Headers:  stringMapValues(integration.Destination.Headers),
	}
	if c := integration.Destination.Credential; c != nil {
		destination.Credential = &OtelExportCredentialData{
			HeaderName:  types.StringValue(c.HeaderName),
			SecretLast4: types.StringValue(c.SecretLast4),
		}
	}

	var targets []OtelExportTargetData
	for _, t := range integration.Targets {
		targets = append(targets, OtelExportTargetData{
			ClusterId:  types.StringValue(t.ClusterId),
			Services:   stringValues(t.Services),
			LogSources: stringValues(t.LogSources),
		})
	}

	var metrics []OtelExportMetricSelectionData
	for _, m := range integration.Metrics {
		metrics = append(metrics, OtelExportMetricSelectionData{
			Service:     types.StringValue(m.Service),
			All:         types.BoolPointerValue(m.All),
			MetricNames: stringValues(m.MetricNames),
		})
	}

	audit := NewCouchbaseAuditDataRFC3339(integration.Audit)

	return OtelExportIntegrationData{
		Id:                types.StringValue(integration.Id),
		Name:              types.StringValue(integration.Name),
		Kind:              types.StringValue(integration.Kind),
		Signal:            types.StringValue(integration.Signal),
		Destination:       &destination,
		Targets:           targets,
		Tags:              stringMapValues(integration.Tags),
		Metrics:           metrics,
		Redaction:         NewOtelExportRedaction(integration.Redaction),
		MetricsAsOf:       types.StringPointerValue(integration.MetricsAsOf),
		Enabled:           types.BoolValue(integration.Enabled),
		ConnectionStatus:  types.StringValue(integration.ConnectionStatus),
		ConnectionFailure: types.StringPointerValue(integration.ConnectionFailure),
		Audit:             &audit,
	}
}

// stringValues returns nil, a null list, for an empty slice.
func stringValues(values []string) []types.String {
	if len(values) == 0 {
		return nil
	}

	out := make([]types.String, 0, len(values))
	for _, v := range values {
		out = append(out, types.StringValue(v))
	}

	return out
}

// stringMapValues returns nil, a null map, for an empty map.
func stringMapValues(values map[string]string) map[string]types.String {
	if len(values) == 0 {
		return nil
	}

	out := make(map[string]types.String, len(values))
	for k, v := range values {
		out[k] = types.StringValue(v)
	}

	return out
}
