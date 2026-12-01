package datasources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/datasource"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	otelexportapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/otelexport"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	_ datasource.DataSource              = (*OtelExportIntegration)(nil)
	_ datasource.DataSourceWithConfigure = (*OtelExportIntegration)(nil)
)

// OtelExportIntegration is the data source for one OpenTelemetry export integration.
type OtelExportIntegration struct {
	*providerschema.Data
}

// NewOtelExportIntegration is a helper function to simplify the provider implementation.
func NewOtelExportIntegration() datasource.DataSource {
	return &OtelExportIntegration{}
}

// Metadata returns the OpenTelemetry export integration data source type name.
func (d *OtelExportIntegration) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_otel_export_integration"
}

// Schema defines the schema for the OpenTelemetry export integration data source.
func (d *OtelExportIntegration) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = OtelExportIntegrationSchema()
}

// Read refreshes the Terraform state with the integration.
func (d *OtelExportIntegration) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state providerschema.OtelExportIntegration
	diags := req.Config.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	organizationId := state.OrganizationId.ValueString()
	projectId := state.ProjectId.ValueString()
	id := state.Id.ValueString()

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/%s", d.HostURL, organizationId, projectId, id)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := d.ClientV1.ExecuteWithRetry(ctx, cfg, nil, d.Token, nil)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Capella OpenTelemetry Export Integration",
			fmt.Sprintf("Could not read OpenTelemetry export integration %s in project %s: %s", id, projectId, api.ParseError(err)),
		)
		return
	}

	var integration otelexportapi.GetOtelExportIntegrationResponse
	if err := json.Unmarshal(response.Body, &integration); err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Capella OpenTelemetry Export Integration",
			fmt.Sprintf("Could not decode OpenTelemetry export integration %s: %s", id, err),
		)
		return
	}

	state.OtelExportIntegrationData = providerschema.NewOtelExportIntegrationData(integration)

	diags = resp.State.Set(ctx, &state)
	resp.Diagnostics.Append(diags...)
}

// Configure adds the provider configured client to the OpenTelemetry export integration data source.
func (d *OtelExportIntegration) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	data, ok := req.ProviderData.(*providerschema.Data)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *providerschema.Data, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)

		return
	}
	d.Data = data
}
