package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_self_service_upgrade"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                = (*ClusterSelfServiceUpgrade)(nil)
	_ resource.ResourceWithConfigure   = (*ClusterSelfServiceUpgrade)(nil)
	_ resource.ResourceWithImportState = (*ClusterSelfServiceUpgrade)(nil)
)

// ClusterSelfServiceUpgrade is the cluster self-service upgrade resource implementation.
type ClusterSelfServiceUpgrade struct {
	*providerschema.Data
}

// NewClusterSelfServiceUpgrade is a helper function to simplify the provider implementation.
func NewClusterSelfServiceUpgrade() resource.Resource {
	return &ClusterSelfServiceUpgrade{}
}

// Metadata returns the cluster self-service upgrade resource type name.
func (c *ClusterSelfServiceUpgrade) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster_self_service_upgrade"
}

// Schema defines the schema for the cluster self-service upgrade resource.
func (c *ClusterSelfServiceUpgrade) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ClusterSelfServiceUpgradeSchema()
}

// Create upgrades the cluster now, or schedules the upgrade at queue_at. It waits for the upgrade
// record to exist, not for the upgrade to finish.
func (c *ClusterSelfServiceUpgrade) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.ClusterSelfServiceUpgrade
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createRequest := cluster_self_service_upgrade.CreateRequest{VersionId: plan.VersionId.ValueString()}
	if !plan.QueueAt.IsNull() && !plan.QueueAt.IsUnknown() {
		queueAt, diags := plan.QueueAt.ValueRFC3339Time()
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		createRequest.QueueAt = &queueAt
	}

	IDs := map[providerschema.Attr]string{
		providerschema.OrganizationId: plan.OrganizationId.ValueString(),
		providerschema.ProjectId:      plan.ProjectId.ValueString(),
		providerschema.ClusterId:      plan.ClusterId.ValueString(),
	}
	clusterId := IDs[providerschema.ClusterId]

	cfg := api.EndpointCfg{Url: c.upgradesURL(IDs), Method: http.MethodPost, SuccessStatus: http.StatusCreated}
	response, err := c.ClientV1.ExecuteWithRetry(ctx, cfg, createRequest, c.Token, nil)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating cluster self-service upgrade",
			"Could not create self-service upgrade of cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	var createResponse cluster_self_service_upgrade.CreateResponse
	if err = json.Unmarshal(response.Body, &createResponse); err != nil {
		resp.Diagnostics.AddError(
			"Error creating cluster self-service upgrade",
			"Could not read the ID of the self-service upgrade of cluster "+clusterId+": "+errors.ErrUnmarshallingResponse.Error()+": "+err.Error(),
		)
		return
	}
	IDs[providerschema.Id] = createResponse.Id

	// Save the IDs before polling, so that a scheduled upgrade stays tracked if the poll fails.
	plan.Id = types.StringValue(createResponse.Id)
	if plan.QueueAt.IsUnknown() {
		plan.QueueAt = timetypes.NewRFC3339Null()
	}
	plan.CurrentState = types.StringNull()
	plan.CompletedAt = timetypes.NewRFC3339Null()
	plan.Audit = types.ObjectNull(providerschema.CouchbaseAuditData{}.AttributeTypes())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	refreshedState, err := c.checkClusterSelfServiceUpgradeStatus(ctx, IDs, plan)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error waiting for cluster self-service upgrade",
			"Self-service upgrade "+createResponse.Id+" of cluster "+clusterId+" was scheduled but could not be read: "+api.ParseError(err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Read refreshes the state with the upgrade from Capella. A 404 means the upgrade no longer exists,
// unless its record was never seen; any other error keeps the state.
func (c *ClusterSelfServiceUpgrade) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.ClusterSelfServiceUpgrade
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading cluster self-service upgrade",
			"Could not read self-service upgrade "+state.Id.String()+": "+err.Error(),
		)
		return
	}

	upgrade, err := c.getUpgrade(ctx, IDs)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound && isUnobservedUpgrade(state) {
			// A warning, not an error, because an error would also block the destroy that cancels it.
			resp.Diagnostics.AddWarning(
				"Cluster self-service upgrade not found yet",
				"Capella accepted self-service upgrade "+IDs[providerschema.Id]+" but has not returned it since, so it may still be scheduled. "+
					"It is kept in state: "+errString,
			)
			return
		}
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading cluster self-service upgrade",
			"Could not read self-service upgrade "+IDs[providerschema.Id]+": "+errString,
		)
		return
	}

	refreshedState, diags := morphToClusterSelfServiceUpgrade(ctx, IDs, upgrade, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Only an import has no stored version to fall back on. Without a version the next plan would
	// replace a finished upgrade with a new one, so refuse the import.
	if refreshedState.VersionId.IsNull() {
		resp.Diagnostics.AddError(
			"Error importing cluster self-service upgrade",
			"Capella does not report the target version of self-service upgrade "+IDs[providerschema.Id]+", so version_id cannot be set and the upgrade cannot be imported.",
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Update changes the version and queue time of a pending or queued upgrade. Only the changed fields
// are sent, as the API leaves the fields it is not sent unchanged.
func (c *ClusterSelfServiceUpgrade) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state providerschema.ClusterSelfServiceUpgrade
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating cluster self-service upgrade",
			"Could not update self-service upgrade "+state.Id.String()+": "+err.Error(),
		)
		return
	}
	upgradeId := IDs[providerschema.Id]

	updateRequest, queueAtValue, diags := newClusterSelfServiceUpgradeUpdate(plan, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API needs at least one field, so a plan with neither field changed only reads back.
	if updateRequest.VersionId != "" || updateRequest.QueueAt != nil {
		cfg := api.EndpointCfg{Url: c.upgradeURL(IDs), Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
		if _, err = c.ClientV1.ExecuteWithRetry(ctx, cfg, updateRequest, c.Token, nil); err != nil {
			resp.Diagnostics.AddError(
				"Error updating cluster self-service upgrade",
				"Could not update self-service upgrade "+upgradeId+": "+api.ParseError(err),
			)
			return
		}
	}

	// Save what was submitted before the read, so that a failed read does not leave the old version in
	// state. Read keeps the stored version_id when the API omits it, so it would otherwise never recover.
	submitted := plan
	submitted.Id = types.StringValue(upgradeId)
	submitted.QueueAt = queueAtValue
	submitted.CurrentState = state.CurrentState
	submitted.CompletedAt = state.CompletedAt
	submitted.Audit = state.Audit
	resp.Diagnostics.Append(resp.State.Set(ctx, submitted)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The update returns no body, so read the upgrade back.
	upgrade, err := c.getUpgrade(ctx, IDs)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading cluster self-service upgrade",
			"Self-service upgrade "+upgradeId+" was updated but could not be read: "+api.ParseError(err),
		)
		return
	}

	refreshedState, diags := morphToClusterSelfServiceUpgrade(ctx, IDs, upgrade, submitted)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Delete cancels the upgrade unless it no longer exists or has finished. On any error the resource
// stays in state, so the next destroy retries; it never leaves state while the upgrade is, or may
// still be, active.
func (c *ClusterSelfServiceUpgrade) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.ClusterSelfServiceUpgrade
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error cancelling cluster self-service upgrade",
			"Could not cancel self-service upgrade "+state.Id.String()+": "+err.Error(),
		)
		return
	}
	upgradeId := IDs[providerschema.Id]
	unobserved := isUnobservedUpgrade(state)

	done, err := c.isUpgradeGoneOrFinished(ctx, IDs, unobserved)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error cancelling cluster self-service upgrade",
			"Could not read self-service upgrade "+upgradeId+" before cancelling it: "+api.ParseError(err),
		)
		return
	}
	if done {
		tflog.Info(ctx, "self-service upgrade no longer exists or has finished, removing it from state without cancelling")
		return
	}

	cfg := api.EndpointCfg{Url: c.upgradeURL(IDs), Method: http.MethodDelete, SuccessStatus: http.StatusNoContent}
	_, err = c.ClientV1.ExecuteWithRetry(ctx, cfg, nil, c.Token, nil)
	if err == nil {
		return
	}

	resourceNotFound, errString := api.CheckResourceNotFoundError(err)
	if !resourceNotFound {
		resp.Diagnostics.AddError(
			"Error cancelling cluster self-service upgrade",
			"Could not cancel self-service upgrade "+upgradeId+": "+errString,
		)
		return
	}

	// A 404 on cancel only counts once the upgrade is confirmed gone or finished.
	done, err = c.isUpgradeGoneOrFinished(ctx, IDs, unobserved)
	switch {
	case err != nil:
		resp.Diagnostics.AddError(
			"Error cancelling cluster self-service upgrade",
			"Cancelling self-service upgrade "+upgradeId+" returned not found, and it could not be read back: "+api.ParseError(err),
		)
	case !done && unobserved:
		resp.Diagnostics.AddError(
			"Error cancelling cluster self-service upgrade",
			"Capella accepted self-service upgrade "+upgradeId+" but has not returned it since, so its cancellation could not be confirmed. "+
				"It is kept in state so that the next destroy retries the cancel. "+
				"If Capella shows no such upgrade on the cluster, remove it with `terraform state rm`.",
		)
	case !done:
		resp.Diagnostics.AddError(
			"Error cancelling cluster self-service upgrade",
			"Cancelling self-service upgrade "+upgradeId+" returned not found, but the upgrade is still active. "+
				"It is kept in state so that the next destroy retries the cancel.",
		)
	}
}

