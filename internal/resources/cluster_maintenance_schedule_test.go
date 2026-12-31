package resources

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

const (
	testClusterMaintenanceID = "sched-1"
	// testClusterMaintenanceBody is a queued, Couchbase-initiated record queued at 2026-12-10T02:30:00Z.
	testClusterMaintenanceBody = `{"id":"sched-1","title":"Patch","description":"","priority":"Patch","initiatedBy":"couchbase",` +
		`"currentState":"queued","versionId":"8.0.3","queueAt":"2026-12-10T02:30:00Z",` +
		`"window":{"startDate":"2026-12-05T00:00:00Z","endDate":"2026-12-20T00:00:00Z"}}`
)

type fakeClusterMaintenanceServer struct {
	mu        sync.Mutex
	methods   []string
	putBodies []string
}

func (f *fakeClusterMaintenanceServer) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...)
}

// newTestClusterMaintenanceSchedule wires the resource to a fake that answers a GET with getBody. A
// PUT moves the queueAt of the record that later GETs return, as Capella does.
func newTestClusterMaintenanceSchedule(t *testing.T, getStatus int, getBody string) (*ClusterMaintenanceSchedule, *fakeClusterMaintenanceServer) {
	t.Helper()
	fake := &fakeClusterMaintenanceServer{}
	data := newTestProviderData(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v4/organizations/"+testOrgID+"/projects/"+testProjectID+"/clusters/"+testClusterID+"/maintenances/"+testClusterMaintenanceID, r.URL.Path)
		body, _ := io.ReadAll(r.Body)
		fake.mu.Lock()
		fake.methods = append(fake.methods, r.Method)
		if r.Method == http.MethodPut {
			fake.putBodies = append(fake.putBodies, string(body))
			var reschedule struct {
				QueueAt string `json:"queueAt"`
			}
			assert.NoError(t, json.Unmarshal(body, &reschedule))
			getBody = strings.Replace(getBody, `"queueAt":"2026-12-10T02:30:00Z"`, `"queueAt":"`+reschedule.QueueAt+`"`, 1)
		}
		responseBody := getBody
		fake.mu.Unlock()

		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(getStatus)
		_, _ = w.Write([]byte(responseBody))
	})
	return &ClusterMaintenanceSchedule{Data: data}, fake
}

func unknownClusterMaintenanceDetails() providerschema.ClusterMaintenanceDetails {
	return providerschema.ClusterMaintenanceDetails{
		Title:              types.StringUnknown(),
		Description:        types.StringUnknown(),
		Priority:           types.StringUnknown(),
		ReleaseNotes:       types.ListUnknown(types.StringType),
		InitiatedBy:        types.StringUnknown(),
		CurrentState:       types.StringUnknown(),
		Window:             types.ObjectUnknown(providerschema.ClusterMaintenanceWindowRange{}.AttributeTypes()),
		SelfServiceEndDate: timetypes.NewRFC3339Unknown(),
		Progress:           types.ObjectUnknown(providerschema.ClusterMaintenanceProgress{}.AttributeTypes()),
		CompletedAt:        timetypes.NewRFC3339Unknown(),
		Audit:              types.ObjectUnknown(providerschema.CouchbaseAuditData{}.AttributeTypes()),
	}
}

func testClusterMaintenanceScheduleModel(queueAt string) providerschema.ClusterMaintenanceSchedule {
	return providerschema.ClusterMaintenanceSchedule{
		OrganizationId:            types.StringValue(testOrgID),
		ProjectId:                 types.StringValue(testProjectID),
		ClusterId:                 types.StringValue(testClusterID),
		MaintenanceId:             types.StringValue(testClusterMaintenanceID),
		QueueAt:                   timetypes.NewRFC3339ValueMust(queueAt),
		VersionId:                 types.StringUnknown(),
		ClusterMaintenanceDetails: unknownClusterMaintenanceDetails(),
	}
}

func runClusterMaintenanceScheduleCreate(t *testing.T, r *ClusterMaintenanceSchedule, queueAt string) *resource.CreateResponse {
	t.Helper()
	ctx := context.Background()
	s := ClusterMaintenanceScheduleSchema()
	plan := tfsdk.Plan{Schema: s}
	require.False(t, plan.Set(ctx, testClusterMaintenanceScheduleModel(queueAt)).HasError())
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, resp)
	return resp
}

