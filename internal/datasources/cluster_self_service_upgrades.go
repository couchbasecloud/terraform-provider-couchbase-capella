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

// selfServiceInitiatedBy is the initiatedBy of a maintenance record the customer scheduled.
const selfServiceInitiatedBy = "selfService"

var (
	_ datasource.DataSource              = (*ClusterSelfServiceUpgrades)(nil)
	_ datasource.DataSourceWithConfigure = (*ClusterSelfServiceUpgrades)(nil)
)

// ClusterSelfServiceUpgrades is the data source implementation for listing the self-service upgrades of a cluster.
type ClusterSelfServiceUpgrades struct {
	*providerschema.Data
}

// NewClusterSelfServiceUpgrades is used in (p *capellaProvider) DataSources for building the provider.
func NewClusterSelfServiceUpgrades() datasource.DataSource {
	return &ClusterSelfServiceUpgrades{}
}

// Metadata returns the cluster self-service upgrades data source type name.
func (d *ClusterSelfServiceUpgrades) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_self_service_upgrades"
}

// Schema defines the schema for the cluster self-service upgrades data source.
func (d *ClusterSelfServiceUpgrades) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = ClusterSelfServiceUpgradesSchema()
}

// Read refreshes the Terraform state with every self-service upgrade of the cluster. Clusters have
// no list upgrades endpoint, so it lists the maintenance records and keeps the self-service ones.
func (d *ClusterSelfServiceUpgrades) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state providerschema.ClusterSelfServiceUpgrades
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	clusterId := state.ClusterId.ValueString()
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/maintenances",
		d.HostURL, state.OrganizationId.ValueString(), state.ProjectId.ValueString(), clusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}

	// The list order is fixed by the API, which accepts no sortBy.
	response, err := api.GetPaginated[[]cluster_maintenance.GetMaintenanceResponse](ctx, d.ClientV1, d.Token, cfg, "")
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Capella Cluster Self-Service Upgrades",
			fmt.Sprintf("Could not read self-service upgrades of cluster %s, unexpected error: %s", clusterId, api.ParseError(err)),
		)
		return
	}

	state.Data = make([]providerschema.ClusterMaintenanceData, 0, len(response))
	for i := range response {
		if response[i].InitiatedBy != selfServiceInitiatedBy {
			continue
		}
		data, diags := providerschema.NewClusterMaintenanceData(ctx, &response[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		state.Data = append(state.Data, data)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Configure adds the provider configured client to the cluster self-service upgrades data source.
func (d *ClusterSelfServiceUpgrades) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
