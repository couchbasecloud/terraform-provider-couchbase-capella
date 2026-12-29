package resources

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

const testClusterUpgradeID = "11111111-2222-3333-4444-555555555555"

func testClusterUpgradeBody(state string) string {
	return testClusterUpgradeBodyWith(state, "8.0.3", "2026-12-13T02:30:00Z")
}

func testClusterUpgradeBodyWith(state, versionId, queueAt string) string {
	return `{"id":"` + testClusterUpgradeID + `","title":"Upgrade","description":"","priority":"critical","initiatedBy":"selfService",` +
		`"currentState":"` + state + `","versionId":"` + versionId + `","queueAt":"` + queueAt + `",` +
		`"window":{"startDate":"2026-12-06T00:00:00Z","endDate":"2026-12-20T00:00:00Z"}}`
}

// fakeClusterUpgradeServer answers each method from its own queue, repeating the last entry once
// the queue is drained. It checks that each method uses the cluster path the spec gives it: reads go
// through the maintenance record, writes through the self-service upgrade.
type fakeClusterUpgradeServer struct {
	mu        sync.Mutex
	responses map[string][]scriptedResponse
	methods   []string
	bodies    map[string][]string
}

func (f *fakeClusterUpgradeServer) handler(t *testing.T) http.HandlerFunc {
	clusterPath := "/v4/organizations/" + testOrgID + "/projects/" + testProjectID + "/clusters/" + testClusterID
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()

		switch r.Method {
		case http.MethodPost:
			assert.Equal(t, clusterPath+"/selfServiceUpgrades", r.URL.Path)
		case http.MethodGet:
			assert.Equal(t, clusterPath+"/maintenances/"+testClusterUpgradeID, r.URL.Path)
		default:
			assert.Equal(t, clusterPath+"/selfServiceUpgrades/"+testClusterUpgradeID, r.URL.Path)
		}
		f.methods = append(f.methods, r.Method)
		f.bodies[r.Method] = append(f.bodies[r.Method], string(body))

		queue := f.responses[r.Method]
		require.NotEmpty(t, queue, "unexpected %s", r.Method)
		next := queue[0]
		if len(queue) > 1 {
			f.responses[r.Method] = queue[1:]
		}
		w.WriteHeader(next.status)
		_, _ = w.Write([]byte(next.body))
	}
}

func (f *fakeClusterUpgradeServer) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.methods...)
}

func (f *fakeClusterUpgradeServer) bodiesOf(method string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.bodies[method]...)
}

func newTestClusterSelfServiceUpgrade(t *testing.T, responses map[string][]scriptedResponse) (*ClusterSelfServiceUpgrade, *fakeClusterUpgradeServer) {
	t.Helper()
	fake := &fakeClusterUpgradeServer{responses: responses, bodies: map[string][]string{}}
	return &ClusterSelfServiceUpgrade{Data: newTestProviderData(t, fake.handler(t))}, fake
}

// testClusterUpgradePlan is a create plan; queueAt "" leaves queue_at unknown, as when it is not configured.
func testClusterUpgradePlan(versionId, queueAt string) providerschema.ClusterSelfServiceUpgrade {
	model := providerschema.ClusterSelfServiceUpgrade{
		OrganizationId: types.StringValue(testOrgID),
		ProjectId:      types.StringValue(testProjectID),
		ClusterId:      types.StringValue(testClusterID),
		Id:             types.StringUnknown(),
		VersionId:      types.StringValue(versionId),
		QueueAt:        timetypes.NewRFC3339Unknown(),
		CurrentState:   types.StringUnknown(),
		CompletedAt:    timetypes.NewRFC3339Unknown(),
		Audit:          types.ObjectUnknown(providerschema.CouchbaseAuditData{}.AttributeTypes()),
	}
	if queueAt != "" {
		model.QueueAt = timetypes.NewRFC3339ValueMust(queueAt)
	}
	return model
}

// testClusterUpgradeState is a stored state, as Read, Update and Delete receive it.
func testClusterUpgradeState() providerschema.ClusterSelfServiceUpgrade {
	model := testClusterUpgradePlan("8.0.3", "2026-12-13T02:30:00Z")
	model.Id = types.StringValue(testClusterUpgradeID)
	model.CurrentState = types.StringValue("pending")
	model.CompletedAt = timetypes.NewRFC3339Null()
	model.Audit = types.ObjectNull(providerschema.CouchbaseAuditData{}.AttributeTypes())
	return model
}

