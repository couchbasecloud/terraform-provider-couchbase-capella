package resources

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/converge"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

const (
	testConvergeAdminUserPath = "/v4/organizations/" + testOrgID + "/projects/" + testProjectID + "/clusters/" + testClusterID + "/converge/mongodb/adminUser"
	testConvergeOldPassword   = "oldPassword"
	testConvergeNewPassword   = "newPassword"
)

var (
	convergeCreate = http.MethodPost + " " + testConvergeAdminUserPath
	convergeGet    = http.MethodGet + " " + testConvergeAdminUserPath
	convergeReset  = http.MethodPost + " " + testConvergeAdminUserPath + "/reset"

	convergeRootRole = converge.MongoDBRole{Role: "root", Database: "admin"}
	convergeReadRole = converge.MongoDBRole{Role: "read", Database: "admin"}
)

// convergeAPIResponse is what the fake admin user API answers a request with.
type convergeAPIResponse struct {
	status int
	body   any
}

func convergeAdminUserBody(password string, roles ...converge.MongoDBRole) converge.MongoDBUser {
	user := converge.MongoDBUser{Name: "admin", Database: "admin", Roles: roles}
	if password != "" {
		user.Password = &password
	}

	return user
}

func convergeErrorResponse(status, code int, message string) convergeAPIResponse {
	return convergeAPIResponse{status: status, body: map[string]any{"code": code, "httpStatusCode": status, "message": message}}
}

// convergeAdminUserServer answers each "METHOD path" with its response and records the requests it gets.
func convergeAdminUserServer(t *testing.T, responses map[string]convergeAPIResponse) (*ConvergeMongoDBAdminUser, *[]string) {
	t.Helper()

	var requests []string
	data := newTestProviderData(t, func(w http.ResponseWriter, r *http.Request) {
		request := r.Method + " " + r.URL.Path
		requests = append(requests, request)

		response, ok := responses[request]
		if !ok {
			t.Errorf("unexpected request %s", request)
			w.WriteHeader(http.StatusTeapot)
			return
		}

		w.WriteHeader(response.status)
		_ = json.NewEncoder(w).Encode(response.body)
	})

	return &ConvergeMongoDBAdminUser{Data: data}, &requests
}

func convergeAdminUserModel(t *testing.T, password types.String, reset types.Int64, roles ...converge.MongoDBRole) providerschema.ConvergeMongoDBAdminUser {
	t.Helper()

	user := convergeAdminUserBody("", roles...)
	model, diags := providerschema.NewConvergeMongoDBAdminUser(t.Context(), testOrgID, testProjectID, testClusterID, &user, password, reset)
	assertNoDiags(t, diags)

	return *model
}

// convergeAdminUserPlan is the plan Terraform makes for a create or a reset, where roles and password are unknown.
func convergeAdminUserPlan(t *testing.T, reset types.Int64) tfsdk.Plan {
	t.Helper()

	model := convergeAdminUserModel(t, types.StringUnknown(), reset)
	model.Roles = types.ListUnknown(model.Roles.ElementType(t.Context()))

	schema := ConvergeMongoDBAdminUserSchema()
	plan := tfsdk.Plan{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(t.Context()), nil)}
	assertNoDiags(t, plan.Set(t.Context(), model))

	return plan
}

func convergeAdminUserState(t *testing.T, model *providerschema.ConvergeMongoDBAdminUser, importID string) tfsdk.State {
	t.Helper()

	schema := ConvergeMongoDBAdminUserSchema()
	state := tfsdk.State{Schema: schema, Raw: tftypes.NewValue(schema.Type().TerraformType(t.Context()), nil)}
	if model != nil {
		assertNoDiags(t, state.Set(t.Context(), model))
	}
	if importID != "" {
		assertNoDiags(t, state.SetAttribute(t.Context(), path.Root("cluster_id"), importID))
	}

	return state
}

// assertConvergeAdminUser checks the IDs, password, reset and roles held in state.
func assertConvergeAdminUser(t *testing.T, state tfsdk.State, password types.String, reset types.Int64, roles ...converge.MongoDBRole) {
	t.Helper()

	var got providerschema.ConvergeMongoDBAdminUser
	assertNoDiags(t, state.Get(t.Context(), &got))

	var gotRoles []providerschema.ConvergeMongoDBRole
	assertNoDiags(t, got.Roles.ElementsAs(t.Context(), &gotRoles, false))

	wantRoles := make([]providerschema.ConvergeMongoDBRole, 0, len(roles))
	for _, role := range roles {
		wantRoles = append(wantRoles, providerschema.ConvergeMongoDBRole{Role: types.StringValue(role.Role), Database: types.StringValue(role.Database)})
	}

	assert.Equal(t, testOrgID, got.OrganizationId.ValueString())
	assert.Equal(t, testProjectID, got.ProjectId.ValueString())
	assert.Equal(t, testClusterID, got.ClusterId.ValueString())
	assert.Equal(t, "admin", got.Name.ValueString())
	assert.Equal(t, "admin", got.Database.ValueString())
	assert.Equal(t, password, got.Password)
	assert.Equal(t, reset, got.Reset)
	assert.Equal(t, wantRoles, gotRoles)
}

