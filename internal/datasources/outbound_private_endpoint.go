package datasources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/datasource"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	outboundpe "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/outbound_private_endpoint"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	_ datasource.DataSource              = (*OutboundPrivateEndpoint)(nil)
	_ datasource.DataSourceWithConfigure = (*OutboundPrivateEndpoint)(nil)
)

// OutboundPrivateEndpoint is the data source for one outbound private endpoint.
type OutboundPrivateEndpoint struct {
	*providerschema.Data
}

// NewOutboundPrivateEndpoint is a helper function to simplify the provider implementation.
func NewOutboundPrivateEndpoint() datasource.DataSource {
	return &OutboundPrivateEndpoint{}
}

// Metadata returns the data source type name.
func (d *OutboundPrivateEndpoint) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_outbound_private_endpoint"
}

// Schema defines the schema for the data source.
func (d *OutboundPrivateEndpoint) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = OutboundPrivateEndpointSchema()
}

// Configure adds the provider configured client to the data source.
func (d *OutboundPrivateEndpoint) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// Read gets the endpoint. The API reads a settled endpoint's status from the cloud before it answers.
func (d *OutboundPrivateEndpoint) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config providerschema.OutboundPrivateEndpointData
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = config.OrganizationId.ValueString()
		projectId      = config.ProjectId.ValueString()
		clusterId      = config.ClusterId.ValueString()
		endpointId     = config.Id.ValueString()
	)

	cfg := api.EndpointCfg{
		Url: fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/outboundPrivateEndpoints/%s",
			d.HostURL, organizationId, projectId, clusterId, endpointId),
		Method:        http.MethodGet,
		SuccessStatus: http.StatusOK,
	}
	response, err := d.ClientV1.ExecuteWithRetry(ctx, cfg, nil, d.Token, nil)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Outbound Private Endpoint",
			fmt.Sprintf("Could not read the outbound private endpoint %s of cluster %s: %s", endpointId, clusterId, api.ParseError(err)),
		)
		return
	}

	var endpoint outboundpe.GetOutboundPrivateEndpointResponse
	if err := json.Unmarshal(response.Body, &endpoint); err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Outbound Private Endpoint",
			fmt.Sprintf("Could not unmarshal the outbound private endpoint %s of cluster %s: %s", endpointId, clusterId, err),
		)
		return
	}

	state, err := providerschema.NewOutboundPrivateEndpointData(ctx, &endpoint, organizationId, projectId, clusterId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Outbound Private Endpoint",
			fmt.Sprintf("Could not convert outbound private endpoint %s of cluster %s: %s", endpointId, clusterId, err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
