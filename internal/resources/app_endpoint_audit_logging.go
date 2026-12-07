package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	apigen "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/generated/api"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	_ resource.Resource                = (*AppEndpointAuditLogging)(nil)
	_ resource.ResourceWithConfigure   = (*AppEndpointAuditLogging)(nil)
	_ resource.ResourceWithImportState = (*AppEndpointAuditLogging)(nil)
)

type AppEndpointAuditLogging struct {
	*providerschema.Data
}

// NewAppEndpointAuditLogging is used in (p *capellaProvider) Resources for building the provider.
func NewAppEndpointAuditLogging() resource.Resource {
	return &AppEndpointAuditLogging{}
}

// Metadata returns the App Endpoint audit logging resource type name.
func (a *AppEndpointAuditLogging) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_endpoint_audit_logging"
}

// Schema defines the schema for the App Endpoint audit logging resource.
func (a *AppEndpointAuditLogging) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = AppEndpointAuditLoggingSchema()
}

// Configure is used to configure the App Endpoint audit logging resource with the provider data.
func (a *AppEndpointAuditLogging) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

	a.Data = data
}

// Create sets the audit logging configuration of the App Endpoint.
// There is no create endpoint, so create is a PUT. Create makes no GET call.
// The PUT replaces the whole configuration, so Create sets an unconfigured attribute to false or an empty set.
func (a *AppEndpointAuditLogging) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.AppEndpointAuditLogging
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// An unconfigured attribute is unknown in the plan. Terraform does not accept an unknown value in the state.
	// So each unknown attribute becomes false or an empty set, and the request and the state get the same values.
	if plan.AuditEnabled.IsUnknown() {
		plan.AuditEnabled = types.BoolValue(false)
	}
	if plan.EnabledEventIds.IsUnknown() {
		plan.EnabledEventIds = types.SetValueMust(types.Int64Type, nil)
	}
	if plan.DisabledUsers.IsUnknown() {
		plan.DisabledUsers = types.SetValueMust(providerschema.AppEndpointAuditLogDisabledUserRoleType, nil)
	}
	if plan.DisabledRoles.IsUnknown() {
		plan.DisabledRoles = types.SetValueMust(providerschema.AppEndpointAuditLogDisabledUserRoleType, nil)
	}

	body := apigen.PutAppEndpointAuditLogConfigJSONRequestBody{
		AuditEnabled:    plan.AuditEnabled.ValueBoolPointer(),
		EnabledEventIds: toEnabledEventIds(ctx, plan.EnabledEventIds, &resp.Diagnostics),
		DisabledUsers:   toDisabledUserRoles(ctx, plan.DisabledUsers, &resp.Diagnostics),
		DisabledRoles:   toDisabledUserRoles(ctx, plan.DisabledRoles, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(a.put(ctx, plan, body)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read reads the audit logging configuration of the App Endpoint.
func (a *AppEndpointAuditLogging) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.AppEndpointAuditLogging
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Validating App Endpoint Audit Logging State",
			"Could not validate App Endpoint audit logging state: "+err.Error(),
		)
		return
	}

	var (
		organizationId  = IDs[providerschema.OrganizationId]
		projectId       = IDs[providerschema.ProjectId]
		clusterId       = IDs[providerschema.ClusterId]
		appServiceId    = IDs[providerschema.AppServiceId]
		appEndpointName = IDs[providerschema.AppEndpointName]
	)

	refreshedState, diags, err := a.refresh(ctx, organizationId, projectId, clusterId, appServiceId, appEndpointName)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			resp.State.RemoveResource(ctx)
			return
		}
		if handled, forbiddenErr := handleAppEndpointForbidden(ctx, err, a.Data, resp, organizationId, projectId, clusterId, appServiceId, appEndpointName); handled {
			return
		} else if forbiddenErr != nil {
			errString = forbiddenErr.Error()
		}
		resp.Diagnostics.AddError(
			"Error Reading App Endpoint Audit Logging",
			"Could not read audit logging configuration of App Endpoint "+appEndpointName+": "+errString,
		)
		return
	}
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Update gets the current audit logging configuration, merges the configured attributes into it and sends the result.
// The PUT replaces the whole configuration, so the merge keeps the value of each unconfigured attribute.
// An unconfigured attribute is unknown in the plan, so the state can take its value from Capella.
func (a *AppEndpointAuditLogging) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config providerschema.AppEndpointAuditLogging
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId  = plan.OrganizationId.ValueString()
		projectId       = plan.ProjectId.ValueString()
		clusterId       = plan.ClusterId.ValueString()
		appServiceId    = plan.AppServiceId.ValueString()
		appEndpointName = plan.AppEndpointName.ValueString()
	)

	body, err := a.get(ctx, organizationId, projectId, clusterId, appServiceId, appEndpointName)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading App Endpoint Audit Logging",
			"Could not read audit logging configuration of App Endpoint "+appEndpointName+": "+api.ParseError(err),
		)
		return
	}

	resp.Diagnostics.Append(mergeAuditLogConfig(ctx, &body, config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(a.put(ctx, plan, body)...)
	if resp.Diagnostics.HasError() {
		return
	}

	refreshedState, diags, err := a.refresh(ctx, organizationId, projectId, clusterId, appServiceId, appEndpointName)
	if err != nil {
		// The PUT succeeded, so save the request as state. The next refresh reconciles it.
		resp.Diagnostics.AddWarning(
			"Error Reading App Endpoint Audit Logging",
			"Audit logging configuration of App Endpoint "+appEndpointName+" was set, but could not be read: "+api.ParseError(err),
		)
		refreshedState, diags = auditLogState(ctx, organizationId, projectId, clusterId, appServiceId, appEndpointName, body)
	}
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshedState)...)
}