func storedClusterUpgradeState(t *testing.T) tfsdk.State {
	t.Helper()
	return clusterUpgradeStateOf(t, testClusterUpgradeState())
}

// unobservedClusterUpgradeState is what a create leaves when it times out before the record appears.
func unobservedClusterUpgradeState(t *testing.T) tfsdk.State {
	t.Helper()
	model := testClusterUpgradeState()
	model.CurrentState = types.StringNull()
	return clusterUpgradeStateOf(t, model)
}

// importedClusterUpgradeState is what ImportState hands to Read: only id, holding the import string.
func importedClusterUpgradeState(t *testing.T) tfsdk.State {
	t.Helper()
	return clusterUpgradeStateOf(t, providerschema.ClusterSelfServiceUpgrade{
		Id: types.StringValue("id=" + testClusterUpgradeID + ",cluster_id=" + testClusterID +
			",project_id=" + testProjectID + ",organization_id=" + testOrgID),
		Audit: types.ObjectNull(providerschema.CouchbaseAuditData{}.AttributeTypes()),
	})
}

func clusterUpgradeStateOf(t *testing.T, model providerschema.ClusterSelfServiceUpgrade) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: ClusterSelfServiceUpgradeSchema()}
	require.False(t, state.Set(context.Background(), model).HasError())
	return state
}

func TestClusterSelfServiceUpgradeCreate(t *testing.T) {
	created := scriptedResponse{status: http.StatusCreated, body: `{"id":"` + testClusterUpgradeID + `"}`}

	tests := []struct {
		name          string
		queueAt       string
		gets          []scriptedResponse
		expectedPost  string
		expectedGets  int
		expectedError string
	}{
		{
			name:         "scheduled upgrade sends queueAt",
			queueAt:      "2026-12-13T02:30:00Z",
			gets:         []scriptedResponse{{http.StatusOK, testClusterUpgradeBody("pending")}},
			expectedPost: `{"versionId":"8.0.3","queueAt":"2026-12-13T02:30:00Z"}`,
			expectedGets: 1,
		},
		{
			name:         "immediate upgrade sends no queueAt",
			gets:         []scriptedResponse{{http.StatusOK, testClusterUpgradeBody("queued")}},
			expectedPost: `{"versionId":"8.0.3"}`,
			expectedGets: 1,
		},
		{
			name:         "404 until the maintenance record appears",
			queueAt:      "2026-12-13T02:30:00Z",
			gets:         []scriptedResponse{{http.StatusNotFound, testNotFound}, {http.StatusOK, testClusterUpgradeBody("pending")}},
			expectedPost: `{"versionId":"8.0.3","queueAt":"2026-12-13T02:30:00Z"}`,
			expectedGets: 2,
		},
		{
			name:          "404 until the timeout names the id",
			queueAt:       "2026-12-13T02:30:00Z",
			gets:          []scriptedResponse{{http.StatusNotFound, testNotFound}},
			expectedPost:  `{"versionId":"8.0.3","queueAt":"2026-12-13T02:30:00Z"}`,
			expectedError: testClusterUpgradeID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fastSelfServiceUpgradePolling(t)
			r, fake := newTestClusterSelfServiceUpgrade(t, map[string][]scriptedResponse{
				http.MethodPost: {created},
				http.MethodGet:  tt.gets,
			})
			s := ClusterSelfServiceUpgradeSchema()
			plan := tfsdk.Plan{Schema: s}
			require.False(t, plan.Set(context.Background(), testClusterUpgradePlan("8.0.3", tt.queueAt)).HasError())
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: s}}

			r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)

			require.Len(t, fake.bodiesOf(http.MethodPost), 1)
			assert.JSONEq(t, tt.expectedPost, fake.bodiesOf(http.MethodPost)[0])

			var got providerschema.ClusterSelfServiceUpgrade
			require.False(t, resp.State.Get(context.Background(), &got).HasError())
			assert.Equal(t, testClusterUpgradeID, got.Id.ValueString(), "the scheduled upgrade must stay tracked")

			if tt.expectedError != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tt.expectedError)
				return
			}
			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			assert.Len(t, fake.calls(), 1+tt.expectedGets)
			assert.Equal(t, "2026-12-13T02:30:00Z", got.QueueAt.ValueString())
			assert.Equal(t, "8.0.3", got.VersionId.ValueString())
			assert.False(t, got.CurrentState.IsNull())
		})
	}
}

