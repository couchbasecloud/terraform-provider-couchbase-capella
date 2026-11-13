package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	clusterapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                   = &Cluster{}
	_ resource.ResourceWithConfigure      = &Cluster{}
	_ resource.ResourceWithImportState    = &Cluster{}
	_ resource.ResourceWithValidateConfig = &Cluster{}
)

// Cluster is the Cluster resource implementation.
type Cluster struct {
	*providerschema.Data
}

// NewCluster is a helper function to simplify the provider implementation.
func NewCluster() resource.Resource {
	return &Cluster{}
}

// Metadata returns the Cluster resource type name.
func (c *Cluster) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cluster"
}

// Schema defines the schema for the Cluster resource.
func (c *Cluster) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ClusterSchema()
}

// Create creates a new Cluster.
func (c *Cluster) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.Cluster
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	if err := c.validateCreateCluster(plan); err != nil {
		resp.Diagnostics.AddError(
			"Error creating cluster",
			"Could not create cluster, unexpected error: "+err.Error(),
		)
		return
	}

	clusterRequest := clusterapi.CreateClusterRequest{
		Name: plan.Name.ValueString(),
		Availability: clusterapi.Availability{
			Type: clusterapi.AvailabilityType(plan.Availability.Type.ValueString()),
		},
		CloudProvider: clusterapi.CloudProvider{
			Cidr:   plan.CloudProvider.Cidr.ValueString(),
			Region: plan.CloudProvider.Region.ValueString(),
			Type:   clusterapi.CloudProviderType(plan.CloudProvider.Type.ValueString()),
		},
		Support: clusterapi.Support{
			Plan: clusterapi.SupportPlan(plan.Support.Plan.ValueString()),
		},
	}

	if !plan.Support.Timezone.IsNull() && !plan.Support.Timezone.IsUnknown() {
		clusterRequest.Support.Timezone = clusterapi.SupportTimezone(plan.Support.Timezone.ValueString())

		if clusterRequest.Support.Plan == clusterapi.SupportPlan("basic") && clusterRequest.Support.Timezone != clusterapi.SupportTimezone("PT") {
			resp.Diagnostics.AddError(
				"Error creating cluster",
				"Could not create cluster, unexpected error: Invalid timezone provided for basic cluster",
			)
			return
		}
	}

	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		clusterRequest.Description = plan.Description.ValueStringPointer()
	}

	if !plan.EnablePrivateDNSResolution.IsNull() && !plan.EnablePrivateDNSResolution.IsUnknown() {
		clusterRequest.EnablePrivateDNSResolution = plan.EnablePrivateDNSResolution.ValueBoolPointer()
	}

	if !plan.Zones.IsNull() && !plan.Zones.IsUnknown() {
		resp.Diagnostics.Append(plan.Zones.ElementsAs(ctx, &clusterRequest.Zones, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	var couchbaseServer providerschema.CouchbaseServer
	if !plan.CouchbaseServer.IsUnknown() && !plan.CouchbaseServer.IsNull() {
		couchbaseServerAtt := getCouchbaseServer(ctx, req.Config, &resp.Diagnostics)
		couchbaseServer = *couchbaseServerAtt
	}

	if !couchbaseServer.Version.IsNull() && !couchbaseServer.Version.IsUnknown() {
		version := couchbaseServer.Version.ValueString()
		clusterRequest.CouchbaseServer = &clusterapi.CouchbaseServer{
			Version: &version,
		}
	}

	if !plan.ConfigurationType.IsNull() && !plan.ConfigurationType.IsUnknown() {
		ct := clusterapi.ConfigurationType(plan.ConfigurationType.ValueString())
		clusterRequest.ConfigurationType = &ct
	}

	if !plan.CompatibilityType.IsNull() && !plan.CompatibilityType.IsUnknown() {
		compatibilityType := clusterapi.CompatibilityType(plan.CompatibilityType.ValueString())
		clusterRequest.CompatibilityType = &compatibilityType
	}

	//check disk values provided for Azure, if Premium type disks, then do not allow setting storage, iops.
	if plan.CloudProvider.Type.ValueString() == string(clusterapi.Azure) {
		err := c.checkDisk(plan)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error creating cluster",
				"Could not create cluster, unexpected error: "+err.Error(),
			)
			return
		}
	}

	serviceGroups, err := c.morphToApiServiceGroups(plan)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating cluster",
			"Could not create cluster, unexpected error: "+err.Error(),
		)
		return
	}

	clusterRequest.ServiceGroups = serviceGroups

	if plan.OrganizationId.IsNull() {
		resp.Diagnostics.AddError(
			"Error creating cluster",
			"Could not create cluster, unexpected error: organization ID cannot be empty.",
		)
		return
	}
	var organizationId = plan.OrganizationId.ValueString()

	if plan.ProjectId.IsNull() {
		resp.Diagnostics.AddError(
			"Error creating Cluster",
			"Could not create Cluster, unexpected error: organization ID cannot be empty.",
		)
		return
	}
	var projectId = plan.ProjectId.ValueString()

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters", c.HostURL, organizationId, projectId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPost, SuccessStatus: http.StatusAccepted}
	response, err := c.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		clusterRequest,
		c.Token,
		nil,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error initiating cluster create request",
			fmt.Sprintf("Could not initiate cluster create request. error: %v", api.ParseError(err)),
		)
		return
	}

	clusterResponse := clusterapi.GetClusterResponse{}
	if err = json.Unmarshal(response.Body, &clusterResponse); err != nil {
		resp.Diagnostics.AddError(
			"Error unmarshalling cluster response",
			fmt.Sprintf("Could not unmarshal response. error: %v", err.Error()),
		)
		return
	}

	if err = c.checkClusterStatus(ctx, organizationId, projectId, clusterResponse.Id.String()); err != nil {
		resp.Diagnostics.AddError(
			"Error creating cluster",
			fmt.Sprintf("Could not create cluster id %s. error: %v", clusterResponse.Id.String(), api.ParseError(err)),
		)
		return
	}

	refreshedState, err := c.retrieveCluster(ctx, organizationId, projectId, clusterResponse.Id.String())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error refreshing cluster state",
			fmt.Sprintf("Could not refresh cluster state. error: %v", api.ParseError(err)),
		)
		return
	}

	refreshedState.Zones = zonesForState(refreshedState.Zones, plan.Zones)
	refreshedState.CompatibilityType = compatibilityTypeForState(refreshedState.CompatibilityType, plan.CompatibilityType)

	for i, serviceGroup := range refreshedState.ServiceGroups {
		if clusterapi.AreEqual(plan.ServiceGroups[i].Services, serviceGroup.Services) {
			refreshedState.ServiceGroups[i].Services = plan.ServiceGroups[i].Services
		}
	}

	// Set state to fully populated data
	diags = resp.State.Set(ctx, refreshedState)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Configure adds the provider configured api to the project resource.
