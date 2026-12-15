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
	otelexportapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/otelexport"
	internalerrors "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	_ resource.Resource                = (*OtelLogsExport)(nil)
	_ resource.ResourceWithConfigure   = (*OtelLogsExport)(nil)
	_ resource.ResourceWithImportState = (*OtelLogsExport)(nil)
)

// OtelLogsExport is the OpenTelemetry logs export resource implementation.
type OtelLogsExport struct {
	*providerschema.Data
}

// NewOtelLogsExport is a helper function to simplify the provider implementation.
func NewOtelLogsExport() resource.Resource {
	return &OtelLogsExport{}
}

// Metadata returns the resource type name.
func (o *OtelLogsExport) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_otel_logs_export"
}

// Schema defines the schema for the resource.
func (o *OtelLogsExport) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = OtelLogsExportSchema()
}

// Configure adds the provider configured client to the resource.
func (o *OtelLogsExport) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

	o.Data = data
}

// Create creates the integration. The API always creates it enabled, so a configuration with
// enabled = false is applied by an update straight after.
func (o *OtelLogsExport) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.OtelLogsExport
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	organizationId := plan.OrganizationId.ValueString()
	projectId := plan.ProjectId.ValueString()

	body := otelexportapi.CreateOtelExportLogsRequest{
		Name: plan.Name.ValueString(),
		Kind: plan.Kind.ValueString(),
		Destination: otelexportapi.CreateDestinationRequest{
			Endpoint:   plan.Destination.Endpoint.ValueString(),
			Headers:    stringMap(plan.Destination.Headers),
			Credential: otelExportCredentialRequest(plan.Destination.Credential),
		},
		Targets:   otelLogsTargets(plan.Targets),
		Redaction: otelRedaction(plan.Redaction),
		Tags:      stringMap(plan.Tags),
	}

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/logs", o.HostURL, organizationId, projectId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPost, SuccessStatus: http.StatusCreated}
	response, err := o.ClientV1.ExecuteWithRetry(ctx, cfg, body, o.Token, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error creating OpenTelemetry logs export", "Could not create OpenTelemetry logs export: "+api.ParseError(err))
		return
	}

	created := otelexportapi.CreateOtelExportResponse{}
	if err := json.Unmarshal(response.Body, &created); err != nil {
		resp.Diagnostics.AddError("Error creating OpenTelemetry logs export", fmt.Sprintf("%s: %s", internalerrors.ErrUnmarshallingResponse, err))
		return
	}

	// Save the id first, so a failure below leaves a resource Terraform can still delete.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.Id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("organization_id"), organizationId)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectId)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !plan.Enabled.ValueBool() {
		if err := o.putOtelLogsExport(ctx, organizationId, projectId, created.Id, plan); err != nil {
			resp.Diagnostics.AddError("Error disabling OpenTelemetry logs export",
				"The integration "+created.Id+" was created but could not be disabled: "+api.ParseError(err))
			return
		}
	}

	refreshed, err := o.retrieveOtelLogsExport(ctx, organizationId, projectId, created.Id, plan.Destination.Credential.Secret)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OpenTelemetry logs export",
			"The integration "+created.Id+" was created but could not be read: "+api.ParseError(err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshed)...)
}

// Read refreshes the state from the API, keeping the secret from the prior state.
func (o *OtelLogsExport) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.OtelLogsExport
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError("Error reading OpenTelemetry logs export", "Could not validate the resource IDs: "+err.Error())
		return
	}

	secret := types.StringNull()
	if state.Destination != nil && state.Destination.Credential != nil {
		secret = state.Destination.Credential.Secret
	}

	refreshed, err := o.retrieveOtelLogsExport(ctx, IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.Id], secret)
	if err != nil {
		if notFound, _ := api.CheckResourceNotFoundError(err); notFound {
			tflog.Info(ctx, "OpenTelemetry logs export not found, removing it from state")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading OpenTelemetry logs export", "Could not read OpenTelemetry logs export: "+api.ParseError(err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshed)...)
}

// Update replaces the integration's settings with the plan.
func (o *OtelLogsExport) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state providerschema.OtelLogsExport
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError("Error updating OpenTelemetry logs export", "Could not validate the resource IDs: "+err.Error())
		return
	}

	organizationId, projectId, id := IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.Id]

	if err := o.putOtelLogsExport(ctx, organizationId, projectId, id, plan); err != nil {
		resp.Diagnostics.AddError("Error updating OpenTelemetry logs export", "Could not update OpenTelemetry logs export: "+api.ParseError(err))
		return
	}

	refreshed, err := o.retrieveOtelLogsExport(ctx, organizationId, projectId, id, plan.Destination.Credential.Secret)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OpenTelemetry logs export", "Could not read OpenTelemetry logs export after update: "+api.ParseError(err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshed)...)
}

