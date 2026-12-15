package resources

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/converge"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	_ resource.Resource                = (*ConvergeMongoDBAdminUser)(nil)
	_ resource.ResourceWithConfigure   = (*ConvergeMongoDBAdminUser)(nil)
	_ resource.ResourceWithImportState = (*ConvergeMongoDBAdminUser)(nil)
)

// v4 error codes the admin user API answers with.
const (
	errCodeConvergeAdminExists    = 4063
	errCodeConvergeProxyUnhealthy = 4065
)

// ConvergeMongoDBAdminUser is the MongoDB admin user of a cluster that runs Converge for MongoDB.
type ConvergeMongoDBAdminUser struct {
	*providerschema.Data
}

// NewConvergeMongoDBAdminUser is used in (p *capellaProvider) Resources for building the provider.
func NewConvergeMongoDBAdminUser() resource.Resource {
	return &ConvergeMongoDBAdminUser{}
}

// Metadata returns the Converge MongoDB admin user resource type name.
func (c *ConvergeMongoDBAdminUser) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_converge_mongodb_admin_user"
}

// Schema defines the schema for the Converge MongoDB admin user resource.
func (c *ConvergeMongoDBAdminUser) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ConvergeMongoDBAdminUserSchema()
}

// Configure is used to configure the Converge MongoDB admin user resource with the provider data.
func (c *ConvergeMongoDBAdminUser) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create creates the cluster's MongoDB admin user, or takes over the one it already has.
func (c *ConvergeMongoDBAdminUser) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan providerschema.ConvergeMongoDBAdminUser
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = plan.OrganizationId.ValueString()
		projectId      = plan.ProjectId.ValueString()
		clusterId      = plan.ClusterId.ValueString()
		url            = c.adminUserURL(organizationId, projectId, clusterId)
	)

	ctx = tflog.SetField(ctx, "cluster_id", clusterId)
	tflog.Info(ctx, "creating the Converge MongoDB admin user")

	user, err := c.callAdminUser(ctx, api.EndpointCfg{Url: url, Method: http.MethodPost, SuccessStatus: http.StatusCreated})

	switch {
	case err == nil:
	case isConvergeAdminExistsError(err):
		// The admin user can't be deleted, so it outlives a destroy or a replace. Take it over
		// as an import would, rather than resetting a password someone may still be using.
		tflog.Info(ctx, "the cluster already has a Converge MongoDB admin user, taking it over without its password")

		user, err = c.callAdminUser(ctx, api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK})
		if err != nil {
			resp.Diagnostics.AddError(
				"Error Creating Converge MongoDB Admin User",
				"The cluster "+clusterId+" already has a MongoDB admin user, but it could not be read: "+api.ParseError(err),
			)
			return
		}

		resp.Diagnostics.AddWarning(
			"Existing Converge MongoDB Admin User Taken Over",
			"The cluster already had a MongoDB admin user, so Terraform now manages it without knowing its password. "+
				"Change `reset` to give it a new password.",
		)
	default:
		resp.Diagnostics.AddError(
			"Error Creating Converge MongoDB Admin User",
			"Could not create the MongoDB admin user of cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	// reset is Optional and Computed, so it is unknown when it isn't configured.
	reset := plan.Reset
	if reset.IsUnknown() {
		reset = types.Int64Null()
	}

	state, diags := providerschema.NewConvergeMongoDBAdminUser(ctx, organizationId, projectId, clusterId, user, types.StringNull(), reset)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Read refreshes the admin user, keeping the known password since the API never returns it.
func (c *ConvergeMongoDBAdminUser) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state providerschema.ConvergeMongoDBAdminUser
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	IDs, err := state.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading Converge MongoDB Admin User",
			"Could not validate the Converge MongoDB admin user state: "+err.Error(),
		)
		return
	}

	var (
		organizationId = IDs[providerschema.OrganizationId]
		projectId      = IDs[providerschema.ProjectId]
		clusterId      = IDs[providerschema.ClusterId]
	)

	ctx = tflog.SetField(ctx, "cluster_id", clusterId)

	cfg := api.EndpointCfg{Url: c.adminUserURL(organizationId, projectId, clusterId), Method: http.MethodGet, SuccessStatus: http.StatusOK}
	user, err := c.callAdminUser(ctx, cfg)
	if err != nil {
		resourceNotFound, errString := api.CheckResourceNotFoundError(err)
		if resourceNotFound {
			tflog.Info(ctx, "the Converge MongoDB admin user or its cluster doesn't exist, removing it from the state")
			resp.State.RemoveResource(ctx)
			return
		}

		// Keep the last known state so that plan still works while the cluster is turned off,
		// deploying or its proxy is unhealthy. An import has no state to keep, so it still fails.
		if isConvergeAdminUserUnavailableError(err) && !state.OrganizationId.IsNull() {
			tflog.Warn(ctx, "the Converge MongoDB admin user can't be read right now, keeping the last known state")
			resp.Diagnostics.AddWarning("Converge MongoDB Admin User Not Refreshed", warningClusterUnavailableOnRead+errString)
			return
		}

		resp.Diagnostics.AddError(
			"Error Reading Converge MongoDB Admin User",
			"Could not read the MongoDB admin user of cluster "+clusterId+": "+errString,
		)
		return
	}

	refreshed, diags := providerschema.NewConvergeMongoDBAdminUser(ctx, organizationId, projectId, clusterId, user, state.Password, state.Reset)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshed)...)
}