func TestClusterSelfServiceUpgradeRead(t *testing.T) {
	tests := []struct {
		name          string
		state         func(*testing.T) tfsdk.State // defaults to storedClusterUpgradeState
		get           scriptedResponse
		expectRemoved bool
		expectWarning bool
		expectError   bool
		expectedState string
	}{
		{name: "record is refreshed", get: scriptedResponse{http.StatusOK, testClusterUpgradeBody("queued")}, expectedState: "queued"},
		{name: "404 removes the resource", get: scriptedResponse{http.StatusNotFound, testNotFound}, expectRemoved: true},
		{name: "403 keeps the state", get: scriptedResponse{http.StatusForbidden, `{"code":1002,"message":"forbidden","httpStatusCode":403}`}, expectError: true},
		{
			name:          "404 keeps an upgrade whose record was never seen",
			state:         unobservedClusterUpgradeState,
			get:           scriptedResponse{http.StatusNotFound, testNotFound},
			expectWarning: true,
		},
		{
			name:          "a record that appears late is refreshed",
			state:         unobservedClusterUpgradeState,
			get:           scriptedResponse{http.StatusOK, testClusterUpgradeBody("pending")},
			expectedState: "pending",
		},
		{
			name:          "import reads version_id",
			state:         importedClusterUpgradeState,
			get:           scriptedResponse{http.StatusOK, testClusterUpgradeBody("completed")},
			expectedState: "completed",
		},
		{
			name:        "import without a reported version is refused",
			state:       importedClusterUpgradeState,
			get:         scriptedResponse{http.StatusOK, strings.Replace(testClusterUpgradeBody("completed"), `"versionId":"8.0.3",`, "", 1)},
			expectError: true,
		},
		{
			name:          "import of an unknown id finds nothing",
			state:         importedClusterUpgradeState,
			get:           scriptedResponse{http.StatusNotFound, testNotFound},
			expectRemoved: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, _ := newTestClusterSelfServiceUpgrade(t, map[string][]scriptedResponse{http.MethodGet: {tt.get}})
			if tt.state == nil {
				tt.state = storedClusterUpgradeState
			}
			state := tt.state(t)
			resp := &resource.ReadResponse{State: state}

			r.Read(context.Background(), resource.ReadRequest{State: state}, resp)

			require.Equal(t, tt.expectError, resp.Diagnostics.HasError(), resp.Diagnostics)
			assert.Equal(t, tt.expectWarning, resp.Diagnostics.WarningsCount() > 0, resp.Diagnostics)
			assert.Equal(t, tt.expectRemoved, resp.State.Raw.IsNull())
			if tt.expectedState != "" {
				var got providerschema.ClusterSelfServiceUpgrade
				require.False(t, resp.State.Get(context.Background(), &got).HasError())
				assert.Equal(t, tt.expectedState, got.CurrentState.ValueString())
				assert.Equal(t, "8.0.3", got.VersionId.ValueString())
			}
		})
	}
}

