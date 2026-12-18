package resources

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	bucketapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/bucket"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/utils"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                = &Bucket{}
	_ resource.ResourceWithConfigure   = &Bucket{}
	_ resource.ResourceWithImportState = &Bucket{}
)

const errorMessageAfterBucketCreation = "Bucket creation is successful, but encountered an error while checking the current" +
	" state of the bucket. Please run `terraform plan` after 1-2 minutes to know the" +
	" current bucket state. Additionally, run `terraform apply --refresh-only` to update" +
	" the state from remote, unexpected error: "

const errorMessageWhileBucketCreation = "There is an error during bucket creation. Please check in Capella to see if any hanging resources" +
	" have been created, unexpected error: "

const warningClusterUnavailableOnRead = "The cluster is not available, so the last known state is kept. " +
	"Changes made outside Terraform are not detected until the cluster is available again, error: "

// Bucket is the bucket resource implementation.
type Bucket struct {
	*providerschema.Data
}

// NewBucket is a helper function to simplify the provider implementation.
func NewBucket() resource.Resource {
	return &Bucket{}
}

// Metadata returns the Bucket resource type name.
func (c *Bucket) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bucket"
}

// Schema defines the schema for the Bucket resource.
func (c *Bucket) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = BucketSchema()
}

// Create creates a new Bucket.
func (c *Bucket) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.Bucket
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)

	if resp.Diagnostics.HasError() {
		return
	}

	BucketRequest := bucketapi.CreateBucketRequest{
		Name: plan.Name.ValueString(),
	}

	// Check for optional fields
	if !plan.StorageBackend.IsNull() && !plan.StorageBackend.IsUnknown() {
		BucketRequest.StorageBackend = plan.StorageBackend.ValueStringPointer()
	}

	if !plan.MemoryAllocationInMB.IsNull() && !plan.MemoryAllocationInMB.IsUnknown() {
		BucketRequest.MemoryAllocationInMb = plan.MemoryAllocationInMB.ValueInt64Pointer()
	}

	if !plan.BucketConflictResolution.IsNull() && !plan.BucketConflictResolution.IsUnknown() {
		BucketRequest.BucketConflictResolution = plan.BucketConflictResolution.ValueStringPointer()
	}

	if !plan.DurabilityLevel.IsNull() && !plan.DurabilityLevel.IsUnknown() {
		BucketRequest.DurabilityLevel = plan.DurabilityLevel.ValueStringPointer()
	}

	if !plan.Replicas.IsNull() && !plan.Replicas.IsUnknown() {
		BucketRequest.Replicas = plan.Replicas.ValueInt64Pointer()
	}

	if !plan.Flush.IsNull() && !plan.Flush.IsUnknown() {
		BucketRequest.Flush = plan.Flush.ValueBoolPointer()
	}

	if !plan.TimeToLiveInSeconds.IsNull() && !plan.TimeToLiveInSeconds.IsUnknown() {
		BucketRequest.TimeToLiveInSeconds = plan.TimeToLiveInSeconds.ValueInt64Pointer()
	}

	if !plan.EvictionPolicy.IsNull() && !plan.EvictionPolicy.IsUnknown() {
		BucketRequest.EvictionPolicy = plan.EvictionPolicy.ValueStringPointer()
	}

	if !plan.Type.IsNull() && !plan.Type.IsUnknown() {
		BucketRequest.Type = plan.Type.ValueStringPointer()
	}

	if !plan.Vbuckets.IsNull() && !plan.Vbuckets.IsUnknown() {
		BucketRequest.Vbuckets = plan.Vbuckets.ValueInt64()
	}

	// 0 is the default; not sent because servers before 8.5 reject the field.
	if plan.ThrottleReserved.ValueInt64() > 0 {
		BucketRequest.ThrottleReserved = utils.Uint64PointerIfKnown(plan.ThrottleReserved)
	}
	BucketRequest.ThrottleHardLimit = utils.Uint64PointerIfKnown(plan.ThrottleHardLimit)

	if err := c.validateCreateBucket(plan); err != nil {
		resp.Diagnostics.AddError(
			"Error creating bucket",
			"Could not create bucket, unexpected error: "+err.Error(),
		)
		return
	}

	var organizationId = plan.OrganizationId.ValueString()
	var projectId = plan.ProjectId.ValueString()
	var clusterId = plan.ClusterId.ValueString()

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/buckets", c.HostURL, organizationId, projectId, clusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPost, SuccessStatus: http.StatusCreated}
	response, err := c.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		BucketRequest,
		c.Token,
		nil,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating bucket",
			errorMessageWhileBucketCreation+api.ParseError(err),
		)
		return
	}

	BucketResponse := bucketapi.GetBucketResponse{}
	err = json.Unmarshal(response.Body, &BucketResponse)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating bucket",
			errorMessageWhileBucketCreation+"error during unmarshalling: "+err.Error(),
		)
		return
	}

	diags = resp.State.Set(ctx, initializeBucketWithPlanAndId(plan, BucketResponse.Id))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	refreshedState, err := c.retrieveBucket(ctx, organizationId, projectId, clusterId, BucketResponse.Id)
	if err != nil {
		resp.Diagnostics.AddWarning(
			"Error creating bucket",
			errorMessageAfterBucketCreation+api.ParseError(err),
		)
		return
	}

	// Set state to fully populated data
	diags = resp.State.Set(ctx, refreshedState)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Configure It adds the provider configured api to the project resource.