func (c *Cluster) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Read reads the cluster information.
func (c *Cluster) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.Cluster
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resourceIDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Capella Cluster",
			"Could Not Read Capella Cluster "+state.Id.String()+": "+err.Error(),
		)
		return
	}

	var (
		organizationId = resourceIDs[providerschema.OrganizationId]
		projectId      = resourceIDs[providerschema.ProjectId]
		clusterId      = resourceIDs[providerschema.Id]
	)

	// Get refreshed Cluster value from Capella
	refreshedState, err := c.retrieveCluster(ctx, organizationId, projectId, clusterId)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading Capella Cluster",
			"Could Not Read Capella Cluster "+state.Id.String()+": "+errString,
		)
		return
	}

	refreshedState.Zones = zonesForState(refreshedState.Zones, state.Zones)
	refreshedState.CompatibilityType = compatibilityTypeForState(refreshedState.CompatibilityType, state.CompatibilityType)

	if len(state.ServiceGroups) == len(refreshedState.ServiceGroups) {
		for i, serviceGroup := range refreshedState.ServiceGroups {
			if clusterapi.AreEqual(state.ServiceGroups[i].Services, serviceGroup.Services) {
				refreshedState.ServiceGroups[i].Services = state.ServiceGroups[i].Services
			}
		}
	}

	if !state.IfMatch.IsUnknown() && !state.IfMatch.IsNull() {
		refreshedState.IfMatch = state.IfMatch
	}

	// Set refreshed state
	diags = resp.State.Set(ctx, &refreshedState)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Update updates the Cluster.
