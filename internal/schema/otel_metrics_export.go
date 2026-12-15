package schema

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	otelexportapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/otelexport"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
)

// OtelMetricsExport is the Terraform resource model for an OpenTelemetry metrics export integration.
type OtelMetricsExport struct {
	OrganizationId    types.String                    `tfsdk:"organization_id"`
	ProjectId         types.String                    `tfsdk:"project_id"`
	Id                types.String                    `tfsdk:"id"`
	Name              types.String                    `tfsdk:"name"`
	Kind              types.String                    `tfsdk:"kind"`
	Destination       *OtelExportDestination          `tfsdk:"destination"`
	Targets           []OtelMetricsExportTarget       `tfsdk:"targets"`
	Metrics           []OtelExportMetricSelectionData `tfsdk:"metrics"`
	Tags              map[string]types.String         `tfsdk:"tags"`
	Enabled           types.Bool                      `tfsdk:"enabled"`
	MetricsAsOf       types.String                    `tfsdk:"metrics_as_of"`
	ConnectionStatus  types.String                    `tfsdk:"connection_status"`
	ConnectionFailure types.String                    `tfsdk:"connection_failure"`
	Audit             types.Object                    `tfsdk:"audit"`
}

// OtelExportDestination is where an integration sends telemetry, with the secret it sends.
type OtelExportDestination struct {
	Endpoint   types.String            `tfsdk:"endpoint"`
	Headers    map[string]types.String `tfsdk:"headers"`
	Credential *OtelExportCredential   `tfsdk:"credential"`
}

// OtelExportCredential is the credential as configured. The API never returns Secret, so it is
// carried over from the configuration and prior state.
type OtelExportCredential struct {
	HeaderName  types.String `tfsdk:"header_name"`
	Secret      types.String `tfsdk:"secret"`
	SecretLast4 types.String `tfsdk:"secret_last4"`
}

// OtelMetricsExportTarget is one cluster a metrics integration collects from.
type OtelMetricsExportTarget struct {
	ClusterId types.String   `tfsdk:"cluster_id"`
	Services  []types.String `tfsdk:"services"`
}

// Validate checks the IDs in state, including an import string.
func (o *OtelMetricsExport) Validate() (map[Attr]string, error) {
	state := map[Attr]basetypes.StringValue{
		OrganizationId: o.OrganizationId,
		ProjectId:      o.ProjectId,
		Id:             o.Id,
	}

	IDs, err := validateSchemaState(state)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrValidatingResource, err)
	}

	return IDs, nil
}

// NewOtelMetricsExport converts an integration from the API into the resource model. secret is
// the configured secret, which the API does not return.
func NewOtelMetricsExport(
	ctx context.Context,
	integration otelexportapi.GetOtelExportIntegrationResponse,
	organizationId, projectId string,
	secret types.String,
) (*OtelMetricsExport, error) {
	audit, diags := types.ObjectValueFrom(ctx, CouchbaseAuditData{}.AttributeTypes(), NewCouchbaseAuditDataRFC3339(integration.Audit))
	if diags.HasError() {
		return nil, fmt.Errorf("%w: %v", errors.ErrUnableToConvertAuditData, diags.Errors())
	}

	credential := &OtelExportCredential{
		HeaderName:  types.StringNull(),
		Secret:      secret,
		SecretLast4: types.StringNull(),
	}
	if c := integration.Destination.Credential; c != nil {
		credential.HeaderName = types.StringValue(c.HeaderName)
		credential.SecretLast4 = types.StringValue(c.SecretLast4)
	}

	targets := make([]OtelMetricsExportTarget, 0, len(integration.Targets))
	for _, t := range integration.Targets {
		targets = append(targets, OtelMetricsExportTarget{
			ClusterId: types.StringValue(t.ClusterId),
			Services:  stringValues(t.Services),
		})
	}

	metrics := make([]OtelExportMetricSelectionData, 0, len(integration.Metrics))
	for _, m := range integration.Metrics {
		all := false
		if m.All != nil {
			all = *m.All
		}
		metrics = append(metrics, OtelExportMetricSelectionData{
			Service:     types.StringValue(m.Service),
			All:         types.BoolValue(all),
			MetricNames: stringValues(m.MetricNames),
		})
	}

	return &OtelMetricsExport{
		OrganizationId: types.StringValue(organizationId),
		ProjectId:      types.StringValue(projectId),
		Id:             types.StringValue(integration.Id),
		Name:           types.StringValue(integration.Name),
		Kind:           types.StringValue(integration.Kind),
		Destination: &OtelExportDestination{
			Endpoint:   types.StringValue(integration.Destination.Endpoint),
			Headers:    stringMapValues(integration.Destination.Headers),
			Credential: credential,
		},
		Targets:           targets,
		Metrics:           metrics,
		Tags:              stringMapValues(integration.Tags),
		Enabled:           types.BoolValue(integration.Enabled),
		MetricsAsOf:       types.StringPointerValue(integration.MetricsAsOf),
		ConnectionStatus:  types.StringValue(integration.ConnectionStatus),
		ConnectionFailure: types.StringPointerValue(integration.ConnectionFailure),
		Audit:             audit,
	}, nil
}