func TestConvergeMongoDBAdminUserCreate(t *testing.T) {
	adminExists := convergeErrorResponse(http.StatusConflict, errCodeConvergeAdminExists, "The cluster already has a Converge admin user. Reset it instead.")
	proxyUnhealthy := convergeErrorResponse(http.StatusConflict, errCodeConvergeProxyUnhealthy, "Unable to manage Converge users while the cluster's Converge proxy is unhealthy.")

	tests := []struct {
		name         string
		planReset    types.Int64
		responses    map[string]convergeAPIResponse
		wantRequests []string
		wantPassword types.String
		wantReset    types.Int64
		wantWarning  string
		wantError    string
	}{
		{
			name:      "the password from the create is kept",
			planReset: types.Int64Value(1),
			responses: map[string]convergeAPIResponse{
				convergeCreate: {status: http.StatusCreated, body: convergeAdminUserBody(testConvergeNewPassword, convergeRootRole)},
			},
			wantRequests: []string{convergeCreate},
			wantPassword: types.StringValue(testConvergeNewPassword),
			wantReset:    types.Int64Value(1),
		},
		{
			name:      "an unset reset is stored as null",
			planReset: types.Int64Unknown(),
			responses: map[string]convergeAPIResponse{
				convergeCreate: {status: http.StatusCreated, body: convergeAdminUserBody(testConvergeNewPassword, convergeRootRole)},
			},
			wantRequests: []string{convergeCreate},
			wantPassword: types.StringValue(testConvergeNewPassword),
			wantReset:    types.Int64Null(),
		},
		{
			name:      "an existing admin user is taken over without its password",
			planReset: types.Int64Value(2),
			responses: map[string]convergeAPIResponse{
				convergeCreate: adminExists,
				convergeGet:    {status: http.StatusOK, body: convergeAdminUserBody("", convergeRootRole)},
			},
			wantRequests: []string{convergeCreate, convergeGet},
			wantPassword: types.StringNull(),
			wantReset:    types.Int64Value(2),
			wantWarning:  "Existing Converge MongoDB Admin User Taken Over",
		},
		{
			name:      "an existing admin user that can't be read is an error",
			planReset: types.Int64Unknown(),
			responses: map[string]convergeAPIResponse{
				convergeCreate: adminExists,
				convergeGet:    proxyUnhealthy,
			},
			wantRequests: []string{convergeCreate, convergeGet},
			wantError:    "Error Creating Converge MongoDB Admin User",
		},
		{
			name:         "any other conflict is an error",
			planReset:    types.Int64Unknown(),
			responses:    map[string]convergeAPIResponse{convergeCreate: proxyUnhealthy},
			wantRequests: []string{convergeCreate},
			wantError:    "Error Creating Converge MongoDB Admin User",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, requests := convergeAdminUserServer(t, tt.responses)

			plan := convergeAdminUserPlan(t, tt.planReset)
			resp := resource.CreateResponse{State: convergeAdminUserState(t, nil, "")}
			c.Create(t.Context(), resource.CreateRequest{Plan: plan}, &resp)

			assert.Equal(t, tt.wantRequests, *requests)

			if tt.wantError != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Equal(t, tt.wantError, resp.Diagnostics.Errors()[0].Summary())
				assert.True(t, resp.State.Raw.IsNull(), "nothing should be stored on a failed create")
				return
			}

			assert.False(t, resp.Diagnostics.HasError())
			if tt.wantWarning != "" {
				require.Len(t, resp.Diagnostics.Warnings(), 1)
				assert.Equal(t, tt.wantWarning, resp.Diagnostics.Warnings()[0].Summary())
			} else {
				assert.Empty(t, resp.Diagnostics.Warnings())
			}

			assertConvergeAdminUser(t, resp.State, tt.wantPassword, tt.wantReset, convergeRootRole)
		})
	}
}

