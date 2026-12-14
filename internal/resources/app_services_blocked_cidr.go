package resources

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	_ resource.Resource                = (*AppServicesBlockedCidr)(nil)
	_ resource.ResourceWithConfigure   = (*AppServicesBlockedCidr)(nil)
	_ resource.ResourceWithImportState = (*AppServicesBlockedCidr)(nil)
)

// AppServicesBlockedCidr is the resource implementation for a CIDR blocked from the public API of an App Service.
type AppServicesBlockedCidr struct {
	*providerschema.Data
}

// NewAppServicesBlockedCidr is used in (p *capellaProvider) Resources for building the provider.
func NewAppServicesBlockedCidr() resource.Resource {
	return &AppServicesBlockedCidr{}
}

// Metadata returns the App Service blocked CIDR resource type name.
func (a *AppServicesBlockedCidr) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_services_blocked_cidr"
}

// Schema defines the schema for the App Service blocked CIDR resource.
func (a *AppServicesBlockedCidr) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = AppServicesBlockedCidrSchema()
}

// Configure is used to configure the App Service blocked CIDR resource with the provider data.
func (a *AppServicesBlockedCidr) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

	a.Data = data
}

// Create is used to create a new App Service blocked CIDR.
func (a *AppServicesBlockedCidr) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.AppServiceCIDR
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = plan.OrganizationId.ValueString()
		projectId      = plan.ProjectId.ValueString()
		clusterId      = plan.ClusterId.ValueString()
		appServiceId   = plan.AppServiceId.ValueString()
	)

	// A blocked CIDR has the same request body as an allowed CIDR.
	createReq := api.CreateAllowedCIDRRequest{
		Cidr:      plan.Cidr.ValueString(),
		Comment:   plan.Comment.ValueString(),
		ExpiresAt: plan.ExpiresAt.ValueString(),
	}

	url := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/blockedcidrs",
		a.HostURL,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
	)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPost, SuccessStatus: http.StatusCreated}
	response, err := a.ClientV1.ExecuteWithRetry(ctx, cfg, createReq, a.Token, nil)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Creating App Service Blocked CIDR",
			"Could not create App Service blocked CIDR, unexpected error: "+api.ParseError(err),
		)
		return
	}

	var createResp api.AppServiceAllowedCIDRResponse
	if err = json.Unmarshal(response.Body, &createResp); err != nil {
		resp.Diagnostics.AddError(
			"Error Unmarshalling App Service Blocked CIDR Response",
			"Could not unmarshal App Service blocked CIDR response, unexpected error: "+err.Error(),
		)
		return
	}

	// Save the ID first, so that Terraform tracks the blocked CIDR even if the refresh below fails.
	diags := resp.State.Set(ctx, initializeAllowedCIDRWithPlanAndId(plan, createResp.Id))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	refreshedState, err := a.refreshBlockedCidr(ctx, organizationId, projectId, clusterId, appServiceId, createResp.Id)
	if err != nil {
		resp.Diagnostics.AddWarning(
			"Error Reading App Service Blocked CIDR After Creation",
			"The blocked CIDR "+createResp.Id+" was created, but it could not be read: "+api.ParseError(err),
		)
		return
	}

	// The API can return expires_at in a different time zone, so keep the planned value.
	refreshedState.ExpiresAt = plan.ExpiresAt

	// The API omits an empty comment, so keep comment = "" from the plan.
	if refreshedState.Comment.IsNull() && plan.Comment.ValueString() == "" {
		refreshedState.Comment = plan.Comment
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// refreshBlockedCidr lists the blocked CIDRs of the App Service and returns the one with the ID blockedCidrId.
// It returns errors.ErrNotFound if the App Service does not have that blocked CIDR.
func (a *AppServicesBlockedCidr) refreshBlockedCidr(ctx context.Context, organizationId, projectId, clusterId, appServiceId, blockedCidrId string) (*providerschema.AppServiceCIDR, error) {
	url := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/blockedcidrs",
		a.HostURL,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
	)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	blockedCidrs, err := api.GetPaginated[[]api.AppServiceAllowedCIDRResponse](ctx, a.ClientV1, a.Token, cfg, api.SortById)
	if err != nil {
		return nil, err
	}

	for _, blockedCidr := range blockedCidrs {
		if blockedCidr.Id != blockedCidrId {
			continue
		}

		audit := providerschema.NewCouchbaseAuditData(blockedCidr.Audit)
		auditObj, diags := types.ObjectValueFrom(ctx, audit.AttributeTypes(), audit)
		if diags.HasError() {
			return nil, fmt.Errorf("%w: %v", errors.ErrUnableToConvertAuditData, diags.Errors())
		}

		state := providerschema.AppServiceCIDR{
			Id:             types.StringValue(blockedCidr.Id),
			OrganizationId: types.StringValue(organizationId),
			ProjectId:      types.StringValue(projectId),
			ClusterId:      types.StringValue(clusterId),
			AppServiceId:   types.StringValue(appServiceId),
			Cidr:           types.StringValue(blockedCidr.Cidr),
			Audit:          auditObj,
		}
		if blockedCidr.Comment != "" {
			state.Comment = types.StringValue(blockedCidr.Comment)
		}
		if blockedCidr.ExpiresAt != "" {
			state.ExpiresAt = types.StringValue(blockedCidr.ExpiresAt)
		}
		return &state, nil
	}

	return nil, errors.ErrNotFound
}

