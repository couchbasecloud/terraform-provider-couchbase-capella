package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/app_endpoints"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ resource.Resource                   = &AppEndpoint{}
	_ resource.ResourceWithConfigure      = &AppEndpoint{}
	_ resource.ResourceWithImportState    = &AppEndpoint{}
	_ resource.ResourceWithModifyPlan     = &AppEndpoint{}
	_ resource.ResourceWithValidateConfig = &AppEndpoint{}
)

const errorAppEndpointCreation = "There is an error during App Endpoint creation. unexpected error: "

const errorAppEndpointRefresh = "App Endpoint was created, but terraform encountered an error while checking the current" +
	" state of the App Endpoint. Please run `terraform plan` after 1-2 minutes to know the" +
	" current state. Additionally, run `terraform apply --refresh-only` to update" +
	" the state from remote, unexpected error: "

// AppEndpoint is the AppEndpoint implementation.
type AppEndpoint struct {
	*providerschema.Data
}

// NewAppEndpoint is a helper function to simplify the provider implementation.
func NewAppEndpoint() resource.Resource {
	return &AppEndpoint{}
}

// Metadata returns the App Endpoint resource type name.
func (a *AppEndpoint) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_endpoint"
}

// Schema defines the schema for AppEndpoint.
func (a *AppEndpoint) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = AppEndpointSchema()
}

func (a *AppEndpoint) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config providerschema.AppEndpoint
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Cors == nil {
		return
	}

	// Defer validation until Terraform resolves expressions that determine whether CORS is disabled.
	if config.Cors.Disabled.IsUnknown() {
		return
	}

	if !config.Cors.Disabled.IsNull() && config.Cors.Disabled.ValueBool() {
		validateDisabledCors(config.Cors, resp)
		return
	}

	// Origin may be populated by an expression that is unknown during config validation.
	if config.Cors.Origin.IsUnknown() {
		return
	}

	if config.Cors.Origin.IsNull() || len(config.Cors.Origin.Elements()) == 0 {
		resp.Diagnostics.AddAttributeError(
			path.Root("cors").AtName("origin"),
			"Missing Attribute Configuration",
			"Expected cors.origin to be configured with at least 1 value when cors.disabled is not true.",
		)
	}
}

// validateDisabledCors rejects a cors block that disables CORS while another cors attribute
// still carries a value. The API refuses the two kinds of attribute differently, so each
// carries its own reason: origin, login_origin and max_age are rejected outright, while
// headers is accepted and discarded, which would surface later as drift.
func validateDisabledCors(cors *providerschema.AppEndpointCors, resp *resource.ValidateConfigResponse) {
	const (
		conflictDetail = "Expected cors.%s to be %s when cors.disabled is true. %s"

		rejectedByAPI = "The App Endpoint API rejects a request that disables CORS while this attribute is set."

		discardedByAPI = "The App Endpoint API accepts this attribute when CORS is disabled but discards it, " +
			"leaving the configuration permanently out of sync with the App Endpoint."
	)

	for _, attribute := range []struct {
		name   string
		value  types.Set
		reason string
	}{
		{"origin", cors.Origin, rejectedByAPI},
		{"login_origin", cors.LoginOrigin, rejectedByAPI},
		{"headers", cors.Headers, discardedByAPI},
	} {
		if attribute.value.IsNull() || attribute.value.IsUnknown() || len(attribute.value.Elements()) == 0 {
			continue
		}

		resp.Diagnostics.AddAttributeError(
			path.Root("cors").AtName(attribute.name),
			"Invalid Attribute Combination",
			fmt.Sprintf(conflictDetail, attribute.name, "empty or unset", attribute.reason),
		)
	}

	if !cors.MaxAge.IsNull() && !cors.MaxAge.IsUnknown() && cors.MaxAge.ValueInt64() != 0 {
		resp.Diagnostics.AddAttributeError(
			path.Root("cors").AtName("max_age"),
			"Invalid Attribute Combination",
			fmt.Sprintf(conflictDetail, "max_age", "0 or unset", rejectedByAPI),
		)
	}
}