func TestConvergeMongoDBAdminUserRead(t *testing.T) {
	turnedOff := convergeErrorResponse(http.StatusUnprocessableEntity, http.StatusUnprocessableEntity, "Unable to process request because cluster is in 'Turned Off' state.")

	known := convergeAdminUserModel(t, types.StringValue(testConvergeOldPassword), types.Int64Value(2), convergeRootRole)
	importID := fmt.Sprintf("cluster_id=%s,project_id=%s,organization_id=%s", testClusterID, testProjectID, testOrgID)

	tests := []struct {
		name         string
		prior        *providerschema.ConvergeMongoDBAdminUser
		importID     string
		response     convergeAPIResponse
		wantRoles    []converge.MongoDBRole
		wantPassword types.String
		wantReset    types.Int64
		wantWarning  string
		wantError    string
		wantRemoved  bool
	}{
		{
			name:         "a refresh keeps the known password and reset and picks up changed roles",
			prior:        &known,
			response:     convergeAPIResponse{status: http.StatusOK, body: convergeAdminUserBody("", convergeReadRole)},
			wantRoles:    []converge.MongoDBRole{convergeReadRole},
			wantPassword: types.StringValue(testConvergeOldPassword),
			wantReset:    types.Int64Value(2),
		},
		{
			name:         "an import sets the IDs and has no password",
			importID:     importID,
			response:     convergeAPIResponse{status: http.StatusOK, body: convergeAdminUserBody("", convergeRootRole)},
			wantRoles:    []converge.MongoDBRole{convergeRootRole},
			wantPassword: types.StringNull(),
			wantReset:    types.Int64Null(),
		},
		{
			name:        "a missing admin user is removed from state",
			prior:       &known,
			response:    convergeErrorResponse(http.StatusNotFound, 4064, "The cluster has no Converge admin user. Create one first."),
			wantRemoved: true,
		},
		{
			name:        "a turned off cluster is a warning and keeps the state",
			prior:       &known,
			response:    turnedOff,
			wantWarning: "Converge MongoDB Admin User Not Refreshed",
		},
		{
			name:        "an unhealthy proxy is a warning and keeps the state",
			prior:       &known,
			response:    convergeErrorResponse(http.StatusConflict, errCodeConvergeProxyUnhealthy, "Unable to manage Converge users while the cluster's Converge proxy is unhealthy."),
			wantWarning: "Converge MongoDB Admin User Not Refreshed",
		},
		{
			name:      "an import while the cluster is turned off is an error",
			importID:  importID,
			response:  turnedOff,
			wantError: "Error Reading Converge MongoDB Admin User",
		},
		{
			name:      "a cluster without Converge is an error",
			prior:     &known,
			response:  convergeErrorResponse(http.StatusUnprocessableEntity, 4062, "Converge users are not supported for 'couchbase' compatible clusters."),
			wantError: "Error Reading Converge MongoDB Admin User",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, requests := convergeAdminUserServer(t, map[string]convergeAPIResponse{convergeGet: tt.response})

			prior := convergeAdminUserState(t, tt.prior, tt.importID)
			resp := resource.ReadResponse{State: prior}
			c.Read(t.Context(), resource.ReadRequest{State: prior}, &resp)

			assert.Equal(t, []string{convergeGet}, *requests)

			switch {
			case tt.wantError != "":
				require.True(t, resp.Diagnostics.HasError())
				assert.Equal(t, tt.wantError, resp.Diagnostics.Errors()[0].Summary())
			case tt.wantWarning != "":
				assert.False(t, resp.Diagnostics.HasError())
				require.Len(t, resp.Diagnostics.Warnings(), 1)
				assert.Equal(t, tt.wantWarning, resp.Diagnostics.Warnings()[0].Summary())
				assert.True(t, resp.State.Raw.Equal(prior.Raw), "the state should not change")
			case tt.wantRemoved:
				assertNoDiags(t, resp.Diagnostics)
				assert.True(t, resp.State.Raw.IsNull(), "the admin user should be removed from state")
			default:
				assertNoDiags(t, resp.Diagnostics)
				assertConvergeAdminUser(t, resp.State, tt.wantPassword, tt.wantReset, tt.wantRoles...)
			}
		})
	}
}

func TestConvergeMongoDBAdminUserUpdate(t *testing.T) {
	tests := []struct {
		name      string
		response  convergeAPIResponse
		wantError string
	}{
		{
			name:     "a reset stores the new password and the restored root role",
			response: convergeAPIResponse{status: http.StatusOK, body: convergeAdminUserBody(testConvergeNewPassword, convergeRootRole)},
		},
		{
			name:      "a failed reset is an error",
			response:  convergeErrorResponse(http.StatusConflict, errCodeConvergeProxyUnhealthy, "Unable to manage Converge users while the cluster's Converge proxy is unhealthy."),
			wantError: "Error Resetting Converge MongoDB Admin User",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, requests := convergeAdminUserServer(t, map[string]convergeAPIResponse{convergeReset: tt.response})

			// The admin user was demoted outside Terraform, which a reset puts right.
			demoted := convergeAdminUserModel(t, types.StringValue(testConvergeOldPassword), types.Int64Value(1), convergeReadRole)
			state := convergeAdminUserState(t, &demoted, "")
			plan := convergeAdminUserPlan(t, types.Int64Value(2))
			resp := resource.UpdateResponse{State: state}
			c.Update(t.Context(), resource.UpdateRequest{Plan: plan, State: state}, &resp)

			assert.Equal(t, []string{convergeReset}, *requests)

			if tt.wantError != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Equal(t, tt.wantError, resp.Diagnostics.Errors()[0].Summary())
				return
			}

			assertNoDiags(t, resp.Diagnostics)
			assertConvergeAdminUser(t, resp.State, types.StringValue(testConvergeNewPassword), types.Int64Value(2), convergeRootRole)
		})
	}
}