func (c *Bucket) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Read reads the bucket information.
func (c *Bucket) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.Bucket
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Bucket in Capella",
			"Could not read Capella Bucket with ID "+state.Id.String()+": "+err.Error(),
		)
		return
	}

	var (
		organizationId = IDs[providerschema.OrganizationId]
		projectId      = IDs[providerschema.ProjectId]
		clusterId      = IDs[providerschema.ClusterId]
		bucketId       = IDs[providerschema.Id]
	)

	refreshedState, err := c.retrieveBucket(ctx, organizationId, projectId, clusterId, bucketId)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		// Keep the last known state so that plan still works while the cluster is turned off.
		// An import has no state to keep, so it still fails.
		if isClusterUnavailableError(err) && !state.OrganizationId.IsNull() {
			resp.Diagnostics.AddWarning("Bucket not refreshed", warningClusterUnavailableOnRead+errString)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading bucket",
			"Could not read bucket with id "+state.Id.String()+": "+errString,
		)
		return
	}

	diags = resp.State.Set(ctx, &refreshedState)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// Delete deletes the bucket.
func (r *Bucket) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.Bucket
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if state.OrganizationId.IsNull() {
		resp.Diagnostics.AddError(
			"Error deleting bucket",
			"Could not delete bucket, unexpected error: "+errors.ErrOrganizationIdCannotBeEmpty.Error(),
		)
		return
	}
	var organizationId = state.OrganizationId.ValueString()

	if state.ProjectId.IsNull() {
		resp.Diagnostics.AddError(
			"Error deleting bucket",
			"Could not delete bucket, unexpected error: "+errors.ErrProjectIdCannotBeEmpty.Error(),
		)
		return
	}
	var projectId = state.ProjectId.ValueString()

	if state.ClusterId.IsNull() {
		resp.Diagnostics.AddError(
			"Error deleting bucket",
			"Could not delete bucket, unexpected error: "+errors.ErrClusterIdCannotBeEmpty.Error(),
		)
		return
	}
	var clusterId = state.ClusterId.ValueString()

	if state.Id.IsNull() {
		resp.Diagnostics.AddError(
			"Error deleting bucket",
			"Could not delete bucket, unexpected error: "+errors.ErrClusterIdCannotBeEmpty.Error(),
		)
		return
	}
	var bucketId = state.Id.ValueString()

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/buckets/%s", r.HostURL, organizationId, projectId, clusterId, bucketId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodDelete, SuccessStatus: http.StatusNoContent}
	_, err := r.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		nil,
		r.Token,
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
			"Error Deleting the Bucket",
			"Could not delete Bucket associated with cluster "+clusterId+": "+errString,
		)
		return
	}
}