func (a *AppEndpoint) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// The plan is null when the resource is being destroyed.
	if req.Plan.Raw.IsNull() {
		return
	}

	var plan providerschema.AppEndpoint
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || plan.Cors == nil {
		return
	}

	if plan.Cors.Disabled.IsNull() || plan.Cors.Disabled.IsUnknown() || !plan.Cors.Disabled.ValueBool() {
		return
	}

	if plan.Cors.MaxAge.Equal(types.Int64Value(0)) {
		return
	}

	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("cors").AtName("max_age"), types.Int64Value(0))...)
}

// Create creates a new App Endpoint.
func (a *AppEndpoint) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.AppEndpoint
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = plan.OrganizationId.ValueString()
		projectId      = plan.ProjectId.ValueString()
		clusterId      = plan.ClusterId.ValueString()
		appServiceId   = plan.AppServiceId.ValueString()
		endpointName   = plan.Name.ValueString()
	)

	appEndpointRequest, diags := morphToAppEndpointRequest(ctx, &plan)
	if diags != nil {
		resp.Diagnostics.Append(diags...)
		return
	}

	endpointURL := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/appEndpoints",
		a.HostURL,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
	)
	cfg := api.EndpointCfg{
		Url:           endpointURL,
		Method:        http.MethodPost,
		SuccessStatus: http.StatusCreated,
	}

	if _, err := a.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		appEndpointRequest,
		a.Token,
		nil,
	); err != nil {
		resp.Diagnostics.AddError(
			"Error executing request",
			errorAppEndpointCreation+err.Error(),
		)
		return
	}

	diags = setAppEndpointComputedAttributesToNull(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, err := a.refreshAppEndpoint(
		ctx,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
		endpointName,
	)
	if err != nil {
		resp.Diagnostics.AddWarning(
			"Error refreshing App Endpoint",
			errorAppEndpointRefresh+api.ParseError(err),
		)
		// Fall back to the using the plan as the state
		state = &plan
	}

	// If the plan did not include CORS, keep it null in state to avoid
	// Terraform detecting an unexpected new value.
	if plan.Cors == nil {
		state.Cors = nil
	} else {
		preserveDisabledCorsAttributes(&plan, state)
	}

	preserveDisabledOidc(&plan, state)

	diags = resp.State.Set(ctx, state)
	resp.Diagnostics.Append(diags...)

}

