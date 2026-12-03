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
	_ resource.Resource                = (*OtelMetricsExport)(nil)
	_ resource.ResourceWithConfigure   = (*OtelMetricsExport)(nil)
	_ resource.ResourceWithImportState = (*OtelMetricsExport)(nil)
)

// OtelMetricsExport is the OpenTelemetry metrics export resource implementation.
type OtelMetricsExport struct {
	*providerschema.Data
}

// NewOtelMetricsExport is a helper function to simplify the provider implementation.
func NewOtelMetricsExport() resource.Resource {
	return &OtelMetricsExport{}
}

// Metadata returns the resource type name.
func (o *OtelMetricsExport) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_otel_metrics_export"
}

// Schema defines the schema for the resource.
func (o *OtelMetricsExport) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = OtelMetricsExportSchema()
}

// Configure adds the provider configured client to the resource.
func (o *OtelMetricsExport) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (o *OtelMetricsExport) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.OtelMetricsExport
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	organizationId := plan.OrganizationId.ValueString()
	projectId := plan.ProjectId.ValueString()

	body := otelexportapi.CreateOtelExportMetricsRequest{
		Name: plan.Name.ValueString(),
		Kind: plan.Kind.ValueString(),
		Destination: otelexportapi.CreateDestinationRequest{
			Endpoint:   plan.Destination.Endpoint.ValueString(),
			Headers:    stringMap(plan.Destination.Headers),
			Credential: otelExportCredentialRequest(plan.Destination.Credential),
		},
		Targets: otelMetricsTargets(plan.Targets),
		Metrics: otelMetricSelections(plan.Metrics),
		Tags:    stringMap(plan.Tags),
	}

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/metrics", o.HostURL, organizationId, projectId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPost, SuccessStatus: http.StatusCreated}
	response, err := o.ClientV1.ExecuteWithRetry(ctx, cfg, body, o.Token, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error creating OpenTelemetry metrics export", "Could not create OpenTelemetry metrics export: "+api.ParseError(err))
		return
	}

	created := otelexportapi.CreateOtelExportResponse{}
	if err := json.Unmarshal(response.Body, &created); err != nil {
		resp.Diagnostics.AddError("Error creating OpenTelemetry metrics export", fmt.Sprintf("%s: %s", internalerrors.ErrUnmarshallingResponse, err))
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
		if err := o.putOtelMetricsExport(ctx, organizationId, projectId, created.Id, plan); err != nil {
			resp.Diagnostics.AddError("Error disabling OpenTelemetry metrics export",
				"The integration "+created.Id+" was created but could not be disabled: "+api.ParseError(err))
			return
		}
	}

	refreshed, err := o.retrieveOtelMetricsExport(ctx, organizationId, projectId, created.Id, plan.Destination.Credential.Secret)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OpenTelemetry metrics export",
			"The integration "+created.Id+" was created but could not be read: "+api.ParseError(err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshed)...)
}

// Read refreshes the state from the API, keeping the secret from the prior state.
func (o *OtelMetricsExport) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.OtelMetricsExport
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError("Error reading OpenTelemetry metrics export", "Could not validate the resource IDs: "+err.Error())
		return
	}

	secret := types.StringNull()
	if state.Destination != nil && state.Destination.Credential != nil {
		secret = state.Destination.Credential.Secret
	}

	refreshed, err := o.retrieveOtelMetricsExport(ctx, IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.Id], secret)
	if err != nil {
		if notFound, _ := api.CheckResourceNotFoundError(err); notFound {
			tflog.Info(ctx, "OpenTelemetry metrics export not found, removing it from state")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading OpenTelemetry metrics export", "Could not read OpenTelemetry metrics export: "+api.ParseError(err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshed)...)
}

// Update replaces the integration's settings with the plan.
func (o *OtelMetricsExport) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state providerschema.OtelMetricsExport
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError("Error updating OpenTelemetry metrics export", "Could not validate the resource IDs: "+err.Error())
		return
	}

	organizationId, projectId, id := IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.Id]

	if err := o.putOtelMetricsExport(ctx, organizationId, projectId, id, plan); err != nil {
		resp.Diagnostics.AddError("Error updating OpenTelemetry metrics export", "Could not update OpenTelemetry metrics export: "+api.ParseError(err))
		return
	}

	refreshed, err := o.retrieveOtelMetricsExport(ctx, organizationId, projectId, id, plan.Destination.Credential.Secret)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OpenTelemetry metrics export", "Could not read OpenTelemetry metrics export after update: "+api.ParseError(err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshed)...)
}