// Delete deletes the integration. One that is already gone is not an error.
func (o *OtelLogsExport) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.OtelLogsExport
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError("Error deleting OpenTelemetry logs export", "Could not validate the resource IDs: "+err.Error())
		return
	}

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/%s",
		o.HostURL, IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.Id])
	cfg := api.EndpointCfg{Url: url, Method: http.MethodDelete, SuccessStatus: http.StatusNoContent}
	if _, err := o.ClientV1.ExecuteWithRetry(ctx, cfg, nil, o.Token, nil); err != nil {
		if notFound, _ := api.CheckResourceNotFoundError(err); notFound {
			tflog.Info(ctx, "OpenTelemetry logs export already deleted")
			return
		}
		resp.Diagnostics.AddError("Error deleting OpenTelemetry logs export", "Could not delete OpenTelemetry logs export: "+api.ParseError(err))
	}
}

// ImportState imports an integration by "id=<id>,organization_id=<org>,project_id=<project>".
// The API never returns the secret, so set destination.credential.secret in the configuration
// and run apply once after the import.
func (o *OtelLogsExport) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (o *OtelLogsExport) putOtelLogsExport(ctx context.Context, organizationId, projectId, id string, plan providerschema.OtelLogsExport) error {
	headers := stringMap(plan.Destination.Headers)
	if headers == nil {
		headers = map[string]string{}
	}

	tags := stringMap(plan.Tags)
	if tags == nil {
		tags = map[string]string{}
	}

	body := otelexportapi.UpdateOtelExportLogsRequest{
		Name:    plan.Name.ValueString(),
		Enabled: plan.Enabled.ValueBool(),
		Destination: otelexportapi.UpdateDestinationRequest{
			Endpoint:   plan.Destination.Endpoint.ValueString(),
			Headers:    headers,
			Credential: otelExportCredentialRequest(plan.Destination.Credential),
		},
		Targets:   otelLogsTargets(plan.Targets),
		Redaction: otelRedaction(plan.Redaction),
		Tags:      tags,
	}

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/%s", o.HostURL, organizationId, projectId, id)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPut, SuccessStatus: http.StatusOK}
	_, err := o.ClientV1.ExecuteWithRetry(ctx, cfg, body, o.Token, nil)

	return err
}

func (o *OtelLogsExport) retrieveOtelLogsExport(
	ctx context.Context, organizationId, projectId, id string, secret types.String,
) (*providerschema.OtelLogsExport, error) {
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/%s", o.HostURL, organizationId, projectId, id)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := o.ClientV1.ExecuteWithRetry(ctx, cfg, nil, o.Token, nil)
	if err != nil {
		return nil, err
	}

	integration := otelexportapi.GetOtelExportIntegrationResponse{}
	if err := json.Unmarshal(response.Body, &integration); err != nil {
		return nil, fmt.Errorf("%w: %w", internalerrors.ErrUnmarshallingResponse, err)
	}

	return providerschema.NewOtelLogsExport(ctx, integration, organizationId, projectId, secret)
}

func otelLogsTargets(targets []providerschema.OtelLogsExportTarget) []otelexportapi.LogsTarget {
	out := make([]otelexportapi.LogsTarget, 0, len(targets))
	for _, t := range targets {
		out = append(out, otelexportapi.LogsTarget{ClusterId: t.ClusterId.ValueString(), LogSources: stringSlice(t.LogSources)})
	}

	return out
}

// otelRedaction sends every flag. The schema requires them all, so none is null here.
func otelRedaction(r *providerschema.OtelExportRedaction) otelexportapi.Redaction {
	return otelexportapi.Redaction{Policy: otelexportapi.RedactionPolicy{
		RedactQueryText:    r.Policy.RedactQueryText.ValueBool(),
		RedactDocumentKeys: r.Policy.RedactDocumentKeys.ValueBool(),
		RedactUserNames:    r.Policy.RedactUserNames.ValueBool(),
	}}
}