func (c *Cluster) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Retrieve values from plan
	var plan, state providerschema.Cluster
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)

	diags = req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	resourceIDs, err := plan.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating cluster",
			"Could not update cluster id "+state.Id.String()+" unexpected error: "+err.Error(),
		)
		return
	}

	var (
		organizationId = resourceIDs[providerschema.OrganizationId]
		projectId      = resourceIDs[providerschema.ProjectId]
		clusterId      = resourceIDs[providerschema.Id]
	)

	if err := c.validateClusterUpdate(plan, state); err != nil {
		resp.Diagnostics.AddError(
			"Error updating cluster",
			"Could not update cluster id "+state.Id.String()+" unexpected error: "+err.Error(),
		)
		return
	}

	ClusterRequest := clusterapi.UpdateClusterRequest{
		Description: plan.Description.ValueString(),
		Name:        plan.Name.ValueString(),
		Support: clusterapi.Support{
			Plan: clusterapi.SupportPlan(plan.Support.Plan.ValueString()),
		},
	}

	if !plan.Support.Timezone.IsNull() && !plan.Support.Timezone.IsUnknown() {
		ClusterRequest.Support.Timezone = clusterapi.SupportTimezone(plan.Support.Timezone.ValueString())

		if ClusterRequest.Support.Plan == clusterapi.SupportPlan("basic") && ClusterRequest.Support.Timezone != clusterapi.SupportTimezone("PT") {
			resp.Diagnostics.AddError(
				"Error creating cluster",
				"Could not update cluster, unexpected error: Invalid timezone provided for basic cluster",
			)
			return
		}
	}

	//Check disk values provided for Azure, if Premium type disks, then do not allow setting storage, iops.
	//And if the values in plan are set as default values, then ignore as that is correct configuration.
	if plan.CloudProvider.Type.ValueString() == string(clusterapi.Azure) {
		err := c.checkDiskUpdate(plan)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error creating cluster",
				"Could not create cluster, unexpected error: "+err.Error(),
			)
			return
		}
	}

	serviceGroups, err := c.morphToApiServiceGroups(plan)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating cluster",
			"Could not update cluster id "+plan.Id.String()+": "+err.Error(),
		)
		return
	}

	ClusterRequest.ServiceGroups = serviceGroups

	var headers = make(map[string]string)
	if !plan.IfMatch.IsUnknown() && !plan.IfMatch.IsNull() {
		headers["If-Match"] = plan.IfMatch.ValueString()
	}

	// Update existing Cluster
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s", c.HostURL, organizationId, projectId, clusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	_, err = c.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		ClusterRequest,
		c.Token,
		headers,
	)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error updating cluster",
			"Could not update cluster id "+state.Id.String()+": "+errString,
		)
		return
	}

	err = c.checkClusterStatus(ctx, organizationId, projectId, clusterId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating cluster",
			"Could not update cluster id "+state.Id.String()+": "+api.ParseError(err),
		)
		return
	}

	currentState, err := c.retrieveCluster(ctx, organizationId, projectId, clusterId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating cluster",
			"Could not update cluster id "+state.Id.String()+": "+api.ParseError(err),
		)
		return
	}

	if !plan.IfMatch.IsUnknown() && !plan.IfMatch.IsNull() {
		currentState.IfMatch = plan.IfMatch
	}

	currentState.Zones = zonesForState(currentState.Zones, plan.Zones)
	currentState.CompatibilityType = compatibilityTypeForState(currentState.CompatibilityType, plan.CompatibilityType)

	for i, serviceGroup := range currentState.ServiceGroups {
		if clusterapi.AreEqual(plan.ServiceGroups[i].Services, serviceGroup.Services) {
			currentState.ServiceGroups[i].Services = plan.ServiceGroups[i].Services
		}
	}

	// Set state to fully populated data
	diags = resp.State.Set(ctx, currentState)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Delete deletes the cluster.
