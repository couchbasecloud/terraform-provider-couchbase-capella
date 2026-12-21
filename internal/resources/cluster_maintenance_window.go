package resources

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance_window"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                = (*ClusterMaintenanceWindow)(nil)
	_ resource.ResourceWithConfigure   = (*ClusterMaintenanceWindow)(nil)
	_ resource.ResourceWithImportState = (*ClusterMaintenanceWindow)(nil)
)

// ClusterMaintenanceWindow is the cluster maintenance window resource implementation.
type ClusterMaintenanceWindow struct {
	*providerschema.Data
}

// NewClusterMaintenanceWindow is a helper function to simplify the provider implementation.
func NewClusterMaintenanceWindow() resource.Resource {
	return &ClusterMaintenanceWindow{}
}

// Metadata returns the cluster maintenance window resource type name.
func (c *ClusterMaintenanceWindow) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_maintenance_window"
}

// Schema defines the schema for the cluster maintenance window resource.
func (c *ClusterMaintenanceWindow) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ClusterMaintenanceWindowSchema()
}

// Create sets the maintenance window. It never overwrites a window that already exists:
// the API answers 409 and the user is told to import it instead.
func (c *ClusterMaintenanceWindow) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.ClusterMaintenanceWindow
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = plan.OrganizationId.ValueString()
		projectId      = plan.ProjectId.ValueString()
		clusterId      = plan.ClusterId.ValueString()
	)

	cfg := api.EndpointCfg{Url: c.maintenanceWindowURL(organizationId, projectId, clusterId), Method: http.MethodPost, SuccessStatus: http.StatusNoContent}
	if _, err := c.ClientV1.ExecuteWithRetry(ctx, cfg, newClusterMaintenanceWindowRequest(plan), c.Token, nil); err != nil {
		var apiErr *api.Error
		if stderrors.As(err, &apiErr) && apiErr.HttpStatusCode == http.StatusConflict {
			resp.Diagnostics.AddError(
				"Cluster maintenance window already exists",
				fmt.Sprintf("A maintenance window already exists for cluster %s. Import it with "+
					"`terraform import couchbase-capella_cluster_maintenance_window.<name> "+
					"organization_id=%s,project_id=%s,cluster_id=%s` and manage it from Terraform: %s",
					clusterId, organizationId, projectId, clusterId, apiErr.CompleteError()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Error creating cluster maintenance window",
			"Could not create maintenance window for cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	refreshedState, err := c.retrieveMaintenanceWindow(ctx, organizationId, projectId, clusterId)
	if err != nil {
		resp.Diagnostics.AddWarning(
			"Error reading cluster maintenance window",
			"The maintenance window was created for cluster "+clusterId+" but could not be read back."+
				" Run `terraform apply --refresh-only` to update the state from remote: "+api.ParseError(err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Read refreshes the state with the maintenance window from Capella. A 404 means the window
// was removed outside Terraform; any other error leaves the state untouched.
func (c *ClusterMaintenanceWindow) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.ClusterMaintenanceWindow
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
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

	refreshedState, err := c.retrieveMaintenanceWindow(
		ctx,
		resourceIDs[providerschema.OrganizationId],
		resourceIDs[providerschema.ProjectId],
		resourceIDs[providerschema.ClusterId],
	)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance window",
			"Could not read maintenance window for cluster "+state.ClusterId.String()+": "+errString,
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Update replaces the maintenance window with the planned values. The API has no partial update.
func (c *ClusterMaintenanceWindow) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan providerschema.ClusterMaintenanceWindow
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resourceIDs, err := plan.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating cluster maintenance window",
			"Could not update maintenance window for cluster "+plan.ClusterId.String()+": "+err.Error(),
		)
		return
	}

	var (
		organizationId = resourceIDs[providerschema.OrganizationId]
		projectId      = resourceIDs[providerschema.ProjectId]
		clusterId      = resourceIDs[providerschema.ClusterId]
	)

	cfg := api.EndpointCfg{Url: c.maintenanceWindowURL(organizationId, projectId, clusterId), Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	if _, err = c.ClientV1.ExecuteWithRetry(ctx, cfg, newClusterMaintenanceWindowRequest(plan), c.Token, nil); err != nil {
		resp.Diagnostics.AddError(
			"Error updating cluster maintenance window",
			"Could not update maintenance window for cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	currentState, err := c.retrieveMaintenanceWindow(ctx, organizationId, projectId, clusterId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance window",
			"Could not read maintenance window for cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, currentState)...)
}

// Delete removes the maintenance window. A window that is already gone is not an error.
func (c *ClusterMaintenanceWindow) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.ClusterMaintenanceWindow
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resourceIDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting cluster maintenance window",
			"Could not delete maintenance window for cluster "+state.ClusterId.String()+": "+err.Error(),
		)
		return
	}

	url := c.maintenanceWindowURL(
		resourceIDs[providerschema.OrganizationId],
		resourceIDs[providerschema.ProjectId],
		resourceIDs[providerschema.ClusterId],
	)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodDelete, SuccessStatus: http.StatusNoContent}
	if _, err = c.ClientV1.ExecuteWithRetry(ctx, cfg, nil, c.Token, nil); err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting cluster maintenance window",
			"Could not delete maintenance window for cluster "+state.ClusterId.String()+": "+errString,
		)
	}
}

// ImportState imports an existing maintenance window, for example one set through the Capella UI.
// The import ID is a comma separated string of the IDs, for example:
// "organization_id=<orgId>,project_id=<projId>,cluster_id=<clusterId>".
func (c *ClusterMaintenanceWindow) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("cluster_id"), req, resp)
}

// Configure adds the provider configured client to the cluster maintenance window resource.
func (c *ClusterMaintenanceWindow) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	data, ok := req.ProviderData.(*providerschema.Data)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *ProviderSourceData, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	c.Data = data
}

func (c *ClusterMaintenanceWindow) maintenanceWindowURL(organizationId, projectId, clusterId string) string {
	return fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/maintenanceWindow",
		c.HostURL, organizationId, projectId, clusterId)
}

func (c *ClusterMaintenanceWindow) retrieveMaintenanceWindow(ctx context.Context, organizationId, projectId, clusterId string) (*providerschema.ClusterMaintenanceWindow, error) {
	cfg := api.EndpointCfg{Url: c.maintenanceWindowURL(organizationId, projectId, clusterId), Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := c.ClientV1.ExecuteWithRetry(ctx, cfg, nil, c.Token, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrExecutingRequest, err)
	}

	var windowResp cluster_maintenance_window.MaintenanceWindow
	if err = json.Unmarshal(response.Body, &windowResp); err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrUnmarshallingResponse, err)
	}

	return providerschema.NewClusterMaintenanceWindow(&windowResp, organizationId, projectId, clusterId), nil
}

// newClusterMaintenanceWindowRequest builds the POST and PUT payload, a full replace of the window.
func newClusterMaintenanceWindowRequest(plan providerschema.ClusterMaintenanceWindow) cluster_maintenance_window.MaintenanceWindow {
	return cluster_maintenance_window.MaintenanceWindow{
		PreferredDay:    plan.PreferredDay.ValueString(),
		PreferredHour:   plan.PreferredHour.ValueInt64(),
		PreferredMinute: plan.PreferredMinute.ValueInt64(),
	}
}
