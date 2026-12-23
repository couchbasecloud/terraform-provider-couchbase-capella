package resources

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance_window"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

func testClusterMaintenanceWindowModel() providerschema.ClusterMaintenanceWindow {
	return providerschema.ClusterMaintenanceWindow{
		OrganizationId:  types.StringValue(testOrgID),
		ProjectId:       types.StringValue(testProjectID),
		ClusterId:       types.StringValue(testClusterID),
		PreferredDay:    types.StringValue("sunday"),
		PreferredHour:   types.Int64Value(2),
		PreferredMinute: types.Int64Value(30),
	}
}

// newTestClusterMaintenanceWindow wires the resource to a server that answers every request with
// status and body, and counts the requests it receives.
func newTestClusterMaintenanceWindow(t *testing.T, status int, body string) (*ClusterMaintenanceWindow, *int32) {
	t.Helper()
	var requests int32
	data := newTestProviderData(t, func(w http.ResponseWriter, _ *http.Request) {
		atomic.AddInt32(&requests, 1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	return &ClusterMaintenanceWindow{Data: data}, &requests
}

func TestClusterMaintenanceWindowSchemaValidators(t *testing.T) {
	attrs := ClusterMaintenanceWindowSchema().Attributes

	validateString := func(name, value string) bool {
		attr, ok := attrs[name].(*schema.StringAttribute)
		require.True(t, ok, name)
		resp := &validator.StringResponse{}
		for _, v := range attr.Validators {
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
		}
		return !resp.Diagnostics.HasError()
	}
	validateInt64 := func(name string, value int64) bool {
		attr, ok := attrs[name].(*schema.Int64Attribute)
		require.True(t, ok, name)
		resp := &validator.Int64Response{}
		for _, v := range attr.Validators {
			v.ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(value)}, resp)
		}
		return !resp.Diagnostics.HasError()
	}

	t.Run("accepts every lowercase weekday", func(t *testing.T) {
		for _, day := range []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"} {
			assert.True(t, validateString("preferred_day", day), day)
		}
	})
	t.Run("rejects capitalised or unknown days", func(t *testing.T) {
		for _, day := range []string{"Sunday", "SUNDAY", "funday", ""} {
			assert.False(t, validateString("preferred_day", day), day)
		}
	})
	t.Run("accepts hour and minute bounds", func(t *testing.T) {
		assert.True(t, validateInt64("preferred_hour", 0))
		assert.True(t, validateInt64("preferred_hour", 23))
		assert.True(t, validateInt64("preferred_minute", 0))
		assert.True(t, validateInt64("preferred_minute", 59))
	})
	t.Run("rejects out of range hour and minute", func(t *testing.T) {
		assert.False(t, validateInt64("preferred_hour", 24))
		assert.False(t, validateInt64("preferred_hour", -1))
		assert.False(t, validateInt64("preferred_minute", 60))
		assert.False(t, validateInt64("preferred_minute", -1))
	})
}

func TestClusterMaintenanceWindowCreateConflict(t *testing.T) {
	ctx := context.Background()
	r, requests := newTestClusterMaintenanceWindow(t, http.StatusConflict,
		`{"code":4067,"message":"exists","httpStatusCode":409}`)

	s := ClusterMaintenanceWindowSchema()
	plan := tfsdk.Plan{Schema: s}
	require.False(t, plan.Set(ctx, testClusterMaintenanceWindowModel()).HasError())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s}}

	r.Create(ctx, resource.CreateRequest{Plan: plan}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Cluster maintenance window already exists", resp.Diagnostics.Errors()[0].Summary())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "terraform import couchbase-capella_cluster_maintenance_window")
	assert.Equal(t, int32(1), atomic.LoadInt32(requests), "a 409 must not be followed by any other request")
	assert.True(t, resp.State.Raw.IsNull(), "nothing may be written to state")
}

