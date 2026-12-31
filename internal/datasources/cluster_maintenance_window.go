package datasources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/datasource"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance_window"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ datasource.DataSource              = (*ClusterMaintenanceWindow)(nil)
	_ datasource.DataSourceWithConfigure = (*ClusterMaintenanceWindow)(nil)
)

// errorCodeForClusterMaintenanceWindowNotFound is the code of the V4 API error MaintenanceWindowNotFound,
// returned when a cluster has no maintenance window set. It tells that 404 apart from the 404 for an
// unknown cluster.
const errorCodeForClusterMaintenanceWindowNotFound = 4066

// ClusterMaintenanceWindow is the cluster maintenance window data source implementation.
type ClusterMaintenanceWindow struct {
	*providerschema.Data
}

// NewClusterMaintenanceWindow is a helper function to simplify the provider implementation.
func NewClusterMaintenanceWindow() datasource.DataSource {
	return &ClusterMaintenanceWindow{}
}

// Metadata returns the cluster maintenance window data source type name.
func (c *ClusterMaintenanceWindow) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_maintenance_window"
}

// Schema defines the schema for the cluster maintenance window data source.
func (c *ClusterMaintenanceWindow) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = ClusterMaintenanceWindowSchema()
}

// Read refreshes the Terraform state with the cluster maintenance window. When no window
// is set the preferred_* attributes are left null.
func (c *ClusterMaintenanceWindow) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state providerschema.ClusterMaintenanceWindow
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resourceIDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance window",
			"Could not read maintenance window for cluster "+state.ClusterId.String()+": "+err.Error(),
		)
		return
	}

	var (
		organizationId = resourceIDs[providerschema.OrganizationId]
		projectId      = resourceIDs[providerschema.ProjectId]
		clusterId      = resourceIDs[providerschema.ClusterId]
	)

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/maintenanceWindow",
		c.HostURL, organizationId, projectId, clusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := c.ClientV1.ExecuteWithRetry(ctx, cfg, nil, c.Token, nil)
	if err != nil {
		var apiErr *api.Error
		if errors.As(err, &apiErr) && apiErr.HttpStatusCode == http.StatusNotFound && apiErr.Code == errorCodeForClusterMaintenanceWindowNotFound {
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance window",
			"Could not read maintenance window for cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	var windowResp cluster_maintenance_window.MaintenanceWindow
	if err = json.Unmarshal(response.Body, &windowResp); err != nil {
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance window",
			"Could not read maintenance window, unexpected error: "+err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, providerschema.NewClusterMaintenanceWindow(
		&windowResp, organizationId, projectId, clusterId))...)
}

// Configure adds the provider configured client to the cluster maintenance window data source.
func (c *ClusterMaintenanceWindow) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

	c.Data = data
}