// Update resets the admin user, giving it a new password.
func (c *ConvergeMongoDBAdminUser) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state providerschema.ConvergeMongoDBAdminUser
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		organizationId = state.OrganizationId.ValueString()
		projectId      = state.ProjectId.ValueString()
		clusterId      = state.ClusterId.ValueString()
	)

	// Every other attribute requires replacement and an unset reset keeps its state value,
	// so an update is always a new reset value.
	ctx = tflog.SetField(ctx, "cluster_id", clusterId)
	tflog.Info(ctx, "resetting the Converge MongoDB admin user")

	cfg := api.EndpointCfg{Url: c.adminUserURL(organizationId, projectId, clusterId) + "/reset", Method: http.MethodPost, SuccessStatus: http.StatusOK}
	user, err := c.callAdminUser(ctx, cfg)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Resetting Converge MongoDB Admin User",
			"Could not reset the MongoDB admin user of cluster "+clusterId+": "+api.ParseError(err),
		)
		return
	}

	refreshed, diags := providerschema.NewConvergeMongoDBAdminUser(ctx, organizationId, projectId, clusterId, user, state.Password, plan.Reset)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, refreshed)...)
}

// Delete only removes the admin user from the state, since Capella's v4 API can't delete it.
// https://docs.couchbase.com/cloud/management-api-reference/index.html#tag/Converge-for-MongoDB
func (c *ConvergeMongoDBAdminUser) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state providerschema.ConvergeMongoDBAdminUser
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx = tflog.SetField(ctx, "cluster_id", state.ClusterId.ValueString())
	tflog.Info(ctx, "removing the Converge MongoDB admin user from the state, it stays on the cluster")

	resp.Diagnostics.AddWarning(
		"Converge MongoDB Admin User Not Deleted",
		"A cluster's MongoDB admin user can't be deleted, so it was only removed from the Terraform state. "+
			"It stays on the cluster with its current password until the cluster is deleted.",
	)
}

// ImportState imports the cluster's MongoDB admin user, without its password.
// example: cluster_id=cluster123,project_id=proj123,organization_id=org123
func (c *ConvergeMongoDBAdminUser) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("cluster_id"), req, resp)
}

func (c *ConvergeMongoDBAdminUser) adminUserURL(organizationId, projectId, clusterId string) string {
	return fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/converge/mongodb/adminUser",
		c.HostURL,
		organizationId,
		projectId,
		clusterId,
	)
}

// callAdminUser sends a request to the admin user API and decodes the admin user it returns.
func (c *ConvergeMongoDBAdminUser) callAdminUser(ctx context.Context, cfg api.EndpointCfg) (*converge.MongoDBUser, error) {
	response, err := c.ClientV1.ExecuteWithRetry(ctx, cfg, nil, c.Token, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrExecutingRequest, err)
	}

	var user converge.MongoDBUser
	if err = json.Unmarshal(response.Body, &user); err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrUnmarshallingResponse, err)
	}

	return &user, nil
}

func isConvergeAdminExistsError(err error) bool {
	var apiError *api.Error
	return stderrors.As(err, &apiError) && apiError.Code == errCodeConvergeAdminExists
}

// isConvergeAdminUserUnavailableError reports whether the cluster's state or an unhealthy proxy blocks the admin user for now.
func isConvergeAdminUserUnavailableError(err error) bool {
	var apiError *api.Error
	if !stderrors.As(err, &apiError) {
		return false
	}

	invalidClusterState := apiError.HttpStatusCode == http.StatusUnprocessableEntity &&
		strings.HasPrefix(apiError.Message, "Unable to process request because cluster is in")

	return invalidClusterState || apiError.Code == errCodeConvergeProxyUnhealthy
}
