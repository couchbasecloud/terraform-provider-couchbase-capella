package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                = (*ClusterMaintenanceSchedule)(nil)
	_ resource.ResourceWithConfigure   = (*ClusterMaintenanceSchedule)(nil)
	_ resource.ResourceWithImportState = (*ClusterMaintenanceSchedule)(nil)
)

// ClusterMaintenanceSchedule is the cluster maintenance schedule resource implementation.
type ClusterMaintenanceSchedule struct {
	*providerschema.Data
}

// NewClusterMaintenanceSchedule is a helper function to simplify the provider implementation.
func NewClusterMaintenanceSchedule() resource.Resource {
	return &ClusterMaintenanceSchedule{}
}

// Metadata returns the cluster maintenance schedule resource type name.
func (c *ClusterMaintenanceSchedule) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_maintenance_schedule"
}

// Schema defines the schema for the cluster maintenance schedule resource.
func (c *ClusterMaintenanceSchedule) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ClusterMaintenanceScheduleSchema()
}

// Create adopts an existing maintenance record and reschedules it when its queue time differs
// from the planned one. It never creates a maintenance record.
func (c *ClusterMaintenanceSchedule) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.ClusterMaintenanceSchedule
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	queueAt, diags := plan.QueueAt.ValueRFC3339Time()
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := plan.Validate()
	if err != nil {
		resp.Diagnostics.AddError("Error reading cluster maintenance", "Could not read maintenance "+plan.MaintenanceId.String()+": "+err.Error())
		return
	}
	maintenanceId, clusterId := IDs[providerschema.MaintenanceId], IDs[providerschema.ClusterId]

	current, err := c.readMaintenance(ctx, IDs, plan.QueueAt)
	if err != nil {
		if notFound, _ := api.CheckResourceNotFoundError(err); notFound {
			resp.Diagnostics.AddError(
				"Cluster maintenance not found",
				fmt.Sprintf("Maintenance %s does not exist on cluster %s. "+
					"Set maintenance_id to a pending or queued maintenance listed by the couchbase-capella_cluster_maintenances data source, "+
					"or remove this resource from the configuration: %s", maintenanceId, clusterId, api.ParseError(err)),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance",
			"Could not read maintenance "+maintenanceId+" of cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	newState, err := c.rescheduleIfMoved(ctx, IDs, current, plan.QueueAt, queueAt)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error rescheduling cluster maintenance",
			"Could not reschedule maintenance "+maintenanceId+" of cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// Read refreshes the state with the maintenance record from Capella. A 404 means the record no
// longer exists; any other error leaves the state untouched.
func (c *ClusterMaintenanceSchedule) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.ClusterMaintenanceSchedule
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance",
			"Could not read maintenance "+state.MaintenanceId.String()+": "+err.Error(),
		)
		return
	}

	refreshedState, err := c.readMaintenance(ctx, IDs, state.QueueAt)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance",
			"Could not read maintenance "+IDs[providerschema.MaintenanceId]+": "+errString,
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Update reschedules the maintenance when the planned queue time is a different instant from its
// current one. Every other attribute requires replace.
func (c *ClusterMaintenanceSchedule) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan providerschema.ClusterMaintenanceSchedule
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	queueAt, diags := plan.QueueAt.ValueRFC3339Time()
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := plan.Validate()
	if err != nil {
		resp.Diagnostics.AddError("Error rescheduling cluster maintenance", "Could not reschedule maintenance "+plan.MaintenanceId.String()+": "+err.Error())
		return
	}
	maintenanceId, clusterId := IDs[providerschema.MaintenanceId], IDs[providerschema.ClusterId]

	current, err := c.readMaintenance(ctx, IDs, plan.QueueAt)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading cluster maintenance",
			"Could not read maintenance "+maintenanceId+" of cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	refreshedState, err := c.rescheduleIfMoved(ctx, IDs, current, plan.QueueAt, queueAt)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error rescheduling cluster maintenance",
			"Could not reschedule maintenance "+maintenanceId+" of cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Delete only removes the resource from the state. The maintenance keeps its last queue time.
func (c *ClusterMaintenanceSchedule) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState imports the schedule of an existing maintenance record. The import ID is a comma
// separated string of the IDs, for example:
// "organization_id=<orgId>,project_id=<projId>,cluster_id=<clusterId>,maintenance_id=<maintenanceId>".
func (c *ClusterMaintenanceSchedule) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("maintenance_id"), req, resp)
}