// setAppEndpointComputedAttributesToNull sets computed attributes for an AppEndpoint to null for use when refreshing
// or setting state after creation (if refresh fails).
func setAppEndpointComputedAttributesToNull(ctx context.Context, plan *providerschema.AppEndpoint) diag.Diagnostics {
	var diags diag.Diagnostics

	plan.AdminURL = types.StringNull()
	plan.PublicURL = types.StringNull()
	plan.MetricsURL = types.StringNull()
	plan.State = types.StringNull()

	if plan.UserXattrKey.IsNull() || plan.UserXattrKey.IsUnknown() {
		plan.UserXattrKey = types.StringNull()
	}

	if plan.DeltaSyncEnabled.IsNull() || plan.DeltaSyncEnabled.IsUnknown() {
		plan.DeltaSyncEnabled = types.BoolNull()
	}

	if plan.ImportPartitions.IsNull() || plan.ImportPartitions.IsUnknown() {
		plan.ImportPartitions = types.Int64Null()
	}

	plan.RequireResync = types.MapNull(types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"items": types.SetType{ElemType: types.StringType},
		},
	})

	if !plan.Scopes.IsNull() {
		scopesMap := make(map[string]providerschema.AppEndpointScope)
		diags.Append(plan.Scopes.ElementsAs(ctx, &scopesMap, false)...)
		if diags.HasError() {
			return diags
		}

		for scopeName, scope := range scopesMap {
			if !scope.Collections.IsNull() {
				collectionsMap := make(map[string]providerschema.AppEndpointCollection)
				diags.Append(scope.Collections.ElementsAs(ctx, &collectionsMap, false)...)
				if diags.HasError() {
					return diags
				}

				for collName, collValue := range collectionsMap {
					if collValue.AccessControlFunction.IsNull() || collValue.AccessControlFunction.IsUnknown() {
						collValue.AccessControlFunction = types.StringNull()
					}

					if collValue.ImportFilter.IsNull() || collValue.ImportFilter.IsUnknown() {
						collValue.ImportFilter = types.StringNull()
					}

					collectionsMap[collName] = collValue
				}

				collectionsMapValue, d := types.MapValueFrom(ctx, types.ObjectType{
					AttrTypes: providerschema.
						AppEndpointCollection{}.
						AttributeTypes(),
				}, collectionsMap)
				diags.Append(d...)
				if diags.HasError() {
					return diags
				}
				scope.Collections = collectionsMapValue
				scopesMap[scopeName] = scope
			}
		}

		scopesMapValue, d := types.MapValueFrom(ctx, types.ObjectType{
			AttrTypes: map[string]attr.Type{
				"collections": types.MapType{
					ElemType: types.ObjectType{
						AttrTypes: providerschema.
							AppEndpointCollection{}.
							AttributeTypes(),
					},
				},
			},
		}, scopesMap)
		diags.Append(d...)
		if diags.HasError() {
			return diags
		}
		plan.Scopes = scopesMapValue
	}

	if plan.Cors != nil {
		if plan.Cors.MaxAge.IsNull() || plan.Cors.MaxAge.IsUnknown() {
			plan.Cors.MaxAge = types.Int64Null()
		}
		if plan.Cors.Disabled.IsNull() || plan.Cors.Disabled.IsUnknown() {
			plan.Cors.Disabled = types.BoolNull()
		}
	}

	plan.Oidc = nullifyUnsetOidcFields(plan.Oidc)

	return diags
}

// nullifyUnsetOidcFields returns a copy of oidc with the computed attributes and any
// unset optional attributes set to null, while keeping the required. A nil input is
// returned as nil, which Terraform sees correctly as null value rather an empty list.
func nullifyUnsetOidcFields(oidc []providerschema.AppEndpointOidc) []providerschema.AppEndpointOidc {
	if oidc == nil {
		return nil
	}

	oidcList := make([]providerschema.AppEndpointOidc, len(oidc))
	copy(oidcList, oidc)

	for i := range oidcList {
		oidcList[i].ProviderId = types.StringNull()
		oidcList[i].IsDefault = types.BoolNull()
		oidcList[i].Register = nullBoolIfUnset(oidcList[i].Register)
		oidcList[i].DiscoveryUrl = nullStringIfUnset(oidcList[i].DiscoveryUrl)
		oidcList[i].UsernameClaim = nullStringIfUnset(oidcList[i].UsernameClaim)
		oidcList[i].RolesClaim = nullStringIfUnset(oidcList[i].RolesClaim)
		oidcList[i].UserPrefix = nullStringIfUnset(oidcList[i].UserPrefix)
	}

	return oidcList
}

func nullStringIfUnset(v types.String) types.String {
	if v.IsNull() || v.IsUnknown() {
		return types.StringNull()
	}
	return v
}

func nullBoolIfUnset(v types.Bool) types.Bool {
	if v.IsNull() || v.IsUnknown() {
		return types.BoolNull()
	}
	return v
}