// Delete disables audit logging on the App Endpoint, because there is no delete endpoint.
// The PUT replaces the whole configuration, so the other settings go back to their API defaults.
func (a *AppEndpointAuditLogging) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.AppEndpointAuditLogging
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	auditEnabled := false
	cfg := api.EndpointCfg{
		Url: a.auditLogURL(
			state.OrganizationId.ValueString(),
			state.ProjectId.ValueString(),
			state.ClusterId.ValueString(),
			state.AppServiceId.ValueString(),
			state.AppEndpointName.ValueString(),
		),
		Method:        http.MethodPut,
		SuccessStatus: http.StatusNoContent,
	}
	if _, err := a.ClientV1.ExecuteWithRetry(
		ctx,
		cfg,
		apigen.PutAppEndpointAuditLogConfigJSONRequestBody{AuditEnabled: &auditEnabled}, a.Token, nil); err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "resource doesn't exist in remote server removing resource from state file")
			return
		}
		resp.Diagnostics.AddError(
			"Error Disabling App Endpoint Audit Logging",
			"Could not disable audit logging of App Endpoint "+state.AppEndpointName.ValueString()+": "+errString,
		)
	}
}

// ImportState imports the audit logging configuration of an App Endpoint.
// example: app_endpoint_name=endpoint1,app_service_id=app123,cluster_id=cluster123,project_id=proj123,organization_id=org123
func (a *AppEndpointAuditLogging) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("app_endpoint_name"), req, resp)
}

// mergeAuditLogConfig writes each known, non-null attribute of the model into the request body.
// An unknown or null attribute is not configured, so its field in the body stays as it is.
func mergeAuditLogConfig(ctx context.Context, body *apigen.PutAppEndpointAuditLogConfigJSONRequestBody, model providerschema.AppEndpointAuditLogging) diag.Diagnostics {
	var diags diag.Diagnostics

	if !model.AuditEnabled.IsUnknown() && !model.AuditEnabled.IsNull() {
		body.AuditEnabled = model.AuditEnabled.ValueBoolPointer()
	}

	if eventIds := toEnabledEventIds(ctx, model.EnabledEventIds, &diags); eventIds != nil {
		body.EnabledEventIds = eventIds
	}

	if userRoles := toDisabledUserRoles(ctx, model.DisabledUsers, &diags); userRoles != nil {
		body.DisabledUsers = userRoles
	}
	if userRoles := toDisabledUserRoles(ctx, model.DisabledRoles, &diags); userRoles != nil {
		body.DisabledRoles = userRoles
	}

	return diags
}

// put sends the request body to the PUT endpoint.
func (a *AppEndpointAuditLogging) put(ctx context.Context, plan providerschema.AppEndpointAuditLogging, body apigen.PutAppEndpointAuditLogConfigJSONRequestBody) diag.Diagnostics {
	var diags diag.Diagnostics

	cfg := api.EndpointCfg{
		Url:           a.auditLogURL(plan.OrganizationId.ValueString(), plan.ProjectId.ValueString(), plan.ClusterId.ValueString(), plan.AppServiceId.ValueString(), plan.AppEndpointName.ValueString()),
		Method:        http.MethodPut,
		SuccessStatus: http.StatusNoContent,
	}
	if _, err := a.ClientV1.ExecuteWithRetry(ctx, cfg, body, a.Token, nil); err != nil {
		diags.AddError(
			"Error Setting App Endpoint Audit Logging",
			"Could not set audit logging configuration of App Endpoint "+plan.AppEndpointName.ValueString()+": "+api.ParseError(err),
		)
	}

	return diags
}