// storedClusterMaintenanceScheduleState is the state a successful create leaves.
func storedClusterMaintenanceScheduleState(t *testing.T) tfsdk.State {
	t.Helper()
	r, _ := newTestClusterMaintenanceSchedule(t, http.StatusOK, testClusterMaintenanceBody)
	resp := runClusterMaintenanceScheduleCreate(t, r, "2026-12-10T02:30:00Z")
	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	return resp.State
}

func TestClusterMaintenanceScheduleCreate(t *testing.T) {
	tests := []struct {
		name            string
		getStatus       int
		getBody         string
		queueAt         string
		expectedCalls   []string
		expectedError   string
		expectedPutBody string
	}{
		{
			name:          "same instant skips the PUT",
			getStatus:     http.StatusOK,
			getBody:       testClusterMaintenanceBody,
			queueAt:       "2026-12-10T02:30:00+00:00",
			expectedCalls: []string{http.MethodGet},
		},
		{
			name:            "different queue_at sends the reschedule",
			getStatus:       http.StatusOK,
			getBody:         testClusterMaintenanceBody,
			queueAt:         "2026-12-12T04:00:00Z",
			expectedCalls:   []string{http.MethodGet, http.MethodPut, http.MethodGet},
			expectedPutBody: `{"queueAt":"2026-12-12T04:00:00Z"}`,
		},
		{
			name:          "missing record is a hard error",
			getStatus:     http.StatusNotFound,
			getBody:       testNotFound,
			queueAt:       "2026-12-12T04:00:00Z",
			expectedCalls: []string{http.MethodGet},
			expectedError: "does not exist on cluster",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, fake := newTestClusterMaintenanceSchedule(t, tt.getStatus, tt.getBody)

			resp := runClusterMaintenanceScheduleCreate(t, r, tt.queueAt)

			assert.Equal(t, tt.expectedCalls, fake.calls())
			if tt.expectedError != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tt.expectedError)
				assert.True(t, resp.State.Raw.IsNull(), "nothing may be written to state")
				return
			}
			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			var got providerschema.ClusterMaintenanceSchedule
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			if tt.expectedPutBody != "" {
				require.Len(t, fake.putBodies, 1)
				assert.JSONEq(t, tt.expectedPutBody, fake.putBodies[0])
			}
			assert.Equal(t, tt.queueAt, got.QueueAt.ValueString(), "state must hold the planned queue_at string")
			assert.Equal(t, "queued", got.CurrentState.ValueString())
			assert.Equal(t, "8.0.3", got.VersionId.ValueString())
			assert.False(t, got.Window.IsNull())
			assert.True(t, got.Progress.IsNull())
		})
	}
}

func TestClusterMaintenanceScheduleRead(t *testing.T) {
	tests := []struct {
		name          string
		getStatus     int
		getBody       string
		expectRemoved bool
		expectError   bool
	}{
		{name: "record is refreshed", getStatus: http.StatusOK, getBody: testClusterMaintenanceBody},
		{name: "404 removes the resource", getStatus: http.StatusNotFound, getBody: testNotFound, expectRemoved: true},
		{name: "other errors keep the state", getStatus: http.StatusForbidden, getBody: `{"code":1002,"message":"forbidden","httpStatusCode":403}`, expectError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := storedClusterMaintenanceScheduleState(t)
			r, _ := newTestClusterMaintenanceSchedule(t, tt.getStatus, tt.getBody)
			resp := &resource.ReadResponse{State: state}

			r.Read(context.Background(), resource.ReadRequest{State: state}, resp)

			require.Equal(t, tt.expectError, resp.Diagnostics.HasError(), resp.Diagnostics)
			assert.Equal(t, tt.expectRemoved, resp.State.Raw.IsNull())
		})
	}
}