// Read reads and updates the current state of an App Endpoint.
func (a *AppEndpoint) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.AppEndpoint
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error validating App Endpoint state",
			fmt.Sprintf("Could not validate App Endpoint state %s: %s", state.Name.String(), err.Error()),
		)
		return
	}

	var (
		organizationId = IDs[providerschema.OrganizationId]
		projectId      = IDs[providerschema.ProjectId]
		clusterId      = IDs[providerschema.ClusterId]
		appServiceId   = IDs[providerschema.AppServiceId]
		endpointName   = IDs[providerschema.AppEndpointName]
	)

	newstate, err := a.refreshAppEndpoint(
		ctx,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
		endpointName,
	)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		if handled, forbiddenErr := handleAppEndpointForbidden(ctx, err, a.Data, resp, organizationId, projectId, clusterId, appServiceId, endpointName); handled {
			return
		} else if forbiddenErr != nil {
			resp.Diagnostics.AddError("Error refreshing App Endpoint", forbiddenErr.Error())
			return
		}
		resp.Diagnostics.AddError(
			"Error refreshing App Endpoint",
			fmt.Sprintf("Could not refresh App Endpoint %s: %s", endpointName, errString),
		)
		return
	}

	// If cors was never configured (nil in prior state), keep it nil to
	// prevent the API's default cors object from causing perpetual drift.
	// However, during import the prior state is empty so we must not
	// suppress cors — the user expects all remote attributes to appear.
	isImport := state.OrganizationId.IsNull()
	if state.Cors == nil && !isImport {
		newstate.Cors = nil
	} else if !isImport {
		preserveDisabledCorsAttributes(&state, newstate)
	}

	// Import needs no exception here: preserveDisabledOidc leaves remote providers
	// untouched, and an imported endpoint without providers is null either way.
	preserveDisabledOidc(&state, newstate)

	diags = resp.State.Set(ctx, newstate)
	resp.Diagnostics.Append(diags...)
}

// Update updates an existing App Endpoint.
func (a *AppEndpoint) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan providerschema.AppEndpoint
	diags := req.Plan.Get(ctx, &plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = plan.OrganizationId.ValueString()
		projectId      = plan.ProjectId.ValueString()
		clusterId      = plan.ClusterId.ValueString()
		appServiceId   = plan.AppServiceId.ValueString()
		endpointName   = plan.Name.ValueString()
	)

	appEndpointRequest, diags := morphToAppEndpointRequest(ctx, &plan)
	if diags != nil {
		resp.Diagnostics.Append(diags...)
		return
	}

	endpointURL := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/appEndpoints/%s",
		a.HostURL,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
		url.PathEscape(endpointName),
	)
	cfg := api.EndpointCfg{Url: endpointURL, Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	_, err := a.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		appEndpointRequest,
		a.Token,
		nil,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating App Endpoint",
			fmt.Sprintf("Could not update App Endpoint %s: %s", endpointName, err.Error()),
		)
		return
	}

	// Refresh the plan after update.
	refreshedState, err := a.refreshAppEndpoint(
		ctx,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
		endpointName,
	)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error refreshing App Endpoint",
			fmt.Sprintf("Could not refresh App Endpoint %s: %s", endpointName, err.Error()),
		)
		return
	}

	// If the plan did not include CORS, keep it null in state.
	if plan.Cors == nil {
		refreshedState.Cors = nil
	} else {
		preserveDisabledCorsAttributes(&plan, refreshedState)
	}

	preserveDisabledOidc(&plan, refreshedState)

	diags = resp.State.Set(ctx, refreshedState)
	resp.Diagnostics.Append(diags...)
}

// preserveDisabledCorsAttributes keeps the cors list attributes in state exactly as configured
// while CORS is disabled.
func preserveDisabledCorsAttributes(config *providerschema.AppEndpoint, state *providerschema.AppEndpoint) {
	if config.Cors == nil || state.Cors == nil {
		return
	}

	if config.Cors.Disabled.IsNull() || config.Cors.Disabled.IsUnknown() || !config.Cors.Disabled.ValueBool() {
		return
	}

	state.Cors.Origin = config.Cors.Origin
	state.Cors.LoginOrigin = config.Cors.LoginOrigin
	state.Cors.Headers = config.Cors.Headers
}