// ImportState imports an existing self-service upgrade. The import ID is a comma separated string
// of the IDs, for example:
// "id=<upgradeId>,cluster_id=<clusterId>,project_id=<projId>,organization_id=<orgId>".
func (c *ClusterSelfServiceUpgrade) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// Configure adds the provider configured client to the cluster self-service upgrade resource.
func (c *ClusterSelfServiceUpgrade) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	data, ok := req.ProviderData.(*providerschema.Data)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *providerschema.Data, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	c.Data = data
}

func (c *ClusterSelfServiceUpgrade) upgradesURL(IDs map[providerschema.Attr]string) string {
	return fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/selfServiceUpgrades",
		c.HostURL, IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.ClusterId])
}

func (c *ClusterSelfServiceUpgrade) upgradeURL(IDs map[providerschema.Attr]string) string {
	return c.upgradesURL(IDs) + "/" + url.PathEscape(IDs[providerschema.Id])
}

// getUpgrade reads the upgrade through its maintenance record, as clusters have no get upgrade endpoint.
func (c *ClusterSelfServiceUpgrade) getUpgrade(ctx context.Context, IDs map[providerschema.Attr]string) (*cluster_maintenance.GetMaintenanceResponse, error) {
	return getClusterMaintenance(ctx, c.Data, clusterMaintenanceURL(c.HostURL, IDs, IDs[providerschema.Id]))
}