func (c *Cluster) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// Retrieve values from state
	var state providerschema.Cluster
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if state.DeletionProtection.ValueBool() {
		resp.Diagnostics.AddError(
			"Error Deleting Capella Cluster",
			"Cluster deletion protection is enabled. Set deletion_protection = false before destroying.",
		)
		return
	}

	resourceIDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error deleting cluster",
			"Could not delete cluster id "+state.Id.String()+" unexpected error: "+err.Error(),
		)
		return
	}

	var (
		organizationId = resourceIDs[providerschema.OrganizationId]
		projectId      = resourceIDs[providerschema.ProjectId]
		clusterId      = resourceIDs[providerschema.Id]
	)

	// Delete existing Cluster
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s", c.HostURL, organizationId, projectId, clusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodDelete, SuccessStatus: http.StatusAccepted}
	_, err = c.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		nil,
		c.Token,
		nil,
	)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error initiating delete cluster request",
			fmt.Sprintf("Could not initiate delete cluster request. error: %v", errString),
		)
		return
	}

	if err = c.checkClusterStatus(ctx, organizationId, projectId, clusterId); err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			return
		}

		resp.Diagnostics.AddError(
			"Error Deleting Cluster",
			"Could not delete cluster id "+state.Id.String()+": "+errString,
		)
		return
	}
}

// ImportState imports a remote cluster that is not created by Terraform.
func (c *Cluster) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	// Retrieve import ID and save to id attribute
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// getCluster retrieves cluster information from the specified organization and project
// using the provided cluster ID by open-api call.
func (c *Cluster) getCluster(
	ctx context.Context, organizationId, projectId, clusterId string,
) (*clusterapi.GetClusterResponse, error) {
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s", c.HostURL, organizationId, projectId, clusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := c.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		nil,
		c.Token,
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", errors.ErrExecutingRequest, err)
	}

	clusterResp := clusterapi.GetClusterResponse{}
	err = json.Unmarshal(response.Body, &clusterResp)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", errors.ErrUnmarshallingResponse, err)
	}
	clusterResp.Etag = response.Response.Header.Get("ETag")
	return &clusterResp, nil
}

// retrieveCluster retrieves cluster information for a specified organization, project, and cluster ID.
func (c *Cluster) retrieveCluster(
	ctx context.Context, organizationId, projectId, clusterId string,
) (*providerschema.Cluster, error) {
	clusterResp, err := c.getCluster(ctx, organizationId, projectId, clusterId)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", errors.ErrNotFound, err)
	}

	audit := providerschema.NewCouchbaseAuditData(clusterResp.Audit)

	auditObj, diags := types.ObjectValueFrom(ctx, audit.AttributeTypes(), audit)
	if diags.HasError() {
		return nil, fmt.Errorf("%s: %w", errors.ErrUnableToConvertAuditData, err)
	}

	refreshedState, err := providerschema.NewCluster(ctx, clusterResp, organizationId, projectId, auditObj)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", errors.ErrRefreshingState, err)
	}
	return refreshedState, nil
}

// clusterStatusPollInterval and clusterStatusTimeout are overridden in tests to avoid waiting on real
// wall-clock time while exercising checkClusterStatus's polling loop.
var (
	clusterStatusPollInterval = time.Minute
	// Assuming 60 minutes is the max time deployment takes, can change after discussion.
	clusterStatusTimeout = time.Minute * 60
)

// checkClusterStatus monitors the status of a cluster creation, update and deletion operation for a specified
// organization, project, and cluster ID. It periodically fetches the cluster status using the `getCluster`
// function and waits until the cluster reaches a final state or until a specified timeout is reached.
// The function returns an error if the operation times out or encounters an error during status retrieval.
func (c *Cluster) checkClusterStatus(ctx context.Context, organizationId, projectId, ClusterId string) error {
	var (
		clusterResp *clusterapi.GetClusterResponse
		err         error
	)

	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(ctx, clusterStatusTimeout)
	defer cancel()

	ticker := time.NewTicker(clusterStatusPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("cluster creation status transition timed out after initiation, unexpected error: %w", err)
		case <-ticker.C:
			clusterResp, err = c.getCluster(ctx, organizationId, projectId, ClusterId)
			switch err {
			case nil:
				if clusterResp.CurrentState.Equal(clusterapi.Healthy) {
					return nil
				}

				if clusterapi.IsTerminalState(clusterResp.CurrentState) {
					return fmt.Errorf(
						"cluster operation failed, current state is %s", clusterResp.CurrentState,
					)
				}

				const msg = "waiting for cluster to complete the execution"
				tflog.Info(ctx, msg)
			default:
				// A not found error is terminal: the cluster no longer exists in the remote
				// server.  Delete relies on this to detect that the deletion completed, while
				// Create and Update report it as an error.  Any other error is treated as
				// transient and the status is polled again.
				if resourceNotFound, _ := api.CheckResourceNotFoundError(err); resourceNotFound {
					return err
				}

				tflog.Warn(ctx, "could not get cluster status.  retrying...")
				continue
			}
		}
	}
}