func TestClusterMaintenanceWindowCreate(t *testing.T) {
	ctx := context.Background()
	var (
		methods []string
		posted  cluster_maintenance_window.MaintenanceWindow
	)
	data := newTestProviderData(t, func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &posted)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"preferredDay":"sunday","preferredHour":2,"preferredMinute":30}`))
	})
	r := &ClusterMaintenanceWindow{Data: data}

	s := ClusterMaintenanceWindowSchema()
	plan := tfsdk.Plan{Schema: s}
	require.False(t, plan.Set(ctx, testClusterMaintenanceWindowModel()).HasError())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s}}

	r.Create(ctx, resource.CreateRequest{Plan: plan}, resp)

	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	require.Empty(t, resp.Diagnostics.Warnings(), resp.Diagnostics)
	assert.Equal(t, []string{http.MethodPost, http.MethodGet}, methods)
	assert.Equal(t, cluster_maintenance_window.MaintenanceWindow{PreferredDay: "sunday", PreferredHour: 2, PreferredMinute: 30}, posted)
	var got providerschema.ClusterMaintenanceWindow
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, testClusterMaintenanceWindowModel(), got)
}

// The window moves to midnight, so a payload that drops zero values fails.
func TestClusterMaintenanceWindowUpdate(t *testing.T) {
	ctx := context.Background()
	var requests, putBodies []string
	window := `{"preferredDay":"sunday","preferredHour":2,"preferredMinute":30}`
	data := newTestProviderData(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPut {
			body, _ := io.ReadAll(r.Body)
			putBodies = append(putBodies, string(body))
			window = string(body)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(window))
	})
	r := &ClusterMaintenanceWindow{Data: data}

	s := ClusterMaintenanceWindowSchema()
	state := tfsdk.State{Schema: s}
	require.False(t, state.Set(ctx, testClusterMaintenanceWindowModel()).HasError())
	want := testClusterMaintenanceWindowModel()
	want.PreferredDay = types.StringValue("monday")
	want.PreferredHour = types.Int64Value(0)
	want.PreferredMinute = types.Int64Value(0)
	plan := tfsdk.Plan{Schema: s}
	require.False(t, plan.Set(ctx, want).HasError())
	resp := &resource.UpdateResponse{State: state}

	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, resp)

	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	windowPath := "/v4/organizations/" + testOrgID + "/projects/" + testProjectID + "/clusters/" + testClusterID + "/maintenanceWindow"
	assert.Equal(t, []string{http.MethodPut + " " + windowPath, http.MethodGet + " " + windowPath}, requests)
	require.Len(t, putBodies, 1)
	assert.JSONEq(t, `{"preferredDay":"monday","preferredHour":0,"preferredMinute":0}`, putBodies[0])
	var got providerschema.ClusterMaintenanceWindow
	require.False(t, resp.State.Get(ctx, &got).HasError())
	assert.Equal(t, want, got)
}

func TestClusterMaintenanceWindowRead(t *testing.T) {
	tests := []struct {
		name          string
		status        int
		body          string
		expectError   bool
		expectRemoved bool
	}{
		{
			name:          "404 removes the resource from state",
			status:        http.StatusNotFound,
			body:          `{"code":4066,"message":"not found","httpStatusCode":404}`,
			expectRemoved: true,
		},
		{
			name:        "500 keeps the state",
			status:      http.StatusInternalServerError,
			body:        `{"code":10000,"message":"boom","httpStatusCode":500}`,
			expectError: true,
		},
		{
			name:        "403 keeps the state",
			status:      http.StatusForbidden,
			body:        `{"code":1002,"message":"forbidden","httpStatusCode":403}`,
			expectError: true,
		},
		{
			name:   "200 refreshes the state",
			status: http.StatusOK,
			body:   `{"preferredDay":"wednesday","preferredHour":23,"preferredMinute":59}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			r, _ := newTestClusterMaintenanceWindow(t, tt.status, tt.body)

			s := ClusterMaintenanceWindowSchema()
			state := tfsdk.State{Schema: s}
			require.False(t, state.Set(ctx, testClusterMaintenanceWindowModel()).HasError())
			resp := &resource.ReadResponse{State: state}

			r.Read(ctx, resource.ReadRequest{State: state}, resp)

			assert.Equal(t, tt.expectError, resp.Diagnostics.HasError())
			assert.Equal(t, tt.expectRemoved, resp.State.Raw.IsNull())
			if tt.expectRemoved {
				return
			}

			var got providerschema.ClusterMaintenanceWindow
			require.False(t, resp.State.Get(ctx, &got).HasError())
			want := testClusterMaintenanceWindowModel()
			if tt.status == http.StatusOK {
				want.PreferredDay = types.StringValue("wednesday")
				want.PreferredHour = types.Int64Value(23)
				want.PreferredMinute = types.Int64Value(59)
			}
			assert.Equal(t, want, got)
		})
	}
}

func TestClusterMaintenanceWindowDeleteNotFound(t *testing.T) {
	ctx := context.Background()
	r, _ := newTestClusterMaintenanceWindow(t, http.StatusNotFound,
		`{"code":4066,"message":"not found","httpStatusCode":404}`)

	state := tfsdk.State{Schema: ClusterMaintenanceWindowSchema()}
	require.False(t, state.Set(ctx, testClusterMaintenanceWindowModel()).HasError())
	resp := &resource.DeleteResponse{State: state}

	r.Delete(ctx, resource.DeleteRequest{State: state}, resp)

	assert.False(t, resp.Diagnostics.HasError(), "a window that is already gone is not an error")
}