func TestClusterSelfServiceUpgradeUpdateSendsOnlyChangedFields(t *testing.T) {
	tests := []struct {
		name         string
		plan         providerschema.ClusterSelfServiceUpgrade
		readBack     string
		expectedPut  string
		expectNoPut  bool
		expectedCall []string
	}{
		{
			name:         "version only",
			plan:         testClusterUpgradePlan("8.0.4", "2026-12-13T02:30:00Z"),
			readBack:     testClusterUpgradeBodyWith("pending", "8.0.4", "2026-12-13T02:30:00Z"),
			expectedPut:  `{"versionId":"8.0.4"}`,
			expectedCall: []string{http.MethodPut, http.MethodGet},
		},
		{
			name:         "queue_at only",
			plan:         testClusterUpgradePlan("8.0.3", "2026-12-14T02:30:00Z"),
			readBack:     testClusterUpgradeBodyWith("pending", "8.0.3", "2026-12-14T02:30:00Z"),
			expectedPut:  `{"queueAt":"2026-12-14T02:30:00Z"}`,
			expectedCall: []string{http.MethodPut, http.MethodGet},
		},
		{
			name:         "same queue_at instant in another format sends nothing",
			plan:         testClusterUpgradePlan("8.0.3", "2026-12-13T02:30:00+00:00"),
			readBack:     testClusterUpgradeBody("pending"),
			expectNoPut:  true,
			expectedCall: []string{http.MethodGet},
		},
		{
			// Capella refuses to update a finished upgrade.
			name:         "same queue_at instant in another offset sends nothing for a finished upgrade",
			plan:         testClusterUpgradePlan("8.0.3", "2026-12-13T08:00:00+05:30"),
			readBack:     testClusterUpgradeBody("completed"),
			expectNoPut:  true,
			expectedCall: []string{http.MethodGet},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			r, fake := newTestClusterSelfServiceUpgrade(t, map[string][]scriptedResponse{
				http.MethodPut: {{http.StatusNoContent, ""}},
				http.MethodGet: {{http.StatusOK, tt.readBack}},
			})
			state := storedClusterUpgradeState(t)
			plan := tfsdk.Plan{Schema: ClusterSelfServiceUpgradeSchema()}
			tt.plan.Id = types.StringValue(testClusterUpgradeID)
			require.False(t, plan.Set(ctx, tt.plan).HasError())
			resp := &resource.UpdateResponse{State: state}

			r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, resp)

			require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
			assert.Equal(t, tt.expectedCall, fake.calls())
			var got providerschema.ClusterSelfServiceUpgrade
			require.False(t, resp.State.Get(ctx, &got).HasError())
			assert.Equal(t, tt.plan.VersionId, got.VersionId)
			assert.Equal(t, tt.plan.QueueAt.ValueString(), got.QueueAt.ValueString())
			if tt.expectNoPut {
				assert.Empty(t, fake.bodiesOf(http.MethodPut))
				return
			}
			require.Len(t, fake.bodiesOf(http.MethodPut), 1)
			assert.JSONEq(t, tt.expectedPut, fake.bodiesOf(http.MethodPut)[0])
		})
	}
}

func TestClusterSelfServiceUpgradeQueueAtReplace(t *testing.T) {
	ctx := context.Background()
	s := ClusterSelfServiceUpgradeSchema()
	attribute, ok := s.Attributes["queue_at"].(*schema.StringAttribute)
	require.True(t, ok)

	const stored, sameInstant, moved = "2026-12-13T02:30:00Z", "2026-12-13T08:00:00+05:30", "2026-12-14T02:30:00Z"
	tests := []struct {
		name         string
		currentState string
		configured   string
		wantReplace  bool
	}{
		{name: "pending moves in place", currentState: "pending", configured: moved},
		{name: "queued moves in place", currentState: "queued", configured: moved},
		{name: "completed is replaced when moved", currentState: "completed", configured: moved, wantReplace: true},
		{name: "failed is replaced when moved", currentState: "failed", configured: moved, wantReplace: true},
		{name: "cancelled is replaced when moved", currentState: "cancelled", configured: moved, wantReplace: true},
		{name: "completed keeps the same instant", currentState: "completed", configured: sameInstant},
		{name: "failed keeps the same instant", currentState: "failed", configured: sameInstant},
		{name: "cancelled keeps the same instant", currentState: "cancelled", configured: sameInstant},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			prior := testClusterUpgradeState()
			prior.QueueAt = timetypes.NewRFC3339ValueMust(stored)
			prior.CurrentState = types.StringValue(tt.currentState)
			state := clusterUpgradeStateOf(t, prior)
			planned := prior
			planned.QueueAt = timetypes.NewRFC3339ValueMust(tt.configured)
			plan := tfsdk.Plan{Schema: s}
			require.False(t, plan.Set(ctx, planned).HasError())

			req := planmodifier.StringRequest{
				Path:        path.Root("queue_at"),
				State:       state,
				StateValue:  types.StringValue(stored),
				Plan:        plan,
				PlanValue:   types.StringValue(tt.configured),
				ConfigValue: types.StringValue(tt.configured),
			}
			var gotReplace bool
			for _, modifier := range attribute.PlanModifiers {
				resp := planmodifier.StringResponse{PlanValue: req.PlanValue}
				modifier.PlanModifyString(ctx, req, &resp)
				require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
				req.PlanValue = resp.PlanValue
				gotReplace = gotReplace || resp.RequiresReplace
			}

			assert.Equal(t, tt.wantReplace, gotReplace)
			assert.Equal(t, tt.configured, req.PlanValue.ValueString())
		})
	}
}