// Read is used to read an existing App Service blocked CIDR and set the state.
func (a *AppServicesBlockedCidr) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.AppServiceCIDR
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	organizationId, projectId, clusterId, appServiceId, blockedCidrId, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Validating App Service Blocked CIDR State",
			"Could not validate App Service blocked CIDR: "+err.Error(),
		)
		return
	}

	refreshedState, err := a.refreshBlockedCidr(ctx, organizationId, projectId, clusterId, appServiceId, blockedCidrId)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound || stderrors.Is(err, errors.ErrNotFound) {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Error Reading App Service Blocked CIDR",
			"Could not read App Service blocked CIDR "+blockedCidrId+": "+errString,
		)
		return
	}

	// The API can return expires_at in a different time zone, so keep the value in state.
	// On import the state has no expires_at, so keep the value from the API.
	if !state.ExpiresAt.IsNull() {
		refreshedState.ExpiresAt = state.ExpiresAt
	}

	// The API omits an empty comment, so keep comment = "" from the state.
	if refreshedState.Comment.IsNull() && state.Comment.ValueString() == "" {
		refreshedState.Comment = state.Comment
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Update is not supported for App Service blocked CIDRs.
// All the attributes force a replacement, so Terraform never calls Update.
func (a *AppServicesBlockedCidr) Update(_ context.Context, _ resource.UpdateRequest, _ *resource.UpdateResponse) {
}

// Delete is used to delete an existing App Service blocked CIDR.
func (a *AppServicesBlockedCidr) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.AppServiceCIDR
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	organizationId, projectId, clusterId, appServiceId, blockedCidrId, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Validating App Service Blocked CIDR State",
			"Could not validate App Service blocked CIDR: "+err.Error(),
		)
		return
	}

	url := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/blockedcidrs/%s",
		a.HostURL,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
		blockedCidrId,
	)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodDelete, SuccessStatus: http.StatusNoContent}
	_, err = a.ClientV1.ExecuteWithRetry(ctx, cfg, nil, a.Token, nil)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			return
		}
		resp.Diagnostics.AddError(
			"Error Deleting App Service Blocked CIDR",
			"Could not delete App Service blocked CIDR "+blockedCidrId+": "+errString,
		)
	}
}

// ImportState imports an App Service blocked CIDR.
// The import ID has the format id=<id>,app_service_id=<id>,cluster_id=<id>,project_id=<id>,organization_id=<id>.
func (a *AppServicesBlockedCidr) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