// preserveDisabledOidc keeps oidc in state matching the configured value whenever
// the App Service reports no OIDC providers. terraform-plugin-framework renders a
// nil slice as a null list but a non-nil empty slice as an empty list, so without
// this a null config that refreshes into an empty list - or the reverse - is
// reported by Terraform as an inconsistent result after apply.
//
// Providers on either side mean the difference is real drift, which is left alone.
func preserveDisabledOidc(config *providerschema.AppEndpoint, state *providerschema.AppEndpoint) {
	if len(state.Oidc) > 0 || len(config.Oidc) > 0 {
		return
	}

	if config.Oidc == nil {
		state.Oidc = nil
		return
	}

	state.Oidc = []providerschema.AppEndpointOidc{}
}

// Delete deletes an existing App Endpoint.
func (a *AppEndpoint) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.AppEndpoint
	diags := req.State.Get(ctx, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = state.OrganizationId.ValueString()
		projectId      = state.ProjectId.ValueString()
		clusterId      = state.ClusterId.ValueString()
		appServiceId   = state.AppServiceId.ValueString()
		endpointName   = state.Name.ValueString()
	)

	endpointURL := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/appEndpoints/%s",
		a.HostURL,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
		url.PathEscape(endpointName),
	)
	cfg := api.EndpointCfg{Url: endpointURL, Method: http.MethodDelete, SuccessStatus: http.StatusAccepted}

	_, err := a.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		nil,
		a.Token,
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
			"Error deleting App Endpoint",
			fmt.Sprintf("Could not delete App Endpoint %s: %s", endpointName, errString),
		)
		return
	}

	// Wait for the endpoint to be fully removed so that dependent resources
	// (e.g. the backing bucket) are not deleted while still in use.
	if err := a.waitForEndpointDeletion(ctx, organizationId, projectId, clusterId, appServiceId, endpointName); err != nil {
		resp.Diagnostics.AddError(
			"Error waiting for App Endpoint deletion",
			fmt.Sprintf("Error while waiting for App Endpoint %s to be fully removed: %s", endpointName, err.Error()),
		)
		return
	}

	resp.State.RemoveResource(ctx)
}

// waitForEndpointDeletion polls the API until the endpoint is confirmed gone or
// the timeout is reached. After an accepted DELETE, the App Endpoint API returns
// 403 instead of 404 when the deleted endpoint is fetched.
func (a *AppEndpoint) waitForEndpointDeletion(
	ctx context.Context, orgId, projId, clusterId, appServiceId, endpointName string,
) error {
	const maxWait = 5 * time.Minute
	const interval = 10 * time.Second

	ctx, cancel := context.WithTimeout(ctx, maxWait)
	defer cancel()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	var lastErr error
	for {
		endpointURL := fmt.Sprintf(
			"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/appEndpoints/%s",
			a.HostURL, orgId, projId, clusterId, appServiceId, url.PathEscape(endpointName),
		)
		cfg := api.EndpointCfg{Url: endpointURL, Method: http.MethodGet, SuccessStatus: http.StatusOK}

		_, err := a.ClientV1.ExecuteWithRetry(ctx, cfg, nil, a.Token, nil)
		if err != nil {
			var apiErr *api.Error
			if errors.As(err, &apiErr) &&
				(apiErr.HttpStatusCode == http.StatusNotFound || apiErr.HttpStatusCode == http.StatusForbidden) {
				return nil // endpoint is gone; API returns 403 (not 404) for deleted endpoints
			}
			lastErr = err
		} else {
			lastErr = nil // clear stale error when GET succeeds
		}

		select {
		case <-ctx.Done():
			switch ctx.Err() {
			case context.Canceled:
				if lastErr != nil {
					return fmt.Errorf("deletion wait canceled, last error: %w", lastErr)
				}
				return fmt.Errorf("deletion wait canceled: %w", ctx.Err())
			case context.DeadlineExceeded:
				if lastErr != nil {
					return fmt.Errorf("timeout after %s, last error: %w", maxWait, lastErr)
				}
				return fmt.Errorf("timeout after %s", maxWait)
			default:
				if lastErr != nil {
					return fmt.Errorf("deletion wait stopped: %w", errors.Join(ctx.Err(), lastErr))
				}
				return fmt.Errorf("deletion wait stopped: %w", ctx.Err())
			}
		case <-ticker.C:
		}
	}
}