// morphToApiServiceGroups converts a provider cluster serviceGroups to an API-compatible list of service groups.
func (c *Cluster) morphToApiServiceGroups(plan providerschema.Cluster) ([]clusterapi.ServiceGroup, error) {
	var newServiceGroups []clusterapi.ServiceGroup
	for _, serviceGroup := range plan.ServiceGroups {
		numOfNodes := int(serviceGroup.NumOfNodes.ValueInt64())
		newServiceGroup := clusterapi.ServiceGroup{
			Node: &clusterapi.Node{
				Compute: clusterapi.Compute{
					Ram: int(serviceGroup.Node.Compute.Ram.ValueInt64()),
					Cpu: int(serviceGroup.Node.Compute.Cpu.ValueInt64()),
				},
			},
			NumOfNodes: &numOfNodes,
		}

		switch plan.CloudProvider.Type.ValueString() {
		case string(clusterapi.Aws):
			node := clusterapi.Node{}
			diskAws := clusterapi.DiskAWS{
				Type: clusterapi.DiskAWSType(serviceGroup.Node.Disk.Type.ValueString()),
			}

			if serviceGroup.Node != nil && !serviceGroup.Node.Disk.Storage.IsNull() {
				diskAws.Storage = int(serviceGroup.Node.Disk.Storage.ValueInt64())
			}

			if serviceGroup.Node != nil && !serviceGroup.Node.Disk.IOPS.IsNull() {
				diskAws.Iops = int(serviceGroup.Node.Disk.IOPS.ValueInt64())
			}

			err := node.FromDiskAWS(diskAws)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", errors.ErrConvertingServiceGroups, err)
			}
			newServiceGroup.Node.Disk = node.Disk

		case string(clusterapi.Azure):
			node := clusterapi.Node{}
			diskAzure := clusterapi.DiskAzure{
				Type: clusterapi.DiskAzureType(serviceGroup.Node.Disk.Type.ValueString()),
			}

			//only set values for Ultra type disk, not for Premium type
			if diskAzure.Type == clusterapi.Ultra {
				if serviceGroup.Node != nil && !serviceGroup.Node.Disk.Storage.IsNull() && !serviceGroup.Node.Disk.Storage.IsUnknown() {
					storage := int(serviceGroup.Node.Disk.Storage.ValueInt64())
					diskAzure.Storage = &storage
				}

				if serviceGroup.Node != nil && !serviceGroup.Node.Disk.IOPS.IsNull() && !serviceGroup.Node.Disk.IOPS.IsUnknown() {
					iops := int(serviceGroup.Node.Disk.IOPS.ValueInt64())
					diskAzure.Iops = &iops
				}
			}

			if serviceGroup.Node != nil && !serviceGroup.Node.Disk.Autoexpansion.IsNull() && !serviceGroup.Node.Disk.Autoexpansion.IsUnknown() {
				autoexpansion := serviceGroup.Node.Disk.Autoexpansion.ValueBool()
				diskAzure.Autoexpansion = &autoexpansion
			}

			if err := node.FromDiskAzure(diskAzure); err != nil {
				return nil, fmt.Errorf("%s: %w", errors.ErrConvertingServiceGroups, err)
			}
			newServiceGroup.Node.Disk = node.Disk

		case string(clusterapi.Gcp):
			var storage int
			var diskType clusterapi.DiskGCPType

			if serviceGroup.Node != nil {
				if !serviceGroup.Node.Disk.Storage.IsNull() && !serviceGroup.Node.Disk.Storage.IsUnknown() {
					storage = int(serviceGroup.Node.Disk.Storage.ValueInt64())
				}
				if !serviceGroup.Node.Disk.Type.IsNull() && !serviceGroup.Node.Disk.Type.IsUnknown() {
					diskType = clusterapi.DiskGCPType(serviceGroup.Node.Disk.Type.ValueString())
				}
				if !serviceGroup.Node.Disk.IOPS.IsNull() && !serviceGroup.Node.Disk.IOPS.IsUnknown() {
					return nil, fmt.Errorf("%s", errors.ErrGcpIopsCannotBeSet)
				}
			}
			node := clusterapi.Node{}
			err := node.FromDiskGCP(clusterapi.DiskGCP{
				Type:    diskType,
				Storage: storage,
			})
			if err != nil {
				return nil, fmt.Errorf("%s: %w", errors.ErrConvertingServiceGroups, err)
			}
			newServiceGroup.Node.Disk = node.Disk
		}
		var newServices []clusterapi.Service
		for _, service := range serviceGroup.Services {
			newService := service.ValueString()
			newServices = append(newServices, clusterapi.Service(newService))
		}
		newServiceGroup.Services = &newServices
		newServiceGroups = append(newServiceGroups, newServiceGroup)
	}
	return newServiceGroups, nil
}