// refresh gets the audit logging configuration and converts it to Terraform state.
func (a *AppEndpointAuditLogging) refresh(ctx context.Context, organizationId, projectId, clusterId, appServiceId, appEndpointName string) (*providerschema.AppEndpointAuditLogging, diag.Diagnostics, error) {
	auditLog, err := a.get(ctx, organizationId, projectId, clusterId, appServiceId, appEndpointName)
	if err != nil {
		return nil, nil, err
	}

	state, diags := auditLogState(ctx, organizationId, projectId, clusterId, appServiceId, appEndpointName, auditLog)
	return state, diags, nil
}

// auditLogState converts an audit logging configuration to Terraform state.
func auditLogState(ctx context.Context, organizationId, projectId, clusterId, appServiceId, appEndpointName string, auditLog apigen.GetAppEndpointAuditLogResponse) (*providerschema.AppEndpointAuditLogging, diag.Diagnostics) {
	var diags diag.Diagnostics
	state := providerschema.AppEndpointAuditLogging{
		OrganizationId:  types.StringValue(organizationId),
		ProjectId:       types.StringValue(projectId),
		ClusterId:       types.StringValue(clusterId),
		AppServiceId:    types.StringValue(appServiceId),
		AppEndpointName: types.StringValue(appEndpointName),
		AuditEnabled:    types.BoolValue(auditLog.AuditEnabled != nil && *auditLog.AuditEnabled),
	}

	ids := []int64{}
	if auditLog.EnabledEventIds != nil {
		for _, e := range *auditLog.EnabledEventIds {
			if e.Id != nil {
				ids = append(ids, int64(*e.Id))
			}
		}
	}
	var d diag.Diagnostics
	state.EnabledEventIds, d = types.SetValueFrom(ctx, types.Int64Type, ids)
	diags.Append(d...)

	state.DisabledUsers = fromDisabledUserRoles(ctx, auditLog.DisabledUsers, &diags)
	state.DisabledRoles = fromDisabledUserRoles(ctx, auditLog.DisabledRoles, &diags)

	return &state, diags
}

// get gets the audit logging configuration of the App Endpoint.
func (a *AppEndpointAuditLogging) get(ctx context.Context, organizationId, projectId, clusterId, appServiceId, appEndpointName string) (apigen.GetAppEndpointAuditLogResponse, error) {
	var auditLog apigen.GetAppEndpointAuditLogResponse
	cfg := api.EndpointCfg{
		Url:           a.auditLogURL(organizationId, projectId, clusterId, appServiceId, appEndpointName),
		Method:        http.MethodGet,
		SuccessStatus: http.StatusOK,
	}
	response, err := a.ClientV1.ExecuteWithRetry(ctx, cfg, nil, a.Token, nil)
	if err != nil {
		return auditLog, err
	}

	return auditLog, json.Unmarshal(response.Body, &auditLog)
}

func (a *AppEndpointAuditLogging) auditLogURL(organizationId, projectId, clusterId, appServiceId, appEndpointName string) string {
	return fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/appEndpoints/%s/auditLog",
		a.HostURL,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
		appEndpointName,
	)
}

// toEnabledEventIds returns nil for an unknown or null set, because the set is not configured.
func toEnabledEventIds(ctx context.Context, set types.Set, diags *diag.Diagnostics) *[]struct {
	Id *int `json:"id,omitempty"`
} {
	if set.IsUnknown() || set.IsNull() {
		return nil
	}

	var ids []int64
	diags.Append(set.ElementsAs(ctx, &ids, false)...)
	eventIds := make([]struct {
		Id *int `json:"id,omitempty"`
	}, len(ids))
	for i, id := range ids {
		v := int(id)
		eventIds[i].Id = &v
	}
	return &eventIds
}

// toDisabledUserRoles returns nil for an unknown or null set, because the set is not configured.
func toDisabledUserRoles(ctx context.Context, set types.Set, diags *diag.Diagnostics) *apigen.DisabledUserRoles {
	if set.IsUnknown() || set.IsNull() {
		return nil
	}

	var elems []providerschema.AppEndpointAuditLogDisabledUserRole
	diags.Append(set.ElementsAs(ctx, &elems, false)...)
	userRoles := make(apigen.DisabledUserRoles, len(elems))
	for i, e := range elems {
		userRoles[i] = apigen.DisabledUserRole{Domain: e.Domain.ValueString(), Name: e.Name.ValueString()}
	}
	return &userRoles
}

func fromDisabledUserRoles(ctx context.Context, userRoles *apigen.DisabledUserRoles, diags *diag.Diagnostics) types.Set {
	elems := []providerschema.AppEndpointAuditLogDisabledUserRole{}
	if userRoles != nil {
		for _, u := range *userRoles {
			elems = append(elems, providerschema.AppEndpointAuditLogDisabledUserRole{
				Domain: types.StringValue(u.Domain),
				Name:   types.StringValue(u.Name),
			})
		}
	}
	set, d := types.SetValueFrom(ctx, providerschema.AppEndpointAuditLogDisabledUserRoleType, elems)
	diags.Append(d...)
	return set
}