// Configure adds the provider configured client to the cluster maintenance schedule resource.
func (c *ClusterMaintenanceSchedule) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (c *ClusterMaintenanceSchedule) maintenanceURL(IDs map[providerschema.Attr]string) string {
	return clusterMaintenanceURL(c.HostURL, IDs, IDs[providerschema.MaintenanceId])
}

// readMaintenance gets the maintenance record and maps it to the resource state. queue_at keeps
// priorQueueAt when it is the same instant as Capella's, which always answers in UTC.
func (c *ClusterMaintenanceSchedule) readMaintenance(ctx context.Context, IDs map[providerschema.Attr]string, priorQueueAt timetypes.RFC3339) (*providerschema.ClusterMaintenanceSchedule, error) {
	maintenance, err := getClusterMaintenance(ctx, c.Data, c.maintenanceURL(IDs))
	if err != nil {
		return nil, err
	}

	data, diags := providerschema.NewClusterMaintenanceData(ctx, maintenance)
	if diags.HasError() {
		return nil, fmt.Errorf("%w: %v", errors.ErrRefreshingState, diags.Errors())
	}

	return &providerschema.ClusterMaintenanceSchedule{
		OrganizationId:            types.StringValue(IDs[providerschema.OrganizationId]),
		ProjectId:                 types.StringValue(IDs[providerschema.ProjectId]),
		ClusterId:                 types.StringValue(IDs[providerschema.ClusterId]),
		MaintenanceId:             types.StringValue(IDs[providerschema.MaintenanceId]),
		QueueAt:                   normalizeQueueAt(priorQueueAt, maintenance.QueueAt),
		VersionId:                 data.VersionId,
		ClusterMaintenanceDetails: data.ClusterMaintenanceDetails,
	}, nil
}

// rescheduleIfMoved returns current as it is when the maintenance is already queued at queueAt, as
// Capella rejects any reschedule of a finished maintenance. Otherwise it moves the maintenance, then
// reads it back so the state reflects what Capella accepted; the reschedule returns no body.
func (c *ClusterMaintenanceSchedule) rescheduleIfMoved(ctx context.Context, IDs map[providerschema.Attr]string, current *providerschema.ClusterMaintenanceSchedule, planQueueAt timetypes.RFC3339, queueAt time.Time) (*providerschema.ClusterMaintenanceSchedule, error) {
	currentQueueAt, _ := current.QueueAt.ValueRFC3339Time()
	if !current.QueueAt.IsNull() && currentQueueAt.Equal(queueAt) {
		return current, nil
	}

	cfg := api.EndpointCfg{Url: c.maintenanceURL(IDs), Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	if _, err := c.ClientV1.ExecuteWithRetry(ctx, cfg, cluster_maintenance.RescheduleMaintenanceRequest{QueueAt: queueAt}, c.Token, nil); err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrExecutingRequest, err)
	}
	return c.readMaintenance(ctx, IDs, planQueueAt)
}

// clusterMaintenanceURL is the get and reschedule path of a cluster maintenance record. A
// self-service upgrade is read through it too, as its ID is the maintenance ID.
func clusterMaintenanceURL(hostURL string, IDs map[providerschema.Attr]string, maintenanceId string) string {
	return fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/maintenances/%s",
		hostURL, IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.ClusterId],
		url.PathEscape(maintenanceId))
}

func getClusterMaintenance(ctx context.Context, data *providerschema.Data, maintenanceURL string) (*cluster_maintenance.GetMaintenanceResponse, error) {
	cfg := api.EndpointCfg{Url: maintenanceURL, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := data.ClientV1.ExecuteWithRetry(ctx, cfg, nil, data.Token, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrExecutingRequest, err)
	}

	var maintenance cluster_maintenance.GetMaintenanceResponse
	if err = json.Unmarshal(response.Body, &maintenance); err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrUnmarshallingResponse, err)
	}

	return &maintenance, nil
}