// ImportState imports a remote cluster that is not created by Terraform.
func (c *Bucket) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// Retrieve import ID and save to id attribute
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// isClusterUnavailableError reports whether the API rejected the request because the cluster is
// turned off or in another state that blocks reads.
func isClusterUnavailableError(err error) bool {
	var apiError *api.Error
	return stderrors.As(err, &apiError) &&
		apiError.HttpStatusCode == http.StatusUnprocessableEntity &&
		strings.Contains(apiError.Message, "Temporarily unavailable while the Cluster is in the")
}

// retrieveBucket retrieves bucket information for a specified organization, project, cluster and bucket ID.
func (c *Bucket) retrieveBucket(
	ctx context.Context, organizationId, projectId, clusterId, bucketId string,
) (*providerschema.OneBucket, error) {
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/buckets/%s", c.HostURL, organizationId, projectId, clusterId, bucketId)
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

	bucketResp := bucketapi.GetBucketResponse{}
	err = json.Unmarshal(response.Body, &bucketResp)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", errors.ErrUnmarshallingResponse, err)
	}

	throttleReserved, err := providerschema.ThrottleReservedValue(bucketResp.ThrottleReserved)
	if err != nil {
		return nil, err
	}

	refreshedState := providerschema.OneBucket{
		Id:                       types.StringValue(bucketResp.Id),
		Name:                     types.StringValue(bucketResp.Name),
		OrganizationId:           types.StringValue(organizationId),
		ProjectId:                types.StringValue(projectId),
		ClusterId:                types.StringValue(clusterId),
		Type:                     types.StringValue(bucketResp.Type),
		StorageBackend:           types.StringValue(bucketResp.StorageBackend),
		Vbuckets:                 types.Int64Value(bucketResp.Vbuckets),
		MemoryAllocationInMB:     types.Int64Value(bucketResp.MemoryAllocationInMb),
		BucketConflictResolution: types.StringValue(bucketResp.BucketConflictResolution),
		DurabilityLevel:          types.StringValue(bucketResp.DurabilityLevel),
		Replicas:                 types.Int64Value(bucketResp.Replicas),
		Flush:                    types.BoolValue(bucketResp.Flush),
		TimeToLiveInSeconds:      types.Int64Value(bucketResp.TimeToLiveInSeconds),
		EvictionPolicy:           types.StringValue(bucketResp.EvictionPolicy),
		ThrottleReserved:         throttleReserved,
		ThrottleHardLimit:        providerschema.ThrottleHardLimitValue(bucketResp.ThrottleHardLimit),
		Stats: &providerschema.Stats{
			ItemCount:       types.Int64Value(bucketResp.Stats.ItemCount),
			OpsPerSecond:    types.Int64Value(bucketResp.Stats.OpsPerSecond),
			DiskUsedInMiB:   types.Int64Value(bucketResp.Stats.DiskUsedInMib),
			MemoryUsedInMiB: types.Int64Value(bucketResp.Stats.MemoryUsedInMib),
		},
	}

	return &refreshedState, nil
}

// Update updates the bucket.
func (c *Bucket) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state providerschema.Bucket
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	diags = req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := plan.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Bucket in Capella",
			"Could not read Capella Bucket with ID "+plan.Id.String()+": "+err.Error(),
		)
		return
	}

	var (
		organizationId = IDs[providerschema.OrganizationId]
		projectId      = IDs[providerschema.ProjectId]
		clusterId      = IDs[providerschema.ClusterId]
		bucketId       = IDs[providerschema.Id]
	)

	// Plan values. Each field relies on useStateForUnknown in the schema to have already
	// resolved an unconfigured value back to prior state; without it this sends "" or 0.
	bucketUpdateRequest := bucketapi.PutBucketRequest{
		MemoryAllocationInMb: plan.MemoryAllocationInMB.ValueInt64(),
		DurabilityLevel:      plan.DurabilityLevel.ValueString(),
		Replicas:             plan.Replicas.ValueInt64(),
		Flush:                plan.Flush.ValueBool(),
		TimeToLiveInSeconds:  plan.TimeToLiveInSeconds.ValueInt64(),
	}
	setThrottleUpdates(&bucketUpdateRequest, plan, state)

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/buckets/%s", c.HostURL, organizationId, projectId, clusterId, bucketId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	_, err = c.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		bucketUpdateRequest,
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
			"Error updating bucket",
			"Could not update bucket, unexpected error: "+bucketId+": "+errString,
		)
		return
	}

	currentState, err := c.retrieveBucket(ctx, organizationId, projectId, clusterId, bucketId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating bucket",
			"Could not update Capella bucket with ID "+bucketId+": "+api.ParseError(err),
		)
		return
	}

	// Set state to fully populated data
	diags = resp.State.Set(ctx, currentState)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
}

