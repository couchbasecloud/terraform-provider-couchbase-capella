package datasources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/datasource"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ datasource.DataSource              = (*ClusterMaintenances)(nil)
	_ datasource.DataSourceWithConfigure = (*ClusterMaintenances)(nil)
)

// ClusterMaintenances is the cluster maintenances data source implementation.
type ClusterMaintenances struct {
	*providerschema.Data
}

// NewClusterMaintenances is a helper function to simplify the provider implementation.
func NewClusterMaintenances() datasource.DataSource {
	return &ClusterMaintenances{}
}

// Metadata returns the cluster maintenances data source type name.
func (d *ClusterMaintenances) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_maintenances"
}

// Schema defines the schema for the cluster maintenances data source.
func (d *ClusterMaintenances) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = ClusterMaintenancesSchema()
}

// Read refreshes the Terraform state with every maintenance record of the cluster.
func (d *ClusterMaintenances) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state providerschema.ClusterMaintenances
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = state.OrganizationId.ValueString()
		projectId      = state.ProjectId.ValueString()
		clusterId      = state.ClusterId.ValueString()
	)

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/maintenances",
		d.HostURL, organizationId, projectId, clusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}

	// The list order is fixed by the API, which accepts no sortBy.
	response, err := api.GetPaginated[[]cluster_maintenance.GetMaintenanceResponse](ctx, d.ClientV1, d.Token, cfg, "")
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Capella Cluster Maintenances",
			fmt.Sprintf("Could not read maintenances of cluster %s, unexpected error: %s", clusterId, api.ParseError(err)),
		)
		return
	}

	state.Data = make([]providerschema.ClusterMaintenanceData, 0, len(response))
	for i := range response {
		data, diags := providerschema.NewClusterMaintenanceData(ctx, &response[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		state.Data = append(state.Data, data)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Configure adds the provider configured client to the cluster maintenances data source.
func (d *ClusterMaintenances) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	data, ok := req.ProviderData.(*providerschema.Data)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *ProviderSourceData, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	d.Data = data
}