func TestClusterMaintenanceScheduleUpdate(t *testing.T) {
	tests := []struct {
		name            string
		getBody         string
		queueAt         string
		expectedState   string
		expectedPutBody string
		expectedCalls   []string
	}{
		{
			name:            "different queue_at sends the reschedule",
			getBody:         testClusterMaintenanceBody,
			queueAt:         "2026-12-12T04:00:00Z",
			expectedCalls:   []string{http.MethodGet, http.MethodPut, http.MethodGet},
			expectedPutBody: `{"queueAt":"2026-12-12T04:00:00Z"}`,
			expectedState:   "queued",
		},
		{
			// Capella rejects any reschedule of a completed maintenance.
			name:          "same instant in another offset skips the PUT",
			getBody:       strings.Replace(testClusterMaintenanceBody, `"currentState":"queued"`, `"currentState":"completed"`, 1),
			queueAt:       "2026-12-10T08:00:00+05:30",
			expectedCalls: []string{http.MethodGet},
			expectedState: "completed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			state := storedClusterMaintenanceScheduleState(t)
			r, fake := newTestClusterMaintenanceSchedule(t, http.StatusOK, tt.getBody)
			plan := tfsdk.Plan{Schema: ClusterMaintenanceScheduleSchema()}
			require.False(t, plan.Set(ctx, testClusterMaintenanceScheduleModel(tt.queueAt)).HasError())
			resp := &resource.UpdateResponse{State: state}

			r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, resp)

			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			assert.Equal(t, tt.expectedCalls, fake.calls())
			if tt.expectedPutBody != "" {
				require.Len(t, fake.putBodies, 1)
				assert.JSONEq(t, tt.expectedPutBody, fake.putBodies[0])
			}
			var got providerschema.ClusterMaintenanceSchedule
			require.False(t, resp.State.Get(ctx, &got).HasError())
			assert.Equal(t, tt.queueAt, got.QueueAt.ValueString(), "state must hold the planned queue_at string")
			assert.Equal(t, tt.expectedState, got.CurrentState.ValueString())
		})
	}
}

func TestClusterMaintenanceScheduleUpdateReadError(t *testing.T) {
	ctx := context.Background()
	state := storedClusterMaintenanceScheduleState(t)
	r, fake := newTestClusterMaintenanceSchedule(t, http.StatusNotFound, testNotFound)
	plan := tfsdk.Plan{Schema: ClusterMaintenanceScheduleSchema()}
	require.False(t, plan.Set(ctx, testClusterMaintenanceScheduleModel("2026-12-12T04:00:00Z")).HasError())
	resp := &resource.UpdateResponse{State: state}

	r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, resp)

	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error reading cluster maintenance", resp.Diagnostics.Errors()[0].Summary())
	assert.Equal(t, []string{http.MethodGet}, fake.calls())
	assert.True(t, resp.State.Raw.Equal(state.Raw), "a failed read must leave the state as it was")
}

// The spec's descriptions of these inputs are wrong for this resource, so they must not win. This
// only guards against the spec when OPENAPI_SPEC_URL is set, as `make test` does.
func TestClusterMaintenanceScheduleInputDescriptions(t *testing.T) {
	attributes := ClusterMaintenanceScheduleSchema().Attributes

	assert.Equal(t, providerschema.ClusterMaintenanceScheduleIdDescription, attributes["maintenance_id"].GetMarkdownDescription())
	assert.Equal(t, providerschema.ClusterMaintenanceScheduleQueueAtDescription, attributes["queue_at"].GetMarkdownDescription())
}

func TestClusterMaintenanceScheduleDeleteMakesNoCall(t *testing.T) {
	state := storedClusterMaintenanceScheduleState(t)
	r, fake := newTestClusterMaintenanceSchedule(t, http.StatusOK, testClusterMaintenanceBody)

	r.Delete(context.Background(), resource.DeleteRequest{State: state}, &resource.DeleteResponse{State: state})

	assert.Empty(t, fake.calls())
}

func TestClusterMaintenanceScheduleValidateNeedsEveryID(t *testing.T) {
	model := testClusterMaintenanceScheduleModel("2026-12-10T02:30:00Z")
	IDs, err := model.Validate()
	require.NoError(t, err)
	assert.Equal(t, testClusterMaintenanceID, IDs[providerschema.MaintenanceId])

	model.ClusterId = types.StringNull()
	_, err = model.Validate()
	assert.Error(t, err)
}

// The cluster maintenance record ID is matched exactly, so the path must not leak the separator.
func TestClusterMaintenanceURLEscapesID(t *testing.T) {
	IDs := map[providerschema.Attr]string{
		providerschema.OrganizationId: testOrgID, providerschema.ProjectId: testProjectID, providerschema.ClusterId: testClusterID,
	}
	assert.True(t, strings.HasSuffix(clusterMaintenanceURL("http://h", IDs, "a/b"), "/maintenances/a%2Fb"))
}