// Delete deletes the integration. One that is already gone is not an error.
func (o *OtelMetricsExport) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.OtelMetricsExport
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError("Error deleting OpenTelemetry metrics export", "Could not validate the resource IDs: "+err.Error())
		return
	}

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/%s",
		o.HostURL, IDs[providerschema.OrganizationId], IDs[providerschema.ProjectId], IDs[providerschema.Id])
	cfg := api.EndpointCfg{Url: url, Method: http.MethodDelete, SuccessStatus: http.StatusNoContent}
	if _, err := o.ClientV1.ExecuteWithRetry(ctx, cfg, nil, o.Token, nil); err != nil {
		if notFound, _ := api.CheckResourceNotFoundError(err); notFound {
			tflog.Info(ctx, "OpenTelemetry metrics export already deleted")
			return
		}
		resp.Diagnostics.AddError("Error deleting OpenTelemetry metrics export", "Could not delete OpenTelemetry metrics export: "+api.ParseError(err))
	}
}

// ImportState imports an integration by "id=<id>,organization_id=<org>,project_id=<project>".
// The API never returns the secret, so set destination.credential.secret in the configuration
// and run apply once after the import.
func (o *OtelMetricsExport) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (o *OtelMetricsExport) putOtelMetricsExport(ctx context.Context, organizationId, projectId, id string, plan providerschema.OtelMetricsExport) error {
	headers := stringMap(plan.Destination.Headers)
	if headers == nil {
		headers = map[string]string{}
	}

	tags := stringMap(plan.Tags)
	if tags == nil {
		tags = map[string]string{}
	}

	body := otelexportapi.UpdateOtelExportMetricsRequest{
		Name:    plan.Name.ValueString(),
		Enabled: plan.Enabled.ValueBool(),
		Destination: otelexportapi.UpdateDestinationRequest{
			Endpoint:   plan.Destination.Endpoint.ValueString(),
			Headers:    headers,
			Credential: otelExportCredentialRequest(plan.Destination.Credential),
		},
		Targets: otelMetricsTargets(plan.Targets),
		Metrics: otelMetricSelections(plan.Metrics),
		Tags:    tags,
	}

	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/%s", o.HostURL, organizationId, projectId, id)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPut, SuccessStatus: http.StatusOK}
	_, err := o.ClientV1.ExecuteWithRetry(ctx, cfg, body, o.Token, nil)

	return err
}

func (o *OtelMetricsExport) retrieveOtelMetricsExport(
	ctx context.Context, organizationId, projectId, id string, secret types.String,
) (*providerschema.OtelMetricsExport, error) {
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/%s", o.HostURL, organizationId, projectId, id)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := o.ClientV1.ExecuteWithRetry(ctx, cfg, nil, o.Token, nil)
	if err != nil {
		return nil, err
	}

	integration := otelexportapi.GetOtelExportIntegrationResponse{}
	if err := json.Unmarshal(response.Body, &integration); err != nil {
		return nil, fmt.Errorf("%s: %w", internalerrors.ErrUnmarshallingResponse, err)
	}

	return providerschema.NewOtelMetricsExport(ctx, integration, organizationId, projectId, secret)
}

func otelExportCredentialRequest(c *providerschema.OtelExportCredential) otelexportapi.CredentialRequest {
	request := otelexportapi.CredentialRequest{Secret: c.Secret.ValueString()}

	// Unknown on create when the configuration leaves it out: the API derives it for a known vendor.
	if !c.HeaderName.IsNull() && !c.HeaderName.IsUnknown() {
		request.HeaderName = c.HeaderName.ValueStringPointer()
	}

	return request
}

func otelMetricsTargets(targets []providerschema.OtelMetricsExportTarget) []otelexportapi.MetricsTarget {
	out := make([]otelexportapi.MetricsTarget, 0, len(targets))
	for _, t := range targets {
		out = append(out, otelexportapi.MetricsTarget{ClusterId: t.ClusterId.ValueString(), Services: stringSlice(t.Services)})
	}

	return out
}

func otelMetricSelections(metrics []providerschema.OtelExportMetricSelectionData) []otelexportapi.MetricSelection {
	out := make([]otelexportapi.MetricSelection, 0, len(metrics))
	for _, m := range metrics {
		selection := otelexportapi.MetricSelection{Service: m.Service.ValueString(), MetricNames: stringSlice(m.MetricNames)}
		if m.All.ValueBool() {
			all := true
			selection.All = &all
		}
		out = append(out, selection)
	}

	return out
}

func stringSlice(values []types.String) []string {
	if values == nil {
		return nil
	}

	out := make([]string, 0, len(values))
	for _, v := range values {
		out = append(out, v.ValueString())
	}

	return out
}

func stringMap(values map[string]types.String) map[string]string {
	if values == nil {
		return nil
	}

	out := make(map[string]string, len(values))
	for k, v := range values {
		out[k] = v.ValueString()
	}

	return out
}