// checkClusterSelfServiceUpgradeStatus polls the upgrade until its record exists and returns it as
// state. It does not wait for the upgrade to finish, as a scheduled upgrade can be days away.
// Errors are retried until the timeout, when the last one is returned.
func (c *ClusterSelfServiceUpgrade) checkClusterSelfServiceUpgradeStatus(
	ctx context.Context, IDs map[providerschema.Attr]string, plan providerschema.ClusterSelfServiceUpgrade,
) (*providerschema.ClusterSelfServiceUpgrade, error) {
	ctx, cancel := context.WithTimeout(ctx, selfServiceUpgradeCreateTimeout)
	defer cancel()

	ticker := time.NewTicker(selfServiceUpgradePollInterval)
	defer ticker.Stop()

	var lastErr error
	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("upgrade %s was not found after %s: %w", IDs[providerschema.Id], selfServiceUpgradeCreateTimeout, lastErr)
		case <-ticker.C:
			upgrade, err := c.getUpgrade(ctx, IDs)
			if err != nil {
				lastErr = err
				tflog.Info(ctx, "retrying after error polling self-service upgrade", map[string]any{"error": err.Error()})
				continue
			}

			refreshedState, diags := morphToClusterSelfServiceUpgrade(ctx, IDs, upgrade, plan)
			if diags.HasError() {
				return nil, fmt.Errorf("%w: %v", errors.ErrRefreshingState, diags.Errors())
			}
			return refreshedState, nil
		}
	}
}