// validateClusterUpdate checks if specific fields in a cluster can be updated and returns an error if not.
func (c *Cluster) validateClusterUpdate(plan, state providerschema.Cluster) error {
	var planOrganizationId, stateOrganizationId string
	if !plan.OrganizationId.IsNull() {
		planOrganizationId = plan.OrganizationId.ValueString()
	}

	if !state.OrganizationId.IsNull() {
		stateOrganizationId = state.OrganizationId.ValueString()
	}

	if planOrganizationId != stateOrganizationId {
		return errors.ErrUnableToUpdateOrganizationId
	}

	var planProjectId, stateProjectId string
	if !plan.ProjectId.IsNull() {
		planProjectId = plan.ProjectId.ValueString()
	}

	if !state.ProjectId.IsNull() {
		stateProjectId = state.ProjectId.ValueString()
	}

	if planProjectId != stateProjectId {
		return errors.ErrUnableToUpdateProjectId
	}

	var planAvailabilityType, stateAvailabilityType string
	if plan.Availability != nil && !plan.Availability.Type.IsNull() {
		planAvailabilityType = plan.Availability.Type.ValueString()
	}
	if state.Availability != nil && !state.Availability.Type.IsNull() {
		stateAvailabilityType = state.Availability.Type.ValueString()
	}

	if planAvailabilityType != stateAvailabilityType {
		return errors.ErrUnableToUpdateAvailabilityType
	}

	var planCloudProvider, stateCloudProvider providerschema.CloudProvider
	if plan.CloudProvider != nil {
		planCloudProvider = *plan.CloudProvider
	}
	if state.CloudProvider != nil {
		stateCloudProvider = *state.CloudProvider
	}

	if !reflect.DeepEqual(planCloudProvider, stateCloudProvider) {
		return errors.ErrUnableToUpdateCloudProvider
	}

	return nil
}

func (c *Cluster) validateCreateCluster(plan providerschema.Cluster) error {
	if plan.OrganizationId.IsNull() {
		return errors.ErrOrganizationIdMissing
	}
	if plan.ProjectId.IsNull() {
		return errors.ErrProjectIdMissing
	}
	if !plan.IfMatch.IsNull() && !plan.IfMatch.IsUnknown() {
		return errors.ErrIfMatchCannotBeSetWhileCreate
	}

	csp := plan.CloudProvider.Type.ValueString()
	switch csp {
	case string(clusterapi.Aws), string(clusterapi.Gcp), string(clusterapi.Azure):
		// continue
	default:
		return fmt.Errorf("invalid cloud provider type %s, must be either aws, gcp or azure", csp)
	}

	if csp != string(clusterapi.Azure) {
		for _, sg := range plan.ServiceGroups {
			// check if autoexpansion is set for AWS or GCP.
			if !sg.Node.Disk.Autoexpansion.IsNull() && !sg.Node.Disk.Autoexpansion.IsUnknown() {
				return fmt.Errorf("invalid configuration: Autoexpansion cannot be set for %s cloud provider", csp)
			}
		}
	}

	if csp == string(clusterapi.Gcp) {
		for _, sg := range plan.ServiceGroups {
			// check if iops is set for GCP.
			if !sg.Node.Disk.IOPS.IsNull() && !sg.Node.Disk.IOPS.IsUnknown() {
				return errors.ErrCannotSetIopsForGcp
			}
		}
	}

	if csp == string(clusterapi.Aws) {
		for _, sg := range plan.ServiceGroups {
			// storage and iops are declared Optional+Computed because the disk block is
			// shared by all three cloud providers, but AWS has no server-side default for
			// either. An attribute the practitioner leaves out is unknown here, and it is
			// sent as 0 because DiskAWS has plain int fields with no omitempty, so Capella
			// rejects the create with a range error naming a 0 nobody wrote. Reject it here
			// instead, naming the attribute that is actually missing.
			if sg.Node.Disk.Storage.IsNull() || sg.Node.Disk.Storage.IsUnknown() {
				return fmt.Errorf("invalid configuration: storage must be set for %s cloud provider", csp)
			}
			if sg.Node.Disk.IOPS.IsNull() || sg.Node.Disk.IOPS.IsUnknown() {
				return fmt.Errorf("invalid configuration: iops must be set for %s cloud provider", csp)
			}
		}
	}

	if err := validateZones(plan.CloudProvider.Type, plan.Availability.Type, plan.Zones); err != nil {
		return err
	}

	return c.validateClusterAttributesTrimmed(plan)
}