// The spec describes a maintenance record, not the upgrade to request, so its text must not win. This
// only guards against the spec when OPENAPI_SPEC_URL is set to one that has the Maintenance schema.
func TestClusterSelfServiceUpgradeDescriptions(t *testing.T) {
	attributes := ClusterSelfServiceUpgradeSchema().Attributes

	assert.Equal(t, providerschema.ClusterSelfServiceUpgradeIdDescription, attributes["id"].GetMarkdownDescription())
	assert.Equal(t, providerschema.ClusterSelfServiceUpgradeVersionIdDescription, attributes["version_id"].GetMarkdownDescription())
	assert.Equal(t, providerschema.ClusterSelfServiceUpgradeQueueAtDescription, attributes["queue_at"].GetMarkdownDescription())
}

func TestClusterSelfServiceUpgradeDelete(t *testing.T) {
	tests := []struct {
		name          string
		unobserved    bool
		gets          []scriptedResponse
		deletes       []scriptedResponse
		expectedCalls []string
		expectedError string
	}{
		{
			name:          "pending upgrade is cancelled",
			gets:          []scriptedResponse{{http.StatusOK, testClusterUpgradeBody("pending")}},
			deletes:       []scriptedResponse{{http.StatusNoContent, ""}},
			expectedCalls: []string{http.MethodGet, http.MethodDelete},
		},
		{
			name:          "finished upgrade is only forgotten",
			gets:          []scriptedResponse{{http.StatusOK, testClusterUpgradeBody("completed")}},
			expectedCalls: []string{http.MethodGet},
		},
		{
			name:          "gone upgrade is only forgotten",
			gets:          []scriptedResponse{{http.StatusNotFound, testNotFound}},
			expectedCalls: []string{http.MethodGet},
		},
		{
			name:          "404 on cancel while still active is an error",
			gets:          []scriptedResponse{{http.StatusOK, testClusterUpgradeBody("queued")}},
			deletes:       []scriptedResponse{{http.StatusNotFound, testNotFound}},
			expectedCalls: []string{http.MethodGet, http.MethodDelete, http.MethodGet},
			expectedError: "still active",
		},
		{
			name:          "never seen upgrade is cancelled despite the 404",
			unobserved:    true,
			gets:          []scriptedResponse{{http.StatusNotFound, testNotFound}},
			deletes:       []scriptedResponse{{http.StatusNoContent, ""}},
			expectedCalls: []string{http.MethodGet, http.MethodDelete},
		},
		{
			name:          "never seen upgrade stays in state when the cancel is not confirmed",
			unobserved:    true,
			gets:          []scriptedResponse{{http.StatusNotFound, testNotFound}},
			deletes:       []scriptedResponse{{http.StatusNotFound, testNotFound}},
			expectedCalls: []string{http.MethodGet, http.MethodDelete, http.MethodGet},
			expectedError: "could not be confirmed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, fake := newTestClusterSelfServiceUpgrade(t, map[string][]scriptedResponse{
				http.MethodGet:    tt.gets,
				http.MethodDelete: tt.deletes,
			})
			state := storedClusterUpgradeState(t)
			if tt.unobserved {
				state = unobservedClusterUpgradeState(t)
			}
			resp := &resource.DeleteResponse{State: state}

			r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)

			assert.Equal(t, tt.expectedCalls, fake.calls())
			require.Equal(t, tt.expectedError != "", resp.Diagnostics.HasError(), resp.Diagnostics)
			if tt.expectedError != "" {
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tt.expectedError)
			}
		})
	}
}
