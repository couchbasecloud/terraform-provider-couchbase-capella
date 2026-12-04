package datasources

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/datasource"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	otelexportapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/otelexport"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	_ datasource.DataSource              = (*OtelExportIntegrations)(nil)
	_ datasource.DataSourceWithConfigure = (*OtelExportIntegrations)(nil)
)

// OtelExportIntegrations is the data source for the OpenTelemetry export integrations in a project.
type OtelExportIntegrations struct {
	*providerschema.Data
}

// NewOtelExportIntegrations is a helper function to simplify the provider implementation.
func NewOtelExportIntegrations() datasource.DataSource {
	return &OtelExportIntegrations{}
}

// Metadata returns the OpenTelemetry export integrations data source type name.
func (d *OtelExportIntegrations) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_otel_export_integrations"
}

// Schema defines the schema for the OpenTelemetry export integrations data source.
func (d *OtelExportIntegrations) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = OtelExportIntegrationsSchema()
}

// Read refreshes the Terraform state with the project's integrations, filtered by signal if one is set.
func (d *OtelExportIntegrations) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state providerschema.OtelExportIntegrations
	diags := req.Config.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	organizationId := state.OrganizationId.ValueString()
	projectId := state.ProjectId.ValueString()

	listURL := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations", d.HostURL, organizationId, projectId)
	if !state.Signal.IsNull() && !state.Signal.IsUnknown() {
		listURL += "?signal=" + url.QueryEscape(state.Signal.ValueString())
	}
	cfg := api.EndpointCfg{Url: listURL, Method: http.MethodGet, SuccessStatus: http.StatusOK}

	// The endpoint sorts by name, createdAt or modifiedAt only, so the server's default order
	// is used instead of api.SortById.
	integrations, err := api.GetPaginated[[]otelexportapi.GetOtelExportIntegrationResponse](ctx, d.ClientV1, d.Token, cfg, "")
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Capella OpenTelemetry Export Integrations",
			fmt.Sprintf("Could not list OpenTelemetry export integrations in project %s: %s", projectId, api.ParseError(err)),
		)
		return
	}

	state.Data = make([]providerschema.OtelExportIntegrationData, 0, len(integrations))
	for _, integration := range integrations {
		state.Data = append(state.Data, providerschema.NewOtelExportIntegrationData(integration))
	}

	diags = resp.State.Set(ctx, &state)
	resp.Diagnostics.Append(diags...)
}

// Configure adds the provider configured client to the OpenTelemetry export integrations data source.
func (d *OtelExportIntegrations) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