// ValidateConfig rejects invalid zones at plan time. The API silently ignores zones for
// GCP and Azure clusters, so that case must be caught by the provider.
func (c *Cluster) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var (
		cloudProviderType types.String
		availabilityType  types.String
		zones             types.Set
	)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("cloud_provider").AtName("type"), &cloudProviderType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("availability").AtName("type"), &availabilityType)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("zones"), &zones)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := validateZones(cloudProviderType, availabilityType, zones); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("zones"), "Invalid zones", err.Error())
	}
}

// zonesForState returns the zones to store: the zones the API returned, or the planned or
// prior zones when the API returned none (an API version that predates returning zones, or
// zones not yet known), otherwise configured zones would plan a replace. An empty set is
// always kept: zones = [] lets Capella choose, as before zones were read back, and storing
// the chosen zones would plan a replace against the configured [].
func zonesForState(apiZones, knownZones types.Set) types.Set {
	if knownZones.IsUnknown() {
		return apiZones
	}
	if apiZones.IsNull() || isEmptyZones(knownZones) {
		return knownZones
	}
	return apiZones
}

// compatibilityTypeForState keeps the known compatibility type when the API omits it, which it does
// for organizations without MongoDB compatibility, so a configured value doesn't read back as null.
func compatibilityTypeForState(apiCompatibilityType, knownCompatibilityType types.String) types.String {
	if !apiCompatibilityType.IsNull() || knownCompatibilityType.IsUnknown() {
		return apiCompatibilityType
	}

	return knownCompatibilityType
}

func isEmptyZones(zones types.Set) bool {
	return !zones.IsNull() && !zones.IsUnknown() && len(zones.Elements()) == 0
}

// validateZones skips any check whose inputs are not yet known, so it is safe to call at
// plan time. Region and compute availability per zone are left to the API. An empty set is
// accepted and treated as omitted, which earlier releases allowed for single AZ clusters.
func validateZones(cloudProviderType, availabilityType types.String, zones types.Set) error {
	if zones.IsNull() || zones.IsUnknown() || isEmptyZones(zones) {
		return nil
	}

	if !cloudProviderType.IsUnknown() && !cloudProviderType.IsNull() && cloudProviderType.ValueString() != string(clusterapi.Aws) {
		return fmt.Errorf("%w: got zones for a %s cluster", errors.ErrInvalidZones, cloudProviderType.ValueString())
	}

	elements := zones.Elements()
	for _, element := range elements {
		if element.IsUnknown() {
			return nil
		}
	}

	count := len(elements)
	if availabilityType.IsUnknown() || availabilityType.IsNull() {
		return nil
	}

	switch availabilityType.ValueString() {
	case string(clusterapi.Single):
		if count > 1 {
			return fmt.Errorf("%w: got %d zones for a single AZ cluster", errors.ErrInvalidZones, count)
		}
	case string(clusterapi.Multi):
		if count != 3 {
			return fmt.Errorf("%w: got %d zones for a multi AZ cluster", errors.ErrInvalidZones, count)
		}
	}
	return nil
}