// ImportState imports a remote App Endpoint that was not created by Terraform.
func (a *AppEndpoint) ImportState(
	ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse,
) {
	resource.ImportStatePassthroughID(ctx, path.Root("name"), req, resp)
}

// Configure adds the provider configured api to App Endpoints.
func (a *AppEndpoint) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// refreshAppEndpoint parses the API response and returns a refreshed AppEndpoint state.
func (a *AppEndpoint) refreshAppEndpoint(
	ctx context.Context, orgId, projId, clusterId, appServiceId, endpointName string,
) (*providerschema.AppEndpoint, error) {

	endpointURL := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/appEndpoints/%s",
		a.HostURL,
		orgId,
		projId,
		clusterId,
		appServiceId,
		url.PathEscape(endpointName),
	)

	cfg := api.EndpointCfg{
		Url:           endpointURL,
		Method:        http.MethodGet,
		SuccessStatus: http.StatusOK,
	}

	response, err := a.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		nil,
		a.Token,
		nil,
	)
	if err != nil {
		return nil, err
	}

	var appEndpoint app_endpoints.GetAppEndpointResponse
	if err := json.Unmarshal(response.Body, &appEndpoint); err != nil {
		return nil, fmt.Errorf("could not unmarshal App Endpoint response: %w", err)
	}

	state := &providerschema.AppEndpoint{}
	if appEndpoint.Cors != nil {
		state = &providerschema.AppEndpoint{
			Cors: &providerschema.AppEndpointCors{},
		}
	}

	// Set computed attributes
	state.AdminURL = types.StringValue(appEndpoint.AdminURL)
	state.PublicURL = types.StringValue(appEndpoint.PublicURL)
	state.MetricsURL = types.StringValue(appEndpoint.MetricsURL)
	state.State = types.StringValue(appEndpoint.State)
	if len(appEndpoint.RequireResync) > 0 {
		requireResyncMap, diags := types.MapValueFrom(
			ctx,
			types.ObjectType{
				AttrTypes: map[string]attr.Type{
					"items": types.SetType{ElemType: types.StringType},
				},
			},
			appEndpoint.RequireResync)
		if diags.HasError() {
			return nil, fmt.Errorf("error converting require_resync: %s", diags.Errors())
		}

		state.RequireResync = requireResyncMap
	} else {
		state.RequireResync = types.MapNull(types.ObjectType{
			AttrTypes: map[string]attr.Type{
				"items": types.SetType{ElemType: types.StringType},
			},
		})
	}

	state.OrganizationId = types.StringValue(orgId)
	state.ProjectId = types.StringValue(projId)
	state.ClusterId = types.StringValue(clusterId)
	state.AppServiceId = types.StringValue(appServiceId)

	state.Bucket = types.StringValue(appEndpoint.Bucket)
	state.Name = types.StringValue(appEndpoint.Name)
	state.DeltaSyncEnabled = types.BoolValue(appEndpoint.DeltaSyncEnabled)
	state.ImportPartitions = types.Int64Value(appEndpoint.ImportPartitions)
	state.UserXattrKey = types.StringValue(appEndpoint.UserXattrKey)

	if len(appEndpoint.Scopes) > 0 {
		scopesMapElements := make(map[string]attr.Value)

		for scopeName, scope := range appEndpoint.Scopes {
			collectionsMapElements := make(map[string]attr.Value)

			for collectionName, collection := range scope.Collections {
				collectionObj, diags := types.ObjectValueFrom(
					ctx,
					providerschema.AppEndpointCollection{}.AttributeTypes(),
					providerschema.AppEndpointCollection{
						AccessControlFunction: types.StringValue(collection.AccessControlFunction),
						ImportFilter:          types.StringValue(collection.ImportFilter),
					},
				)
				if diags.HasError() {
					return nil, fmt.Errorf("error converting collection %s: %v", collectionName, diags.Errors())
				}

				collectionsMapElements[collectionName] = collectionObj
			}

			collectionsMap, diags := types.MapValueFrom(
				ctx,
				types.ObjectType{
					AttrTypes: providerschema.
						AppEndpointCollection{}.
						AttributeTypes(),
				},
				collectionsMapElements,
			)
			if diags.HasError() {
				return nil, fmt.Errorf(
					"error converting collections for scope %s: %v",
					scopeName,
					diags.Errors(),
				)
			}

			scopeObj, diags := types.ObjectValueFrom(
				ctx,
				providerschema.AppEndpointScope{}.AttributeTypes(),
				providerschema.AppEndpointScope{
					Collections: collectionsMap,
				},
			)
			if diags.HasError() {
				return nil, fmt.Errorf(
					"error converting scope %s: %v",
					scopeName,
					diags.Errors(),
				)
			}
			scopesMapElements[scopeName] = scopeObj
		}

		scopesMap, diags := types.MapValueFrom(
			ctx,
			types.ObjectType{
				AttrTypes: providerschema.
					AppEndpointScope{}.
					AttributeTypes(),
			},
			scopesMapElements,
		)
		if diags.HasError() {
			return nil, fmt.Errorf("error converting scopes: %v", diags.Errors())
		}

		state.Scopes = scopesMap
	}

	if appEndpoint.Cors != nil {
		state.Cors.Disabled = types.BoolValue(appEndpoint.Cors.Disabled)
		state.Cors.MaxAge = types.Int64Value(appEndpoint.Cors.MaxAge)

		state.Cors.Origin = stringSliceToSetValue(ctx, appEndpoint.Cors.Origin)
		state.Cors.LoginOrigin = stringSliceToSetValue(ctx, appEndpoint.Cors.LoginOrigin)
		state.Cors.Headers = stringSliceToSetValue(ctx, appEndpoint.Cors.Headers)
	}

	if len(appEndpoint.Oidc) > 0 {
		var oidcList []providerschema.AppEndpointOidc
		for _, oidc := range appEndpoint.Oidc {
			oidcList = append(oidcList, providerschema.AppEndpointOidc{
				Issuer:        types.StringValue(oidc.Issuer),
				ClientId:      types.StringValue(oidc.ClientId),
				DiscoveryUrl:  types.StringValue(oidc.DiscoveryUrl),
				UsernameClaim: types.StringValue(oidc.UsernameClaim),
				UserPrefix:    types.StringValue(oidc.UserPrefix),
				RolesClaim:    types.StringValue(oidc.RolesClaim),
				ProviderId:    types.StringValue(oidc.ProviderId),
				IsDefault:     types.BoolValue(oidc.IsDefault),
				Register:      types.BoolValue(oidc.Register),
			})
		}
		state.Oidc = oidcList
	}

	return state, nil
}