// initializeBucketWithPlanAndId initializes an instance of providerschema.Bucket
// with the specified plan and ID. It marks all computed fields as null.
func initializeBucketWithPlanAndId(plan providerschema.Bucket, id string) providerschema.Bucket {
	plan.Id = types.StringValue(id)
	if plan.StorageBackend.IsNull() || plan.StorageBackend.IsUnknown() {
		plan.StorageBackend = types.StringNull()
	}
	if plan.EvictionPolicy.IsNull() || plan.EvictionPolicy.IsUnknown() {
		plan.EvictionPolicy = types.StringNull()
	}
	if plan.MemoryAllocationInMB.IsNull() || plan.MemoryAllocationInMB.IsUnknown() {
		plan.MemoryAllocationInMB = types.Int64Null()
	}
	if plan.BucketConflictResolution.IsNull() || plan.BucketConflictResolution.IsUnknown() {
		plan.BucketConflictResolution = types.StringNull()
	}
	if plan.DurabilityLevel.IsNull() || plan.DurabilityLevel.IsUnknown() {
		plan.DurabilityLevel = types.StringNull()
	}
	if plan.Replicas.IsNull() || plan.Replicas.IsUnknown() {
		plan.Replicas = types.Int64Null()
	}
	if plan.Flush.IsNull() || plan.Flush.IsUnknown() {
		plan.Flush = types.BoolNull()
	}
	if plan.TimeToLiveInSeconds.IsNull() || plan.TimeToLiveInSeconds.IsUnknown() {
		plan.TimeToLiveInSeconds = types.Int64Null()
	}
	if plan.Type.IsNull() || plan.Type.IsUnknown() {
		plan.Type = types.StringNull()
	}
	if plan.Vbuckets.IsNull() || plan.Vbuckets.IsUnknown() {
		plan.Vbuckets = types.Int64Null()
	}

	plan.Stats = types.ObjectNull(providerschema.Stats{}.AttributeTypes())
	return plan
}

// setThrottleUpdates sends only changed throttle fields, so updates still work before 8.5.
func setThrottleUpdates(req *bucketapi.PutBucketRequest, plan, state providerschema.Bucket) {
	// Null prior state (pre-upgrade) counts as 0.
	if plan.ThrottleReserved.ValueInt64() != state.ThrottleReserved.ValueInt64() {
		req.ThrottleReserved = utils.Uint64PointerIfKnown(plan.ThrottleReserved)
	}

	if plan.ThrottleHardLimit.IsUnknown() || plan.ThrottleHardLimit.Equal(state.ThrottleHardLimit) {
		return
	}
	if plan.ThrottleHardLimit.IsNull() {
		noLimit := bucketapi.NoThrottleHardLimit
		req.ThrottleHardLimit = &noLimit
		return
	}
	req.ThrottleHardLimit = utils.Uint64PointerIfKnown(plan.ThrottleHardLimit)
}

func (r *Bucket) validateCreateBucket(plan providerschema.Bucket) error {
	if plan.OrganizationId.IsNull() {
		return errors.ErrOrganizationIdMissing
	}
	if plan.ProjectId.IsNull() {
		return errors.ErrProjectIdMissing
	}
	if plan.ClusterId.IsNull() {
		return errors.ErrClusterIdMissing
	}
	return r.validateBucketAttributesTrimmed(plan)
}

func (r *Bucket) validateBucketAttributesTrimmed(plan providerschema.Bucket) error {
	if (!plan.Name.IsNull() && !plan.Name.IsUnknown()) && !providerschema.IsTrimmed(plan.Name.ValueString()) {
		return fmt.Errorf("name %s", errors.ErrNotTrimmed)
	}
	return nil
}