func (c *Cluster) validateClusterAttributesTrimmed(plan providerschema.Cluster) error {
	if (!plan.Name.IsNull() && !plan.Name.IsUnknown()) && !providerschema.IsTrimmed(plan.Name.ValueString()) {
		return fmt.Errorf("name %s", errors.ErrNotTrimmed)
	}
	if (!plan.Description.IsNull() && !plan.Description.IsUnknown()) && !providerschema.IsTrimmed(plan.Description.ValueString()) {
		return fmt.Errorf("description %s", errors.ErrNotTrimmed)
	}
	return nil
}

// this function converts types.Object field to couchbaseServer field.
func getCouchbaseServer(
	ctx context.Context, config tfsdk.Config, diags *diag.Diagnostics,
) *providerschema.CouchbaseServer {
	var couchbaseServer *providerschema.CouchbaseServer
	diags.Append(config.GetAttribute(ctx, path.Root("couchbase_server"), &couchbaseServer)...)
	tflog.Info(ctx, fmt.Sprintf("couchbase_server: %+v", couchbaseServer))
	return couchbaseServer
}

func (c *Cluster) checkDisk(plan providerschema.Cluster) error {
	for _, serviceGroup := range plan.ServiceGroups {
		// Check if Disk.Type is not "Ultra" but either Storage or IOPS is non-null.
		if serviceGroup.Node.Disk.Type.ValueString() != string(clusterapi.Ultra) {
			if (!serviceGroup.Node.Disk.Storage.IsNull() && !serviceGroup.Node.Disk.Storage.IsUnknown()) || (!serviceGroup.Node.Disk.IOPS.IsNull() && !serviceGroup.Node.Disk.IOPS.IsUnknown()) {
				return fmt.Errorf("invalid configuration: Storage and IOPS cannot be specified when Disk.Type is Premium")
			}
		}
	}
	return nil
}

func (c *Cluster) checkDiskUpdate(plan providerschema.Cluster) error {
	for _, serviceGroup := range plan.ServiceGroups {
		// Check if Disk.Type is not "Ultra" but either Storage or IOPS is non-null.
		if serviceGroup.Node.Disk.Type.ValueString() != string(clusterapi.Ultra) {
			if (!serviceGroup.Node.Disk.Storage.IsNull() && !serviceGroup.Node.Disk.Storage.IsUnknown()) || (!serviceGroup.Node.Disk.IOPS.IsNull() && !serviceGroup.Node.Disk.IOPS.IsUnknown()) {
				// Check what is coming from the existing plan, throw error, if non-default values.
				if !isDefaultStorageAndIOPS(serviceGroup.Node.Disk.Type, serviceGroup.Node.Disk.Storage, serviceGroup.Node.Disk.IOPS) {
					return fmt.Errorf("invalid configuration: Storage and IOPS cannot be specified when Disk.Type is Premium")
				}
			}
		}
	}
	return nil
}

// Helper function to check if Storage and IOPS are set to default values.
func isDefaultStorageAndIOPS(diskType types.String, storage types.Int64, iops types.Int64) bool {
	switch diskType.ValueString() {
	case string(clusterapi.P6):
		return storage.ValueInt64() == clusterapi.DefaultP6Storage && iops.ValueInt64() == clusterapi.DefaultP6IOPS
	case string(clusterapi.P10):
		return storage.ValueInt64() == clusterapi.DefaultP10Storage && iops.ValueInt64() == clusterapi.DefaultP10IOPS
	case string(clusterapi.P15):
		return storage.ValueInt64() == clusterapi.DefaultP15Storage && iops.ValueInt64() == clusterapi.DefaultP15IOPS
	case string(clusterapi.P20):
		return storage.ValueInt64() == clusterapi.DefaultP20Storage && iops.ValueInt64() == clusterapi.DefaultP20IOPS
	case string(clusterapi.P30):
		return storage.ValueInt64() == clusterapi.DefaultP30Storage && iops.ValueInt64() == clusterapi.DefaultP30IOPS
	case string(clusterapi.P40):
		return storage.ValueInt64() == clusterapi.DefaultP40Storage && iops.ValueInt64() == clusterapi.DefaultP40IOPS
	case string(clusterapi.P50):
		return storage.ValueInt64() == clusterapi.DefaultP50Storage && iops.ValueInt64() == clusterapi.DefaultP50IOPS
	case string(clusterapi.P60):
		return storage.ValueInt64() == clusterapi.DefaultP60Storage && iops.ValueInt64() == clusterapi.DefaultP60IOPS
	}

	return false
}