// stringSliceToSetValue converts a string slice to a Terraform set value.
// Returns a null set if the slice is nil or empty.
func stringSliceToSetValue(_ context.Context, values []string) types.Set {
	if len(values) == 0 {
		return types.SetNull(types.StringType)
	}
	elems := make([]attr.Value, len(values))
	for i, v := range values {
		elems[i] = types.StringValue(v)
	}
	set, _ := types.SetValue(types.StringType, elems)
	return set
}

// morphToAppEndpointRequest converts the Terraform plan to the request format expected by the Capella API for creating/updating an App Endpoint.
func morphToAppEndpointRequest(
	ctx context.Context, plan *providerschema.AppEndpoint,
) (*app_endpoints.AppEndpointRequest, diag.Diagnostics) {
	var tfScopes map[string]providerschema.AppEndpointScope

	if diags := plan.Scopes.ElementsAs(ctx, &tfScopes, false); diags.HasError() {
		return nil, diags
	}

	// Convert from schema structs to API structs
	apiScopes := make(app_endpoints.Scopes)
	for scopeName, tfScope := range tfScopes {
		var tfCollections map[string]providerschema.AppEndpointCollection
		if diags := tfScope.Collections.ElementsAs(ctx, &tfCollections, false); diags.HasError() {
			return nil, diags
		}

		apiCollections := make(map[string]app_endpoints.Collection)
		for collName, tfColl := range tfCollections {
			apiCollections[collName] = app_endpoints.Collection{
				AccessControlFunction: tfColl.AccessControlFunction.ValueString(),
				ImportFilter:          tfColl.ImportFilter.ValueString(),
			}
		}

		apiScopes[scopeName] = app_endpoints.Scope{
			Collections: apiCollections,
		}
	}

	appEndpointRequest := &app_endpoints.AppEndpointRequest{
		Bucket: plan.Bucket.ValueString(),
		Name:   plan.Name.ValueString(),
		Scopes: apiScopes,
	}

	if !plan.DeltaSyncEnabled.IsNull() && !plan.DeltaSyncEnabled.IsUnknown() {
		appEndpointRequest.DeltaSyncEnabled = plan.DeltaSyncEnabled.ValueBool()
	}

	if !plan.UserXattrKey.IsNull() {
		appEndpointRequest.UserXattrKey = plan.UserXattrKey.ValueString()
	}

	if !plan.ImportPartitions.IsNull() && !plan.ImportPartitions.IsUnknown() {
		appEndpointRequest.ImportPartitions = plan.ImportPartitions.ValueInt64Pointer()
	}

	if plan.Cors != nil {
		corsRequest := &app_endpoints.AppEndpointCors{}
		if !plan.Cors.MaxAge.IsNull() && !plan.Cors.MaxAge.IsUnknown() {
			corsRequest.MaxAge = plan.Cors.MaxAge.ValueInt64()
		}
		if !plan.Cors.Disabled.IsNull() && !plan.Cors.Disabled.IsUnknown() {
			corsRequest.Disabled = plan.Cors.Disabled.ValueBool()
		}

		if !plan.Cors.Origin.IsNull() && !plan.Cors.Origin.IsUnknown() {
			origins := []string{}
			if diags := plan.Cors.Origin.ElementsAs(ctx, &origins, false); diags.HasError() {
				return nil, diags
			}

			corsRequest.Origin = origins
		}

		if !plan.Cors.LoginOrigin.IsNull() && !plan.Cors.LoginOrigin.IsUnknown() {
			loginOrigins := []string{}
			if diags := plan.Cors.LoginOrigin.ElementsAs(ctx, &loginOrigins, false); diags.HasError() {
				return nil, diags
			}

			corsRequest.LoginOrigin = loginOrigins
		}

		if !plan.Cors.Headers.IsNull() && !plan.Cors.Headers.IsUnknown() {
			headers := []string{}
			if diags := plan.Cors.Headers.ElementsAs(ctx, &headers, false); diags.HasError() {
				return nil, diags
			}

			corsRequest.Headers = headers
		}

		appEndpointRequest.Cors = corsRequest
	}

	if len(plan.Oidc) > 0 {
		var oidcList []app_endpoints.AppEndpointOidc
		for _, oidc := range plan.Oidc {
			oidcList = append(oidcList, app_endpoints.AppEndpointOidc{
				Issuer:        oidc.Issuer.ValueString(),
				ClientId:      oidc.ClientId.ValueString(),
				DiscoveryUrl:  oidc.DiscoveryUrl.ValueString(),
				UsernameClaim: oidc.UsernameClaim.ValueString(),
				UserPrefix:    oidc.UserPrefix.ValueString(),
				RolesClaim:    oidc.RolesClaim.ValueString(),
				ProviderId:    oidc.ProviderId.ValueString(),
				IsDefault:     oidc.IsDefault.ValueBool(),
				Register:      oidc.Register.ValueBool(),
			})
		}
		appEndpointRequest.Oidc = oidcList
	}

	return appEndpointRequest, nil
}
