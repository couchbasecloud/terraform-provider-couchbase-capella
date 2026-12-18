package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	bucketapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/bucket"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/utils"
)

var (
	_ resource.Resource                = &BucketRateLimiting{}
	_ resource.ResourceWithConfigure   = &BucketRateLimiting{}
	_ resource.ResourceWithImportState = &BucketRateLimiting{}
)

const errorMessageAfterBucketRateLimitingCreation = "Bucket rate limiting settings were applied, but encountered an error while checking the current" +
	" state of the settings. Please run `terraform plan` after 1-2 minutes to know the" +
	" current state of the settings. Additionally, run `terraform apply --refresh-only` to update" +
	" the state from remote, unexpected error: "

// BucketRateLimiting is the bucket rate limiting settings resource implementation.
type BucketRateLimiting struct {
	*providerschema.Data
}

func NewBucketRateLimiting() resource.Resource {
	return &BucketRateLimiting{}
}

// Metadata returns the bucket rate limiting resource type name.
func (b *BucketRateLimiting) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bucket_rate_limiting"
}

// Schema defines the schema for the bucket rate limiting resource.
func (b *BucketRateLimiting) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = BucketRateLimitingSchema()
}

// Configure adds the provider configured client to the bucket rate limiting resource.
func (b *BucketRateLimiting) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

	b.Data = data
}

// Create applies the settings with a PUT; there is no create endpoint.
func (b *BucketRateLimiting) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.BucketRateLimiting
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = plan.OrganizationId.ValueString()
		projectId      = plan.ProjectId.ValueString()
		clusterId      = plan.ClusterId.ValueString()
	)

	if err := b.putSettings(ctx, organizationId, projectId, clusterId, newBucketRateLimitingRequest(plan)); err != nil {
		resp.Diagnostics.AddError(
			"Error creating bucket rate limiting settings",
			"Could not apply bucket rate limiting settings, unexpected error: "+api.ParseError(err),
		)
		return
	}

	currentState, err := b.retrieveSettings(ctx, organizationId, projectId, clusterId)
	if err != nil {
		resp.Diagnostics.AddWarning(
			"Error creating bucket rate limiting settings",
			errorMessageAfterBucketRateLimitingCreation+api.ParseError(err),
		)
		// Keep the plan in state for the next refresh.
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, currentState)...)
}

// Read retrieves the bucket rate limiting settings.
func (b *BucketRateLimiting) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.BucketRateLimiting
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading bucket rate limiting settings",
			"Could not read bucket rate limiting settings: "+err.Error(),
		)
		return
	}

	refreshedState, err := b.retrieveSettings(ctx, IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.Id])
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error reading bucket rate limiting settings",
			"Could not read bucket rate limiting settings: "+errString,
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Update replaces the bucket rate limiting settings.
func (b *BucketRateLimiting) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan providerschema.BucketRateLimiting
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = plan.OrganizationId.ValueString()
		projectId      = plan.ProjectId.ValueString()
		clusterId      = plan.ClusterId.ValueString()
	)

	if err := b.putSettings(ctx, organizationId, projectId, clusterId, newBucketRateLimitingRequest(plan)); err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error updating bucket rate limiting settings",
			"Could not update bucket rate limiting settings, unexpected error: "+errString,
		)
		return
	}

	currentState, err := b.retrieveSettings(ctx, organizationId, projectId, clusterId)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating bucket rate limiting settings",
			"Could not read bucket rate limiting settings after update: "+api.ParseError(err),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, currentState)...)
}

// Delete resets the cluster to the defaults with an empty PUT; there is no DELETE.
func (b *BucketRateLimiting) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.BucketRateLimiting
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := b.putSettings(
		ctx,
		state.OrganizationId.ValueString(),
		state.ProjectId.ValueString(),
		state.ClusterId.ValueString(),
		struct{}{},
	)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting bucket rate limiting settings",
			"Could not reset bucket rate limiting settings, unexpected error: "+errString,
		)
		return
	}
}

// ImportState takes id=<cluster_id>,project_id=<uuid>,organization_id=<uuid>.
func (b *BucketRateLimiting) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("cluster_id"), req, resp)
}

func newBucketRateLimitingRequest(plan providerschema.BucketRateLimiting) bucketapi.BucketRateLimiting {
	return bucketapi.BucketRateLimiting{
		ThrottleEnabled: plan.ThrottleEnabled.ValueBool(),
		NodeCapacity:    utils.Uint64PointerIfKnown(plan.NodeCapacity),
	}
}

func (b *BucketRateLimiting) settingsURL(organizationId, projectId, clusterId string) string {
	return fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/bucketRateLimiting", b.HostURL, organizationId, projectId, clusterId)
}

func (b *BucketRateLimiting) putSettings(ctx context.Context, organizationId, projectId, clusterId string, body any) error {
	cfg := api.EndpointCfg{Url: b.settingsURL(organizationId, projectId, clusterId), Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	_, err := b.ClientV1.ExecuteWithRetry(ctx, cfg, body, b.Token, nil)
	return err
}

func (b *BucketRateLimiting) retrieveSettings(ctx context.Context, organizationId, projectId, clusterId string) (*providerschema.BucketRateLimiting, error) {
	cfg := api.EndpointCfg{Url: b.settingsURL(organizationId, projectId, clusterId), Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := b.ClientV1.ExecuteWithRetry(ctx, cfg, nil, b.Token, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrExecutingRequest, err)
	}

	settings := bucketapi.BucketRateLimiting{}
	if err := json.Unmarshal(response.Body, &settings); err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrUnmarshallingResponse, err)
	}

	return &providerschema.BucketRateLimiting{
		OrganizationId:  types.StringValue(organizationId),
		ProjectId:       types.StringValue(projectId),
		ClusterId:       types.StringValue(clusterId),
		ThrottleEnabled: types.BoolValue(settings.ThrottleEnabled),
		NodeCapacity:    utils.Int64ValueFromUint64Ptr(settings.NodeCapacity),
	}, nil
}
