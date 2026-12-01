package datasources

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/require"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	otelexportapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/otelexport"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

func testOtelExportIntegration(withCredential bool) otelexportapi.GetOtelExportIntegrationResponse {
	all := true
	asOf := "8.0.2"
	integration := otelexportapi.GetOtelExportIntegrationResponse{
		Id:     "ffffffff-aaaa-1414-eeee-000000000001",
		Name:   "datadog-metrics",
		Kind:   "datadog",
		Signal: "metrics",
		Destination: otelexportapi.DestinationResponse{
			Endpoint: "https://otlp.datadoghq.com/v1/metrics",
			Headers:  map[string]string{"X-Source": "capella"},
		},
		Targets:          []otelexportapi.ExportTarget{{ClusterId: "ffffffff-aaaa-1414-eeee-000000000003", Services: []string{"data"}}},
		Tags:             map[string]string{"env": "prod"},
		Metrics:          []otelexportapi.MetricSelection{{Service: "data", All: &all}},
		MetricsAsOf:      &asOf,
		Enabled:          true,
		ConnectionStatus: "unknown",
		Audit:            api.CouchbaseAuditData{CreatedBy: "someone", ModifiedBy: "someone", Version: 1},
	}
	if withCredential {
		integration.Destination.Credential = &otelexportapi.CredentialResponse{HeaderName: "dd-api-key", SecretLast4: "7f2a"}
	}

	return integration
}

// The models are set into state through reflection, so a tfsdk tag that does not match the
// schema only fails at apply time. Setting each model against its schema catches that here.
func TestOtelExportIntegrationModelMatchesSchema(t *testing.T) {
	ctx := context.Background()
	s := OtelExportIntegrationSchema()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}

	model := providerschema.OtelExportIntegration{
		OrganizationId:            types.StringValue("ffffffff-aaaa-1414-eeee-000000000000"),
		ProjectId:                 types.StringValue("ffffffff-aaaa-1414-eeee-000000000002"),
		OtelExportIntegrationData: providerschema.NewOtelExportIntegrationData(testOtelExportIntegration(true)),
	}

	diags := state.Set(ctx, &model)
	require.False(t, diags.HasError(), "%v", diags)
}

// Read decodes the configuration into the model first, and every computed attribute is null
// there, so each nested object must accept null.
func TestOtelExportIntegrationConfigDecodesWithOnlyRequiredAttributes(t *testing.T) {
	ctx := context.Background()
	s := OtelExportIntegrationSchema()
	objectType, ok := s.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)

	values := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for name, attrType := range objectType.AttributeTypes {
		values[name] = tftypes.NewValue(attrType, nil)
	}
	values["organization_id"] = tftypes.NewValue(tftypes.String, "ffffffff-aaaa-1414-eeee-000000000000")
	values["project_id"] = tftypes.NewValue(tftypes.String, "ffffffff-aaaa-1414-eeee-000000000002")
	values["id"] = tftypes.NewValue(tftypes.String, "ffffffff-aaaa-1414-eeee-000000000001")

	config := tfsdk.Config{Schema: s, Raw: tftypes.NewValue(objectType, values)}

	var model providerschema.OtelExportIntegration
	diags := config.Get(ctx, &model)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, "ffffffff-aaaa-1414-eeee-000000000001", model.Id.ValueString())
}

func TestOtelExportIntegrationsModelMatchesSchema(t *testing.T) {
	ctx := context.Background()
	s := OtelExportIntegrationsSchema()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}

	model := providerschema.OtelExportIntegrations{
		OrganizationId: types.StringValue("ffffffff-aaaa-1414-eeee-000000000000"),
		ProjectId:      types.StringValue("ffffffff-aaaa-1414-eeee-000000000002"),
		Signal:         types.StringNull(),
		Data: []providerschema.OtelExportIntegrationData{
			providerschema.NewOtelExportIntegrationData(testOtelExportIntegration(false)),
		},
	}

	diags := state.Set(ctx, &model)
	require.False(t, diags.HasError(), "%v", diags)
}