// isUnobservedUpgrade reports whether Create saved the upgrade's ID but its record was never read.
// Capella creates the record after it accepts the upgrade, so a 404 then does not mean it is gone.
// An import has no organization_id yet; its 404 is a wrong ID.
func isUnobservedUpgrade(state providerschema.ClusterSelfServiceUpgrade) bool {
	return !state.OrganizationId.IsNull() && state.CurrentState.IsNull()
}

// isUpgradeGoneOrFinished reports whether the upgrade no longer exists or is in a final state, in
// which case there is nothing left to cancel. A 404 does not count as gone for an unobserved upgrade.
func (c *ClusterSelfServiceUpgrade) isUpgradeGoneOrFinished(ctx context.Context, IDs map[providerschema.Attr]string, unobserved bool) (bool, error) {
	upgrade, err := c.getUpgrade(ctx, IDs)
	if err != nil {
		if resourceNotFound, _ := api.CheckResourceNotFoundError(err); resourceNotFound {
			return !unobserved, nil
		}
		return false, err
	}

	return isTerminalSelfServiceUpgradeState(upgrade.CurrentState), nil
}

// newClusterSelfServiceUpgradeUpdate builds the update body from the fields that differ from the
// state. queue_at counts as changed only when it is a different instant. It also returns the
// queue_at to store: the planned one, or the stored one when none is planned.
func newClusterSelfServiceUpgradeUpdate(plan, state providerschema.ClusterSelfServiceUpgrade) (cluster_self_service_upgrade.UpdateRequest, timetypes.RFC3339, diag.Diagnostics) {
	var (
		request cluster_self_service_upgrade.UpdateRequest
		diags   diag.Diagnostics
	)

	if !plan.VersionId.Equal(state.VersionId) {
		request.VersionId = plan.VersionId.ValueString()
	}

	queueAtValue := plan.QueueAt
	if queueAtValue.IsNull() || queueAtValue.IsUnknown() {
		return request, state.QueueAt, diags
	}

	queueAt, d := queueAtValue.ValueRFC3339Time()
	diags.Append(d...)
	if diags.HasError() {
		return request, queueAtValue, diags
	}
	if state.QueueAt.IsNull() || state.QueueAt.IsUnknown() {
		request.QueueAt = &queueAt
		return request, queueAtValue, diags
	}
	if stored, d := state.QueueAt.ValueRFC3339Time(); d.HasError() || !stored.Equal(queueAt) {
		request.QueueAt = &queueAt
	}

	return request, queueAtValue, diags
}

// morphToClusterSelfServiceUpgrade maps the upgrade to state. prior is the plan or the stored state:
// its queue_at string is kept when it is the same instant, and its version_id is kept when the API
// omits the target version.
func morphToClusterSelfServiceUpgrade(
	ctx context.Context, IDs map[providerschema.Attr]string, upgrade *cluster_maintenance.GetMaintenanceResponse, prior providerschema.ClusterSelfServiceUpgrade,
) (*providerschema.ClusterSelfServiceUpgrade, diag.Diagnostics) {
	data, diags := providerschema.NewClusterMaintenanceData(ctx, upgrade)
	if diags.HasError() {
		return nil, diags
	}

	versionId := data.VersionId
	if versionId.IsNull() {
		versionId = prior.VersionId
	}

	return &providerschema.ClusterSelfServiceUpgrade{
		OrganizationId: types.StringValue(IDs[providerschema.OrganizationId]),
		ProjectId:      types.StringValue(IDs[providerschema.ProjectId]),
		ClusterId:      types.StringValue(IDs[providerschema.ClusterId]),
		Id:             types.StringValue(IDs[providerschema.Id]),
		VersionId:      versionId,
		QueueAt:        normalizeQueueAt(prior.QueueAt, upgrade.QueueAt),
		CurrentState:   data.CurrentState,
		CompletedAt:    data.CompletedAt,
		Audit:          data.Audit,
	}, diags
}
