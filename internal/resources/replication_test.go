package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

const (
	testReplicationID        = "cmVwbC0x"
	testReverseReplicationID = "cmV2LTE="
	testReplicationsPath     = "/v4/organizations/org-1/projects/proj-1/clusters/cluster-1/replications"
	testReplicationPath      = testReplicationsPath + "/" + testReplicationID

	// testClusterNotHealthyMessage is the API message for a 422 while a cluster is not healthy.
	testClusterNotHealthyMessage = "Cluster cluster-1 must be in a healthy state to create or manage replications. " +
		"Currently it is in peering state. Please wait for the cluster to become healthy before attempting replication operations."
)

// testReplicationGetBody is a GET response as the API sends it. The mappings come back in a
// different order from the plan, the all-false documentExcludeOptions are dropped and
// skipRestream is missing, as the real API does.
const testReplicationGetBody = `{
	"id": "cmVwbC0x",
	"status": "running",
	"changesLeft": 0,
	"source": {
		"project": {"id": "proj-1", "name": "project"},
		"cluster": {"id": "cluster-1", "name": "source"},
		"bucket": {"id": "c291cmNl", "name": "source", "conflictResolutionType": "seqno"}
	},
	"target": {
		"project": {"id": "proj-1", "name": "project"},
		"cluster": {"id": "cluster-2", "name": "target"},
		"bucket": {"id": "dGFyZ2V0", "name": "target", "conflictResolutionType": "seqno"},
		"type": "capella"
	},
	"mappings": [
		{"sourceScope": "inventory", "targetScope": "stock"},
		{"sourceScope": "sales", "targetScope": "sales", "collections": [{"sourceCollection": "orders", "targetCollection": "orders"}]}
	],
	"direction": "twoWay",
	"priority": "medium",
	"networkUsageLimit": 0,
	"filter": {"expressions": {"regEx": "^a"}},
	"mobileSyncMode": "off",
	"audit": {"createdBy": "user-1", "createdAt": "2026-10-01T00:00:00Z"}
}`

// replicationBackend is an in-memory stand-in for the v4 replication endpoints. Create and GET
// replies come from scripted lists of status codes; the last one repeats.
type replicationBackend struct {
	t                  *testing.T
	mu                 sync.Mutex
	createStatuses     []int
	createErrorMessage string
	jobState           string
	jobLastError       string
	getStatuses        []int
	getErrorMessage    string
	getBody            string
	updateStatus       int
	deleteStatus       int
	createBody         string
	updateBody         string
	calls              map[string]int
}

func newReplicationBackend(t *testing.T) *replicationBackend {
	return &replicationBackend{
		t:              t,
		createStatuses: []int{http.StatusAccepted},
		jobState:       "complete",
		getStatuses:    []int{http.StatusOK},
		getBody:        testReplicationGetBody,
		updateStatus:   http.StatusNoContent,
		deleteStatus:   http.StatusNoContent,
		calls:          map[string]int{},
	}
}

func (b *replicationBackend) handler(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()

	key := r.Method + " " + r.URL.Path
	b.calls[key]++
	body, err := io.ReadAll(r.Body)
	require.NoError(b.t, err)

	switch key {
	case http.MethodPost + " " + testReplicationsPath:
		b.createBody = string(body)
		status := b.createStatuses[min(b.calls[key]-1, len(b.createStatuses)-1)]
		if status != http.StatusAccepted {
			writeReplicationError(w, status, b.createErrorMessage)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"jobId": "job-1"}`))

	case http.MethodGet + " " + testReplicationsPath + "/jobs/job-1":
		_, _ = fmt.Fprintf(w, `{"jobId": "job-1", "state": %q, "lastError": %q, "replicationId": %q, "reverseReplicationId": %q}`,
			b.jobState, b.jobLastError, testReplicationID, testReverseReplicationID)

	case http.MethodGet + " " + testReplicationPath:
		status := b.getStatuses[min(b.calls[key]-1, len(b.getStatuses)-1)]
		if status != http.StatusOK {
			writeReplicationError(w, status, b.getErrorMessage)
			return
		}
		_, _ = w.Write([]byte(b.getBody))

	case http.MethodPut + " " + testReplicationPath:
		b.updateBody = string(body)
		if b.updateStatus != http.StatusNoContent {
			writeReplicationError(w, b.updateStatus, "")
			return
		}
		w.WriteHeader(http.StatusNoContent)

	case http.MethodDelete + " " + testReplicationPath:
		if b.deleteStatus != http.StatusNoContent {
			writeReplicationError(w, b.deleteStatus, "")
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		b.t.Errorf("unexpected request: %s", key)
		w.WriteHeader(http.StatusTeapot)
	}
}

func (b *replicationBackend) callCount(method, urlPath string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls[method+" "+urlPath]
}

// writeReplicationError writes an API error body. An empty message uses the status text.
func writeReplicationError(w http.ResponseWriter, status int, message string) {
	if message == "" {
		message = http.StatusText(status)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 2, "httpStatusCode": status, "message": message})
}

// fastReplicationCreateRetry shrinks the create retry timing for the duration of a test.
func fastReplicationCreateRetry(t *testing.T, timeout time.Duration) {
	t.Helper()
	origInterval, origTimeout := replicationCreateRetryInterval, replicationCreateRetryTimeout
	replicationCreateRetryInterval = time.Millisecond
	replicationCreateRetryTimeout = timeout
	t.Cleanup(func() {
		replicationCreateRetryInterval = origInterval
		replicationCreateRetryTimeout = origTimeout
	})
}

// fastReplicationDeletePolling shrinks the package-level poll timing for the duration of a test
// so waitForReplicationDeletion's poll loop resolves in milliseconds.
func fastReplicationDeletePolling(t *testing.T, timeout time.Duration) {
	t.Helper()
	origInterval, origTimeout := replicationDeletePollInterval, replicationDeleteTimeout
	replicationDeletePollInterval = time.Millisecond
	replicationDeleteTimeout = timeout
	t.Cleanup(func() {
		replicationDeletePollInterval = origInterval
		replicationDeleteTimeout = origTimeout
	})
}

func testMappingsSet(t *testing.T) types.Set {
	t.Helper()
	collectionType := types.ObjectType{AttrTypes: providerschema.ReplicationCollectionMapping{}.AttributeTypes()}
	scopeType := types.ObjectType{AttrTypes: providerschema.ReplicationScopeMapping{}.AttributeTypes()}

	orders := types.SetValueMust(collectionType, []attr.Value{types.ObjectValueMust(collectionType.AttrTypes, map[string]attr.Value{
		"source_collection": types.StringValue("orders"),
		"target_collection": types.StringValue("orders"),
	})})

	return types.SetValueMust(scopeType, []attr.Value{
		types.ObjectValueMust(scopeType.AttrTypes, map[string]attr.Value{
			"source_scope": types.StringValue("sales"),
			"target_scope": types.StringValue("sales"),
			"collections":  orders,
		}),
		types.ObjectValueMust(scopeType.AttrTypes, map[string]attr.Value{
			"source_scope": types.StringValue("inventory"),
			"target_scope": types.StringValue("stock"),
			"collections":  types.SetNull(collectionType),
		}),
	})
}

// testReplicationPlanModel is the plan Terraform sends to Create: config values with defaults
// applied, and unknown computed values.
func testReplicationPlanModel(t *testing.T) providerschema.Replication {
	t.Helper()
	return providerschema.Replication{
		Id:             types.StringUnknown(),
		OrganizationId: types.StringValue(testOrgID),
		ProjectId:      types.StringValue(testProjectID),
		ClusterId:      types.StringValue(testClusterID),
		SourceBucket:   types.StringValue("c291cmNl"),
		Target: &providerschema.ReplicationTarget{
			Cluster: types.StringValue("cluster-2"),
			Bucket:  types.StringValue("dGFyZ2V0"),
			Type:    types.StringValue(providerschema.ReplicationTargetTypeCapella),
		},
		Direction:         types.StringValue("twoWay"),
		Priority:          types.StringValue("medium"),
		NetworkUsageLimit: types.Int64Value(0),
		MobileSyncMode:    types.StringValue(providerschema.ReplicationMobileSyncModeOff),
		Mappings:          testMappingsSet(t),
		Filter: &providerschema.ReplicationFilter{
			DocumentExcludeOptions: &providerschema.ReplicationDocumentExcludeOptions{
				Deletion: types.BoolValue(false), Expiration: types.BoolValue(false),
				TTL: types.BoolValue(false), Binary: types.BoolValue(false),
			},
			Expressions: &providerschema.ReplicationFilterExpressions{
				RegEx:              types.StringValue("^a"),
				SkipRestream:       types.BoolValue(true),
				ApplyToDeletions:   types.BoolValue(false),
				ApplyToExpirations: types.BoolValue(false),
			},
		},
		ReverseReplicationId: types.StringUnknown(),
		Status:               types.StringUnknown(),
		ChangesLeft:          types.Int64Unknown(),
		Error:                types.StringUnknown(),
		SourceDetails:        types.ObjectUnknown(providerschema.ReplicationSourceDetailsAttributeTypes()),
		TargetDetails:        types.ObjectUnknown(providerschema.ReplicationTargetDetailsAttributeTypes()),
		Audit:                types.ObjectUnknown(providerschema.ReplicationAudit{}.AttributeTypes()),
	}
}

// testReplicationStateModel is the state that Create writes for testReplicationPlanModel.
func testReplicationStateModel(t *testing.T) providerschema.Replication {
	t.Helper()
	state := initialReplicationState(testReplicationPlanModel(t))
	state.Id = types.StringValue(testReplicationID)
	state.ReverseReplicationId = types.StringValue(testReverseReplicationID)
	return state
}

// TestInitialReplicationStateMemoryThrottler checks that Create can save its first state when the memory
// throttler values are not configured. They are unknown in the plan, and a state can't have unknown values.
func TestInitialReplicationStateMemoryThrottler(t *testing.T) {
	tests := []struct {
		name           string
		throttle, want types.Int64
	}{
		{name: "an unknown value becomes null", throttle: types.Int64Unknown(), want: types.Int64Null()},
		{name: "a configured value is kept", throttle: types.Int64Value(5000), want: types.Int64Value(5000)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := testReplicationPlanModel(t)
			plan.DcpFlowControlThrottle = tt.throttle
			plan.ComponentEventsChanLength = tt.throttle

			state := initialReplicationState(plan)

			assert.Equal(t, tt.want, state.DcpFlowControlThrottle)
			assert.Equal(t, tt.want, state.ComponentEventsChanLength)
		})
	}
}

func emptyReplicationState(ctx context.Context) tfsdk.State {
	s := ReplicationSchema()
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
}

func replicationStateFrom(t *testing.T, ctx context.Context, model providerschema.Replication) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: ReplicationSchema()}
	assertNoDiags(t, state.Set(ctx, model))
	return state
}

func TestReplicationCreate(t *testing.T) {
	ctx := context.Background()
	fastReplicationJobPolling(t, 5*time.Second)

	t.Run("creates in async mode and keeps the config shape in state", func(t *testing.T) {
		backend := newReplicationBackend(t)
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		planModel := testReplicationPlanModel(t)
		plan := tfsdk.Plan{Schema: ReplicationSchema()}
		assertNoDiags(t, plan.Set(ctx, planModel))

		resp := resource.CreateResponse{State: emptyReplicationState(ctx)}
		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
		assertNoDiags(t, resp.Diagnostics)

		var got providerschema.Replication
		assertNoDiags(t, resp.State.Get(ctx, &got))

		assert.Equal(t, testReplicationID, got.Id.ValueString())
		assert.Equal(t, testReverseReplicationID, got.ReverseReplicationId.ValueString(),
			"the reverse replication ID comes only from the job")
		assert.Equal(t, "running", got.Status.ValueString())
		assert.True(t, got.Mappings.Equal(planModel.Mappings), "mappings in a different order must give the same set")
		assert.Equal(t, planModel.Filter, got.Filter,
			"skip_restream and the all-false exclude options must be kept from the plan")
		assert.Equal(t, planModel.Target, got.Target)

		var createBody map[string]any
		require.NoError(t, json.Unmarshal([]byte(backend.createBody), &createBody))
		assert.Equal(t, "async", createBody["mode"])
	})

	t.Run("a failed refresh after create is a warning and keeps both IDs", func(t *testing.T) {
		backend := newReplicationBackend(t)
		backend.getStatuses = []int{http.StatusUnprocessableEntity}
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		plan := tfsdk.Plan{Schema: ReplicationSchema()}
		assertNoDiags(t, plan.Set(ctx, testReplicationPlanModel(t)))

		resp := resource.CreateResponse{State: emptyReplicationState(ctx)}
		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.False(t, resp.Diagnostics.HasError(), "unexpected error: %v", resp.Diagnostics.Errors())
		require.Equal(t, 1, resp.Diagnostics.WarningsCount())

		var got providerschema.Replication
		assertNoDiags(t, resp.State.Get(ctx, &got))
		assert.Equal(t, testReplicationID, got.Id.ValueString())
		assert.Equal(t, testReverseReplicationID, got.ReverseReplicationId.ValueString())
		assert.True(t, got.Status.IsNull())
	})

	t.Run("a failed refresh after create saves unknown pause values as null and keeps configured ones", func(t *testing.T) {
		for name, tt := range map[string]struct {
			threshold, duration         types.Int64
			wantThreshold, wantDuration types.Int64
		}{
			"not configured": {types.Int64Unknown(), types.Int64Unknown(), types.Int64Null(), types.Int64Null()},
			"configured":     {types.Int64Value(1000), types.Int64Value(60), types.Int64Value(1000), types.Int64Value(60)},
		} {
			t.Run(name, func(t *testing.T) {
				backend := newReplicationBackend(t)
				backend.getStatuses = []int{http.StatusUnprocessableEntity}
				r := &Replication{Data: newTestProviderData(t, backend.handler)}

				planModel := testReplicationPlanModel(t)
				planModel.ConflictLogging = testConflictLoggingWithPause(tt.threshold, tt.duration)
				plan := tfsdk.Plan{Schema: ReplicationSchema()}
				assertNoDiags(t, plan.Set(ctx, planModel))

				resp := resource.CreateResponse{State: emptyReplicationState(ctx)}
				r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

				require.False(t, resp.Diagnostics.HasError(), "unexpected error: %v", resp.Diagnostics.Errors())
				require.Equal(t, 1, resp.Diagnostics.WarningsCount())
				assert.True(t, resp.State.Raw.IsFullyKnown(), "Terraform cannot save a state with unknown values")

				var got providerschema.Replication
				assertNoDiags(t, resp.State.Get(ctx, &got))
				require.NotNil(t, got.ConflictLogging)
				assert.Equal(t, tt.wantThreshold, got.ConflictLogging.PauseThreshold)
				assert.Equal(t, tt.wantDuration, got.ConflictLogging.MonitorDurationInSeconds)
				assert.True(t, planModel.ConflictLogging.PauseThreshold.Equal(tt.threshold), "the plan is not changed")
			})
		}
	})

	t.Run("a failed job is an error and saves no state", func(t *testing.T) {
		backend := newReplicationBackend(t)
		backend.jobState = "failed"
		backend.jobLastError = "job-fatal:source bucket not found"
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		plan := tfsdk.Plan{Schema: ReplicationSchema()}
		assertNoDiags(t, plan.Set(ctx, testReplicationPlanModel(t)))

		resp := resource.CreateResponse{State: emptyReplicationState(ctx)}
		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "terraform import")
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("a rejected create call is an error and does not poll the job", func(t *testing.T) {
		backend := newReplicationBackend(t)
		backend.createStatuses = []int{http.StatusConflict}
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		plan := tfsdk.Plan{Schema: ReplicationSchema()}
		assertNoDiags(t, plan.Set(ctx, testReplicationPlanModel(t)))

		resp := resource.CreateResponse{State: emptyReplicationState(ctx)}
		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "terraform import",
			"a 409 must tell the user to import the existing replication")
		assert.Equal(t, 1, backend.callCount(http.MethodPost, testReplicationsPath), "a 409 must not be retried")
		assert.Equal(t, 0, backend.callCount(http.MethodGet, testReplicationsPath+"/jobs/job-1"))
	})

	t.Run("a create rejected because a cluster is not healthy is retried until it is accepted", func(t *testing.T) {
		fastReplicationCreateRetry(t, 5*time.Second)
		backend := newReplicationBackend(t)
		backend.createStatuses = []int{http.StatusUnprocessableEntity, http.StatusUnprocessableEntity, http.StatusAccepted}
		backend.createErrorMessage = testClusterNotHealthyMessage
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		plan := tfsdk.Plan{Schema: ReplicationSchema()}
		assertNoDiags(t, plan.Set(ctx, testReplicationPlanModel(t)))

		resp := resource.CreateResponse{State: emptyReplicationState(ctx)}
		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
		assertNoDiags(t, resp.Diagnostics)

		var got providerschema.Replication
		assertNoDiags(t, resp.State.Get(ctx, &got))
		assert.Equal(t, testReplicationID, got.Id.ValueString())
		assert.Equal(t, 3, backend.callCount(http.MethodPost, testReplicationsPath))
	})

	t.Run("a create rejected because a cluster is not healthy fails after the retry timeout", func(t *testing.T) {
		fastReplicationCreateRetry(t, 20*time.Millisecond)
		backend := newReplicationBackend(t)
		backend.createStatuses = []int{http.StatusUnprocessableEntity}
		backend.createErrorMessage = testClusterNotHealthyMessage
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		plan := tfsdk.Plan{Schema: ReplicationSchema()}
		assertNoDiags(t, plan.Set(ctx, testReplicationPlanModel(t)))

		resp := resource.CreateResponse{State: emptyReplicationState(ctx)}
		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "must be in a healthy state")
		assert.Greater(t, backend.callCount(http.MethodPost, testReplicationsPath), 1)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("any other 422 on create is an error and is not retried", func(t *testing.T) {
		fastReplicationCreateRetry(t, 5*time.Second)
		backend := newReplicationBackend(t)
		backend.createStatuses = []int{http.StatusUnprocessableEntity}
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		plan := tfsdk.Plan{Schema: ReplicationSchema()}
		assertNoDiags(t, plan.Set(ctx, testReplicationPlanModel(t)))

		resp := resource.CreateResponse{State: emptyReplicationState(ctx)}
		r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)

		require.True(t, resp.Diagnostics.HasError())
		assert.NotContains(t, resp.Diagnostics.Errors()[0].Detail(), "terraform import")
		assert.Equal(t, 1, backend.callCount(http.MethodPost, testReplicationsPath))
	})
}

// TestReplicationSchemaKeepsUnchangedComputedObjects checks that an update plan keeps the values
// that an update cannot change, and leaves the others unknown.
func TestReplicationSchemaKeepsUnchangedComputedObjects(t *testing.T) {
	replicationSchema := ReplicationSchema()

	for _, name := range []string{"source_details", "target_details", "audit"} {
		attribute, ok := replicationSchema.Attributes[name].(*schema.SingleNestedAttribute)
		require.True(t, ok, "%s is %T, want *schema.SingleNestedAttribute", name, replicationSchema.Attributes[name])
		require.Len(t, attribute.PlanModifiers, 1, "%s must keep its state value in an update plan", name)
		assert.Equal(t, objectplanmodifier.UseStateForUnknown().Description(t.Context()),
			attribute.PlanModifiers[0].Description(t.Context()))
	}

	for _, name := range []string{"status", "changes_left", "error"} {
		attribute := replicationSchema.Attributes[name]
		switch a := attribute.(type) {
		case *schema.StringAttribute:
			assert.Empty(t, a.PlanModifiers, "%s can change in an update, so it must stay unknown", name)
		case *schema.Int64Attribute:
			assert.Empty(t, a.PlanModifiers, "%s can change in an update, so it must stay unknown", name)
		default:
			t.Fatalf("%s is %T", name, attribute)
		}
	}
}

// TestReplicationSchemaKeepsUnconfiguredPauseValues checks that a pause value that is not configured
// keeps its state value, because the API keeps the stored value when a request leaves it out.
func TestReplicationSchemaKeepsUnconfiguredPauseValues(t *testing.T) {
	conflictLogging, ok := ReplicationSchema().Attributes["conflict_logging"].(*schema.SingleNestedAttribute)
	require.True(t, ok)

	for _, name := range []string{"pause_threshold", "monitor_duration_in_seconds"} {
		attribute, ok := conflictLogging.Attributes[name].(*schema.Int64Attribute)
		require.True(t, ok, "%s is %T, want *schema.Int64Attribute", name, conflictLogging.Attributes[name])
		assert.True(t, attribute.Optional && attribute.Computed, "%s must be optional and computed", name)
		require.Len(t, attribute.PlanModifiers, 1)
		assert.Equal(t, int64planmodifier.UseStateForUnknown().Description(t.Context()),
			attribute.PlanModifiers[0].Description(t.Context()))
	}
}

// TestReplicationUpdateWithNullPauseValues covers a replication whose pause values are null in state, for
// example because the API did not have them yet. When only priority changes, the plan leaves them unknown,
// as the API can return values after the update, and the request does not send conflict logging again.
func TestReplicationUpdateWithNullPauseValues(t *testing.T) {
	ctx := context.Background()

	stateModel := testReplicationRequestModel(t)
	stateModel.OrganizationId = types.StringValue(testOrgID)
	stateModel.ProjectId = types.StringValue(testProjectID)
	stateModel.ClusterId = types.StringValue(testClusterID)
	stateModel.Id = types.StringValue(testReplicationID)
	stateModel.SourceDetails = types.ObjectNull(providerschema.ReplicationSourceDetailsAttributeTypes())
	stateModel.TargetDetails = types.ObjectNull(providerschema.ReplicationTargetDetailsAttributeTypes())
	stateModel.Audit = types.ObjectNull(providerschema.ReplicationAudit{}.AttributeTypes())
	stateModel.ConflictLogging = testConflictLoggingWithPause(types.Int64Null(), types.Int64Null())
	state := replicationStateFrom(t, ctx, stateModel)

	for _, name := range []string{"pause_threshold", "monitor_duration_in_seconds"} {
		planned := planUnconfiguredPauseValue(t, ctx, state, name, types.Int64Null())
		assert.True(t, planned.IsUnknown(), "%s: got %s, want unknown: the API may return a value", name, planned)
	}

	plan := stateModel
	plan.Priority = types.StringValue("low")
	plan.ConflictLogging = testConflictLoggingWithPause(types.Int64Unknown(), types.Int64Unknown())

	got, err := updateReplicationRequest(ctx, plan, stateModel)
	require.NoError(t, err)
	body, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{"priority": "low", "networkUsageLimit": 0}`, string(body))
}

// planUnconfiguredPauseValue runs the plan modifiers of a pause value that is not configured, as the framework
// does in an update plan, and returns the planned value.
func planUnconfiguredPauseValue(t *testing.T, ctx context.Context, state tfsdk.State, name string, stateValue types.Int64) types.Int64 {
	t.Helper()
	conflictLogging, ok := ReplicationSchema().Attributes["conflict_logging"].(*schema.SingleNestedAttribute)
	require.True(t, ok)
	attribute, ok := conflictLogging.Attributes[name].(*schema.Int64Attribute)
	require.True(t, ok)

	req := planmodifier.Int64Request{
		Path:        path.Root("conflict_logging").AtName(name),
		State:       state,
		StateValue:  stateValue,
		ConfigValue: types.Int64Null(),
		PlanValue:   types.Int64Unknown(),
	}
	resp := planmodifier.Int64Response{PlanValue: req.PlanValue}
	for _, modifier := range attribute.PlanModifiers {
		modifier.PlanModifyInt64(ctx, req, &resp)
		req.PlanValue = resp.PlanValue
	}
	assertNoDiags(t, resp.Diagnostics)
	return resp.PlanValue
}

// TestReplicationUpdateConflictLoggingRemovedAndAddedBack removes conflict_logging and adds it back without
// pause values. The API resets the values when the block is removed, and earlier versions of it kept them. The
// plan has to leave them unknown, so that the state takes whichever values the API returns.
func TestReplicationUpdateConflictLoggingRemovedAndAddedBack(t *testing.T) {
	ctx := context.Background()

	update := func(t *testing.T, getBody string, stateModel, planModel providerschema.Replication) (string, providerschema.Replication) {
		t.Helper()
		backend := newReplicationBackend(t)
		backend.getBody = getBody
		r := &Replication{Data: newTestProviderData(t, backend.handler)}
		state := replicationStateFrom(t, ctx, stateModel)
		plan := tfsdk.Plan{Schema: ReplicationSchema()}
		assertNoDiags(t, plan.Set(ctx, planModel))

		resp := resource.UpdateResponse{State: state}
		r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)
		assertNoDiags(t, resp.Diagnostics)

		var got providerschema.Replication
		assertNoDiags(t, resp.State.Get(ctx, &got))
		return backend.updateBody, got
	}

	configured := testReplicationStateModel(t)
	configured.ConflictLogging = testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(60))
	removed := configured
	removed.ConflictLogging = nil

	body, got := update(t, testReplicationGetBody, configured, removed)
	assert.JSONEq(t, `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": {}}`, body)
	assert.Nil(t, got.ConflictLogging)

	for _, tt := range []struct {
		name                string
		threshold, duration int
	}{
		{name: "the API reset the pause values", threshold: 0, duration: 0},
		{name: "the API kept the pause values", threshold: 1000, duration: 60},
	} {
		t.Run(tt.name, func(t *testing.T) {
			state := replicationStateFrom(t, ctx, got)
			threshold := planUnconfiguredPauseValue(t, ctx, state, "pause_threshold", types.Int64Null())
			duration := planUnconfiguredPauseValue(t, ctx, state, "monitor_duration_in_seconds", types.Int64Null())
			require.True(t, threshold.IsUnknown() && duration.IsUnknown(), "got %s and %s, want unknown", threshold, duration)

			addedBack := got
			addedBack.ConflictLogging = testConflictLoggingWithPause(threshold, duration)
			getBody := strings.Replace(testReplicationGetBody, `"mobileSyncMode"`,
				`"conflictLogging": `+testConflictLoggingJSONWithPause(tt.threshold, tt.duration)+`, "mobileSyncMode"`, 1)

			body, after := update(t, getBody, got, addedBack)
			assert.JSONEq(t, `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": `+testConflictLoggingJSON+`}`, body)
			require.NotNil(t, after.ConflictLogging)
			assert.Equal(t, types.Int64Value(int64(tt.threshold)), after.ConflictLogging.PauseThreshold)
			assert.Equal(t, types.Int64Value(int64(tt.duration)), after.ConflictLogging.MonitorDurationInSeconds)
		})
	}
}

func TestReplicationSchemaRegExRejectsBlank(t *testing.T) {
	replicationSchema := ReplicationSchema()
	filter, ok := replicationSchema.Attributes["filter"].(*schema.SingleNestedAttribute)
	require.True(t, ok, "filter is %T, want *schema.SingleNestedAttribute", replicationSchema.Attributes["filter"])
	expressions, ok := filter.Attributes["expressions"].(*schema.SingleNestedAttribute)
	require.True(t, ok, "expressions is %T, want *schema.SingleNestedAttribute", filter.Attributes["expressions"])
	regEx, ok := expressions.Attributes["reg_ex"].(*schema.StringAttribute)
	require.True(t, ok, "reg_ex is %T, want *schema.StringAttribute", expressions.Attributes["reg_ex"])

	tests := []struct {
		value   string
		wantErr bool
	}{
		{value: "   ", wantErr: true},
		{value: "\t\n", wantErr: true},
		{value: "^a", wantErr: false},
		{value: " ^a ", wantErr: false},
	}

	for _, tt := range tests {
		t.Run(fmt.Sprintf("%q", tt.value), func(t *testing.T) {
			resp := &validator.StringResponse{}
			for _, v := range regEx.Validators {
				v.ValidateString(t.Context(), validator.StringRequest{ConfigValue: types.StringValue(tt.value)}, resp)
			}
			assert.Equal(t, tt.wantErr, resp.Diagnostics.HasError(), resp.Diagnostics)
		})
	}
}

func TestReplicationRead(t *testing.T) {
	ctx := context.Background()

	t.Run("refresh keeps the reverse replication ID and the config shape", func(t *testing.T) {
		backend := newReplicationBackend(t)
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		priorModel := testReplicationStateModel(t)
		prior := replicationStateFrom(t, ctx, priorModel)

		resp := resource.ReadResponse{State: prior}
		r.Read(ctx, resource.ReadRequest{State: prior}, &resp)
		assertNoDiags(t, resp.Diagnostics)

		var got providerschema.Replication
		assertNoDiags(t, resp.State.Get(ctx, &got))
		assert.Equal(t, testReverseReplicationID, got.ReverseReplicationId.ValueString())
		assert.Equal(t, priorModel.Filter, got.Filter)
		assert.True(t, got.Mappings.Equal(priorModel.Mappings))
	})

	t.Run("a deleted replication is removed from state", func(t *testing.T) {
		backend := newReplicationBackend(t)
		backend.getStatuses = []int{http.StatusNotFound}
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		prior := replicationStateFrom(t, ctx, testReplicationStateModel(t))
		resp := resource.ReadResponse{State: prior}
		r.Read(ctx, resource.ReadRequest{State: prior}, &resp)

		assertNoDiags(t, resp.Diagnostics)
		assert.True(t, resp.State.Raw.IsNull())
	})

	t.Run("an unhealthy source cluster is a warning and keeps the state", func(t *testing.T) {
		backend := newReplicationBackend(t)
		backend.getStatuses = []int{http.StatusUnprocessableEntity}
		backend.getErrorMessage = testClusterNotHealthyMessage
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		prior := replicationStateFrom(t, ctx, testReplicationStateModel(t))
		resp := resource.ReadResponse{State: prior}
		r.Read(ctx, resource.ReadRequest{State: prior}, &resp)

		assert.False(t, resp.Diagnostics.HasError())
		require.Len(t, resp.Diagnostics.Warnings(), 1)
		assert.Equal(t, "Replication not refreshed", resp.Diagnostics.Warnings()[0].Summary())
		assert.True(t, resp.State.Raw.Equal(prior.Raw))
	})

	t.Run("a 422 that is not about cluster health is an error", func(t *testing.T) {
		backend := newReplicationBackend(t)
		backend.getStatuses = []int{http.StatusUnprocessableEntity}
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		prior := replicationStateFrom(t, ctx, testReplicationStateModel(t))
		resp := resource.ReadResponse{State: prior}
		r.Read(ctx, resource.ReadRequest{State: prior}, &resp)

		assert.True(t, resp.Diagnostics.HasError())
	})

	t.Run("an import while the source cluster is unhealthy is an error", func(t *testing.T) {
		backend := newReplicationBackend(t)
		backend.getStatuses = []int{http.StatusUnprocessableEntity}
		backend.getErrorMessage = testClusterNotHealthyMessage
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		importModel := emptyReplicationModel()
		importModel.Id = types.StringValue(fmt.Sprintf("id=%s,cluster_id=%s,project_id=%s,organization_id=%s",
			testReplicationID, testClusterID, testProjectID, testOrgID))
		prior := replicationStateFrom(t, ctx, importModel)

		resp := resource.ReadResponse{State: prior}
		r.Read(ctx, resource.ReadRequest{State: prior}, &resp)

		assert.True(t, resp.Diagnostics.HasError())
	})

	t.Run("import resolves the IDs and has no reverse replication ID", func(t *testing.T) {
		backend := newReplicationBackend(t)
		r := &Replication{Data: newTestProviderData(t, backend.handler)}

		importModel := emptyReplicationModel()
		importModel.Id = types.StringValue(fmt.Sprintf("id=%s,cluster_id=%s,project_id=%s,organization_id=%s",
			testReplicationID, testClusterID, testProjectID, testOrgID))
		prior := replicationStateFrom(t, ctx, importModel)

		resp := resource.ReadResponse{State: prior}
		r.Read(ctx, resource.ReadRequest{State: prior}, &resp)
		assertNoDiags(t, resp.Diagnostics)

		var got providerschema.Replication
		assertNoDiags(t, resp.State.Get(ctx, &got))
		assert.Equal(t, testReplicationID, got.Id.ValueString())
		assert.Equal(t, testOrgID, got.OrganizationId.ValueString())
		assert.True(t, got.ReverseReplicationId.IsNull())
		assert.Equal(t, "c291cmNl", got.SourceBucket.ValueString())
		assert.Equal(t, "dGFyZ2V0", got.Target.Bucket.ValueString())
		require.NotNil(t, got.Filter)
		assert.False(t, got.Filter.Expressions.SkipRestream.ValueBool())
	})
}

func TestReplicationUpdate(t *testing.T) {
	ctx := context.Background()

	changePriority := func(plan *providerschema.Replication) { plan.Priority = types.StringValue("low") }

	tests := []struct {
		name         string
		change       func(plan *providerschema.Replication)
		updateStatus int
		getStatus    int
		wantBody     string
		wantError    string
		wantRemoved  bool
	}{
		{
			name:     "only a changed priority is sent with the network usage limit",
			change:   changePriority,
			wantBody: `{"priority": "low", "networkUsageLimit": 0}`,
		},
		{
			name: "removed mappings is sent as allScopes",
			change: func(plan *providerschema.Replication) {
				plan.Mappings = types.SetNull(plan.Mappings.ElementType(ctx))
			},
			wantBody: `{"priority": "medium", "networkUsageLimit": 0, "allScopes": true}`,
		},
		{
			name:         "a replication deleted before the update is removed from state",
			change:       changePriority,
			updateStatus: http.StatusNotFound,
			wantRemoved:  true,
		},
		{
			name:         "a rejected update is an error",
			change:       changePriority,
			updateStatus: http.StatusBadRequest,
			wantError:    "Error updating replication",
		},
		{
			name:      "a failed read after the update is an error",
			change:    changePriority,
			getStatus: http.StatusInternalServerError,
			wantError: "Error reading replication after update",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backend := newReplicationBackend(t)
			if tt.updateStatus != 0 {
				backend.updateStatus = tt.updateStatus
			}
			if tt.getStatus != 0 {
				backend.getStatuses = []int{tt.getStatus}
			}
			r := &Replication{Data: newTestProviderData(t, backend.handler)}

			stateModel := testReplicationStateModel(t)
			state := replicationStateFrom(t, ctx, stateModel)

			planModel := stateModel
			tt.change(&planModel)
			plan := tfsdk.Plan{Schema: ReplicationSchema()}
			assertNoDiags(t, plan.Set(ctx, planModel))

			resp := resource.UpdateResponse{State: state}
			r.Update(ctx, resource.UpdateRequest{Plan: plan, State: state}, &resp)

			if tt.wantBody != "" {
				assert.JSONEq(t, tt.wantBody, backend.updateBody)
			}

			if tt.wantError != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Equal(t, tt.wantError, resp.Diagnostics.Errors()[0].Summary())
				assert.False(t, resp.State.Raw.IsNull())
				return
			}
			assertNoDiags(t, resp.Diagnostics)

			if tt.wantRemoved {
				assert.True(t, resp.State.Raw.IsNull())
				return
			}

			var got providerschema.Replication
			assertNoDiags(t, resp.State.Get(ctx, &got))
			assert.Equal(t, testReverseReplicationID, got.ReverseReplicationId.ValueString())
		})
	}
}

func TestReplicationDelete(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name          string
		deleteStatus  int
		getStatuses   []int
		timeout       time.Duration
		wantErr       string
		wantGetCalls  int
		checkGetCalls bool
	}{
		{
			name:          "204 deletes with one call and no polling",
			deleteStatus:  http.StatusNoContent,
			checkGetCalls: true,
		},
		{
			name:          "404 means already deleted",
			deleteStatus:  http.StatusNotFound,
			checkGetCalls: true,
		},
		{
			name:          "500 waits until the replication is gone",
			deleteStatus:  http.StatusInternalServerError,
			getStatuses:   []int{http.StatusOK, http.StatusOK, http.StatusNotFound},
			wantGetCalls:  3,
			checkGetCalls: true,
		},
		{
			name:         "500 with the replication still present after the timeout is an error",
			deleteStatus: http.StatusInternalServerError,
			getStatuses:  []int{http.StatusOK},
			timeout:      50 * time.Millisecond,
			wantErr:      "not deleted within the polling timeout",
		},
		{
			name:          "403 is an error and does not poll",
			deleteStatus:  http.StatusForbidden,
			wantErr:       "Forbidden",
			checkGetCalls: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			timeout := tt.timeout
			if timeout == 0 {
				timeout = 5 * time.Second
			}
			fastReplicationDeletePolling(t, timeout)

			backend := newReplicationBackend(t)
			backend.deleteStatus = tt.deleteStatus
			if tt.getStatuses != nil {
				backend.getStatuses = tt.getStatuses
			}
			r := &Replication{Data: newTestProviderData(t, backend.handler)}

			state := replicationStateFrom(t, ctx, testReplicationStateModel(t))
			resp := resource.DeleteResponse{State: state}
			r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)

			if tt.wantErr != "" {
				require.True(t, resp.Diagnostics.HasError())
				assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tt.wantErr)
			} else {
				assertNoDiags(t, resp.Diagnostics)
			}

			assert.Equal(t, 1, backend.callCount(http.MethodDelete, testReplicationPath), "only one DELETE is sent")
			if tt.checkGetCalls {
				assert.Equal(t, tt.wantGetCalls, backend.callCount(http.MethodGet, testReplicationPath))
			}
		})
	}
}

// emptyReplicationModel is a replication with every value null.
func emptyReplicationModel() providerschema.Replication {
	return providerschema.Replication{
		Mappings:      types.SetNull(types.ObjectType{AttrTypes: providerschema.ReplicationScopeMapping{}.AttributeTypes()}),
		SourceDetails: types.ObjectNull(providerschema.ReplicationSourceDetailsAttributeTypes()),
		TargetDetails: types.ObjectNull(providerschema.ReplicationTargetDetailsAttributeTypes()),
		Audit:         types.ObjectNull(providerschema.ReplicationAudit{}.AttributeTypes()),
	}
}

func TestReplicationValidateConfig(t *testing.T) {
	ctx := context.Background()

	config := func(sourceBucket, targetBucket, targetType, direction types.String) providerschema.Replication {
		model := emptyReplicationModel()
		model.OrganizationId = types.StringValue(testOrgID)
		model.ProjectId = types.StringValue(testProjectID)
		model.ClusterId = types.StringValue(testClusterID)
		model.SourceBucket = sourceBucket
		model.Target = &providerschema.ReplicationTarget{Cluster: types.StringValue("cluster-2"), Bucket: targetBucket, Type: targetType}
		model.Direction = direction
		return model
	}

	tests := []struct {
		name    string
		model   providerschema.Replication
		wantErr string
	}{
		{
			name:  "capella target with bucket IDs and defaults is valid",
			model: config(types.StringValue("c291cmNl"), types.StringValue("dGVzdA=="), types.StringNull(), types.StringNull()),
		},
		{
			name:  "external target takes a bucket name",
			model: config(types.StringValue("c291cmNl"), types.StringValue("travel-sample"), types.StringValue("external"), types.StringNull()),
		},
		{
			name:    "twoWay with an external target is rejected",
			model:   config(types.StringValue("c291cmNl"), types.StringValue("travel-sample"), types.StringValue("external"), types.StringValue("twoWay")),
			wantErr: "must be oneWay",
		},
		{
			name:    "a bucket name as source_bucket is rejected",
			model:   config(types.StringValue("orders"), types.StringValue("dGVzdA=="), types.StringNull(), types.StringNull()),
			wantErr: "source_bucket must be a bucket ID",
		},
		{
			name:    "a bucket name as a capella target bucket is rejected",
			model:   config(types.StringValue("c291cmNl"), types.StringValue("orders"), types.StringNull(), types.StringNull()),
			wantErr: "target.bucket must be a bucket ID",
		},
		{
			name:  "unknown values are checked later",
			model: config(types.StringUnknown(), types.StringUnknown(), types.StringUnknown(), types.StringUnknown()),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := replicationStateFrom(t, ctx, tt.model).Raw
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: ReplicationSchema(), Raw: raw}}
			resp := resource.ValidateConfigResponse{}

			(&Replication{}).ValidateConfig(ctx, req, &resp)

			if tt.wantErr == "" {
				assertNoDiags(t, resp.Diagnostics)
				return
			}
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tt.wantErr)
		})
	}
}

func TestReplicationValidateConfigForwardLocalOnly(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name             string
		forwardLocalOnly types.Bool
		mobileSyncMode   types.String
		wantErr          bool
	}{
		{name: "true with mobile sync mode left out is valid", forwardLocalOnly: types.BoolValue(true), mobileSyncMode: types.StringNull()},
		{name: "true with mobile sync mode off is valid", forwardLocalOnly: types.BoolValue(true),
			mobileSyncMode: types.StringValue(providerschema.ReplicationMobileSyncModeOff)},
		{name: "false with mobile sync mode active is valid", forwardLocalOnly: types.BoolValue(false),
			mobileSyncMode: types.StringValue(providerschema.ReplicationMobileSyncModeActive)},
		{name: "true with mobile sync mode active is rejected", forwardLocalOnly: types.BoolValue(true),
			mobileSyncMode: types.StringValue(providerschema.ReplicationMobileSyncModeActive), wantErr: true},
		{name: "unknown forward local only is checked later", forwardLocalOnly: types.BoolUnknown(),
			mobileSyncMode: types.StringValue(providerschema.ReplicationMobileSyncModeActive)},
		{name: "unknown mobile sync mode is checked later", forwardLocalOnly: types.BoolValue(true), mobileSyncMode: types.StringUnknown()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := emptyReplicationModel()
			model.OrganizationId = types.StringValue(testOrgID)
			model.ProjectId = types.StringValue(testProjectID)
			model.ClusterId = types.StringValue(testClusterID)
			model.SourceBucket = types.StringValue("c291cmNl")
			model.Target = &providerschema.ReplicationTarget{
				Cluster: types.StringValue("cluster-2"), Bucket: types.StringValue("dGVzdA=="), Type: types.StringNull(),
			}
			model.ForwardLocalOnly = tt.forwardLocalOnly
			model.MobileSyncMode = tt.mobileSyncMode

			raw := replicationStateFrom(t, ctx, model).Raw
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: ReplicationSchema(), Raw: raw}}
			resp := resource.ValidateConfigResponse{}

			(&Replication{}).ValidateConfig(ctx, req, &resp)

			if !tt.wantErr {
				assertNoDiags(t, resp.Diagnostics)
				return
			}
			require.Len(t, resp.Diagnostics.Errors(), 1)
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `forward_local_only = true cannot be used with mobile_sync_mode = "active"`)
		})
	}
}

func TestReplicationValidateConfigKeyFilter(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name    string
		filter  func() *providerschema.ReplicationFilter
		wantErr []string
	}{
		{name: "both flags with their exclude options are valid", filter: func() *providerschema.ReplicationFilter {
			return testKeyFilter(true, true, true, true)
		}},
		{name: "flags left false need no exclude options", filter: func() *providerschema.ReplicationFilter {
			return testKeyFilter(false, false, false, false)
		}},
		{name: "apply_to_deletions without deletion is rejected", filter: func() *providerschema.ReplicationFilter {
			return testKeyFilter(false, true, true, false)
		}, wantErr: []string{"apply_to_deletions = true needs filter.document_exclude_options.deletion = true"}},
		{name: "apply_to_expirations without expiration is rejected", filter: func() *providerschema.ReplicationFilter {
			return testKeyFilter(true, false, false, true)
		}, wantErr: []string{"apply_to_expirations = true needs filter.document_exclude_options.expiration = true"}},
		{name: "both flags without document_exclude_options give two errors", filter: func() *providerschema.ReplicationFilter {
			filter := testKeyFilter(false, false, true, true)
			filter.DocumentExcludeOptions = nil
			return filter
		}, wantErr: []string{
			"apply_to_deletions = true needs filter.document_exclude_options.deletion = true",
			"apply_to_expirations = true needs filter.document_exclude_options.expiration = true",
		}},
		{name: "an unknown exclude option is checked later", filter: func() *providerschema.ReplicationFilter {
			filter := testKeyFilter(false, false, true, true)
			filter.DocumentExcludeOptions.Deletion = types.BoolUnknown()
			filter.DocumentExcludeOptions.Expiration = types.BoolUnknown()
			return filter
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := emptyReplicationModel()
			model.OrganizationId = types.StringValue(testOrgID)
			model.ProjectId = types.StringValue(testProjectID)
			model.ClusterId = types.StringValue(testClusterID)
			model.SourceBucket = types.StringValue("c291cmNl")
			model.Target = &providerschema.ReplicationTarget{
				Cluster: types.StringValue("cluster-2"), Bucket: types.StringValue("dGVzdA=="), Type: types.StringNull(),
			}
			model.Filter = tt.filter()

			raw := replicationStateFrom(t, ctx, model).Raw
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: ReplicationSchema(), Raw: raw}}
			resp := resource.ValidateConfigResponse{}

			(&Replication{}).ValidateConfig(ctx, req, &resp)

			if len(tt.wantErr) == 0 {
				assertNoDiags(t, resp.Diagnostics)
				return
			}
			require.Len(t, resp.Diagnostics.Errors(), len(tt.wantErr))
			for i, want := range tt.wantErr {
				assert.Contains(t, resp.Diagnostics.Errors()[i].Detail(), want)
			}
		})
	}
}

// TestReplicationValidateConfigKeyFilterUnknownParts checks that a filter part that is not known yet,
// for example a module output, is checked later instead of failing the plan with a conversion error.
func TestReplicationValidateConfigKeyFilterUnknownParts(t *testing.T) {
	ctx := context.Background()
	filterPath := tftypes.NewAttributePath().WithAttributeName("filter")

	for name, unknownPath := range map[string]*tftypes.AttributePath{
		"unknown expressions":              filterPath.WithAttributeName("expressions"),
		"unknown document_exclude_options": filterPath.WithAttributeName("document_exclude_options"),
		"unknown filter":                   filterPath,
	} {
		t.Run(name, func(t *testing.T) {
			model := emptyReplicationModel()
			model.OrganizationId = types.StringValue(testOrgID)
			model.ProjectId = types.StringValue(testProjectID)
			model.ClusterId = types.StringValue(testClusterID)
			model.SourceBucket = types.StringValue("c291cmNl")
			model.Target = &providerschema.ReplicationTarget{
				Cluster: types.StringValue("cluster-2"), Bucket: types.StringValue("dGVzdA=="), Type: types.StringNull(),
			}
			// With known values this filter is invalid, so a missing check would show up as an error.
			model.Filter = testKeyFilter(false, false, true, true)

			raw, err := tftypes.Transform(replicationStateFrom(t, ctx, model).Raw,
				func(p *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
					if p.Equal(unknownPath) {
						return tftypes.NewValue(v.Type(), tftypes.UnknownValue), nil
					}
					return v, nil
				})
			require.NoError(t, err)

			req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: ReplicationSchema(), Raw: raw}}
			resp := resource.ValidateConfigResponse{}

			(&Replication{}).ValidateConfig(ctx, req, &resp)

			assertNoDiags(t, resp.Diagnostics)
		})
	}
}

func TestReplicationValidateConfigConflictLogging(t *testing.T) {
	ctx := context.Background()
	ruleType := types.ObjectType{AttrTypes: providerschema.ReplicationLoggingRule{}.AttributeTypes()}

	conflictLogging := func(disabled bool, bucket, collection string, rules map[string]attr.Value) *providerschema.ReplicationConflictLogging {
		loggingRules := types.MapNull(ruleType)
		if rules != nil {
			loggingRules = types.MapValueMust(ruleType, rules)
		}
		return &providerschema.ReplicationConflictLogging{
			Disabled:     types.BoolValue(disabled),
			Bucket:       types.StringValue(bucket),
			Collection:   types.StringValue(collection),
			LoggingRules: loggingRules,
		}
	}
	rule := func(bucket, collection types.String) attr.Value {
		return types.ObjectValueMust(ruleType.AttrTypes, map[string]attr.Value{"bucket": bucket, "collection": collection})
	}

	tests := []struct {
		name            string
		conflictLogging *providerschema.ReplicationConflictLogging
		wantErr         string
	}{
		{
			name:            "all four rule states are valid",
			conflictLogging: testConflictLogging(),
		},
		{
			name:            "pause values both above 0 are valid",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(60)),
		},
		{
			name:            "pause values both 0 are valid",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(0), types.Int64Value(0)),
		},
		{
			name:            "a pause threshold above 0 with a monitor duration of 0 is rejected",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(0)),
			wantErr:         "must both be 0, or both be greater than 0",
		},
		{
			name:            "a monitor duration above 0 with a pause threshold of 0 is rejected",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(0), types.Int64Value(60)),
			wantErr:         "must both be 0, or both be greater than 0",
		},
		{
			name:            "a negative pause threshold with a monitor duration of 0 is rejected",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(-1), types.Int64Value(0)),
			wantErr:         "must both be 0, or both be greater than 0",
		},
		{
			name:            "two negative pause values are rejected",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(-1), types.Int64Value(-1)),
			wantErr:         "must both be 0, or both be greater than 0",
		},
		{
			name:            "a negative monitor duration with a pause threshold above 0 is rejected",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(-60)),
			wantErr:         "must both be 0, or both be greater than 0",
		},
		{
			name:            "a pause threshold without a monitor duration is rejected",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(0), types.Int64Null()),
			wantErr:         "Set conflict_logging.pause_threshold and conflict_logging.monitor_duration_in_seconds together, or neither.",
		},
		{
			name:            "unknown pause values are checked later",
			conflictLogging: testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Unknown()),
		},
		{
			name:            "disabled with an empty bucket and collection is valid",
			conflictLogging: conflictLogging(true, "", "", nil),
		},
		{
			name:            "enabled with an empty bucket is rejected",
			conflictLogging: conflictLogging(false, "", "logs.default", nil),
			wantErr:         "conflict_logging.bucket must not be empty",
		},
		{
			name:            "enabled with an empty collection is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "", nil),
			wantErr:         "conflict_logging.collection must not be empty",
		},
		{
			name:            "a bucket name as the log bucket is rejected",
			conflictLogging: conflictLogging(false, "conflict_logs", "logs.default", nil),
			wantErr:         "conflict_logging.bucket must be a bucket ID",
		},
		{
			name: "a rule with only a bucket is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "logs.default", map[string]attr.Value{
				"inventory": rule(types.StringValue("bG9ncw=="), types.StringNull()),
			}),
			wantErr: `The logging rule for "inventory" must set both bucket and collection, or neither`,
		},
		{
			name: "a rule with a bucket name is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "logs.default", map[string]attr.Value{
				"inventory": rule(types.StringValue("conflict_logs"), types.StringValue("logs.inv")),
			}),
			wantErr: `conflict_logging.logging_rules["inventory"].bucket must be a bucket ID`,
		},
		{
			name:            "a log collection without a collection name is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "logs.", nil),
			wantErr:         `conflict_logging.collection "logs." must be in the format "scope.collection"`,
		},
		{
			name:            "a log collection with three names is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "a.b.c", nil),
			wantErr:         `conflict_logging.collection "a.b.c" must be in the format "scope.collection"`,
		},
		{
			name: "a rule collection without a scope is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "logs.default", map[string]attr.Value{
				"inventory": rule(types.StringValue("bG9ncw=="), types.StringValue("nodot")),
			}),
			wantErr: `conflict_logging.logging_rules["inventory"].collection "nodot" must be in the format "scope.collection"`,
		},
		{
			name: "an empty rule key is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "logs.default", map[string]attr.Value{
				"": rule(types.StringNull(), types.StringNull()),
			}),
			wantErr: `The logging rule key "" must be in the format "scope" or "scope.collection"`,
		},
		{
			name: "a rule key with three names is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "logs.default", map[string]attr.Value{
				"a.b.c": rule(types.StringNull(), types.StringNull()),
			}),
			wantErr: `The logging rule key "a.b.c" must be in the format "scope" or "scope.collection"`,
		},
		{
			name: "a rule key without a collection name is rejected",
			conflictLogging: conflictLogging(false, "bG9ncw==", "logs.default", map[string]attr.Value{
				"inventory.": types.ObjectNull(ruleType.AttrTypes),
			}),
			wantErr: `The logging rule key "inventory." must be in the format "scope" or "scope.collection"`,
		},
		{
			name: "unknown values are checked later",
			conflictLogging: &providerschema.ReplicationConflictLogging{
				Disabled:   types.BoolValue(false),
				Bucket:     types.StringUnknown(),
				Collection: types.StringUnknown(),
				LoggingRules: types.MapValueMust(ruleType, map[string]attr.Value{
					"inventory": rule(types.StringUnknown(), types.StringValue("logs.inv")),
				}),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := emptyReplicationModel()
			model.OrganizationId = types.StringValue(testOrgID)
			model.ProjectId = types.StringValue(testProjectID)
			model.ClusterId = types.StringValue(testClusterID)
			model.SourceBucket = types.StringValue("c291cmNl")
			model.Target = &providerschema.ReplicationTarget{
				Cluster: types.StringValue("cluster-2"), Bucket: types.StringValue("dGVzdA=="), Type: types.StringNull(),
			}
			model.ConflictLogging = tt.conflictLogging

			raw := replicationStateFrom(t, ctx, model).Raw
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: ReplicationSchema(), Raw: raw}}
			resp := resource.ValidateConfigResponse{}

			(&Replication{}).ValidateConfig(ctx, req, &resp)

			if tt.wantErr == "" {
				assertNoDiags(t, resp.Diagnostics)
				return
			}
			require.True(t, resp.Diagnostics.HasError())
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tt.wantErr)
		})
	}
}

func TestReplicationValidateConfigMappings(t *testing.T) {
	ctx := context.Background()
	collectionType := types.ObjectType{AttrTypes: providerschema.ReplicationCollectionMapping{}.AttributeTypes()}
	scopeType := types.ObjectType{AttrTypes: providerschema.ReplicationScopeMapping{}.AttributeTypes()}

	collection := func(source, target string) attr.Value {
		return types.ObjectValueMust(collectionType.AttrTypes, map[string]attr.Value{
			"source_collection": types.StringValue(source),
			"target_collection": types.StringValue(target),
		})
	}
	mapping := func(source types.String, target string, collections ...attr.Value) attr.Value {
		collectionSet := types.SetNull(collectionType)
		if len(collections) > 0 {
			collectionSet = types.SetValueMust(collectionType, collections)
		}
		return types.ObjectValueMust(scopeType.AttrTypes, map[string]attr.Value{
			"source_scope": source,
			"target_scope": types.StringValue(target),
			"collections":  collectionSet,
		})
	}

	tests := []struct {
		name     string
		mappings []attr.Value
		wantErr  string
	}{
		{
			name: "each scope mapped once is valid",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "_default"),
				mapping(types.StringValue("tenant_agent_00"), "tenant_agent_00"),
			},
		},
		{
			name: "same scope mapped twice without collections is rejected",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "_default"),
				mapping(types.StringValue("inventory"), "tenant_agent_00"),
			},
			wantErr: `source_scope "inventory" is in more than one mapping without collections`,
		},
		{
			name: "whole scope and one of its collections in another mapping is valid",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "backup"),
				mapping(types.StringValue("inventory"), "archive", collection("airline", "airline")),
			},
		},
		{
			name: "one scope split across two target scopes is valid",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "inventory", collection("airline", "airline")),
				mapping(types.StringValue("inventory"), "archive", collection("route", "route")),
			},
		},
		{
			name: "same source and target scope in two mappings with collections is rejected",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "inventory", collection("airline", "airline")),
				mapping(types.StringValue("inventory"), "inventory", collection("route", "route")),
			},
			wantErr: `source_scope "inventory" with target_scope "inventory" is in more than one mapping with collections`,
		},
		{
			name: "same collection mapped twice in one scope is rejected",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "inventory", collection("airline", "airline"), collection("airline", "route")),
			},
			wantErr: `source_collection "airline" of source_scope "inventory" is mapped more than once`,
		},
		{
			name: "same collection mapped to two target scopes is rejected",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "inventory", collection("airline", "airline")),
				mapping(types.StringValue("inventory"), "archive", collection("airline", "airline")),
			},
			wantErr: `source_collection "airline" of source_scope "inventory" is mapped more than once`,
		},
		{
			name: "two collections mapped to one target collection is rejected",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "inventory", collection("airline", "airline"), collection("route", "airline")),
			},
			wantErr: `target_collection "airline" of target_scope "inventory" is the target of more than one collection mapping`,
		},
		{
			name: "same target collection from two source scopes is rejected",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "backup", collection("airline", "airline")),
				mapping(types.StringValue("tenant"), "backup", collection("airline", "airline")),
			},
			wantErr: `target_collection "airline" of target_scope "backup" is the target of more than one collection mapping`,
		},
		{
			name: "same collection name in two different scopes is valid",
			mappings: []attr.Value{
				mapping(types.StringValue("inventory"), "inventory", collection("airline", "airline")),
				mapping(types.StringValue("archive"), "archive", collection("airline", "airline")),
			},
		},
		{
			name: "scope names that are not known yet are not checked",
			mappings: []attr.Value{
				mapping(types.StringUnknown(), "_default"),
				mapping(types.StringUnknown(), "tenant_agent_00"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := emptyReplicationModel()
			model.OrganizationId = types.StringValue(testOrgID)
			model.ProjectId = types.StringValue(testProjectID)
			model.ClusterId = types.StringValue(testClusterID)
			model.SourceBucket = types.StringValue("c291cmNl")
			model.Target = &providerschema.ReplicationTarget{
				Cluster: types.StringValue("cluster-2"), Bucket: types.StringValue("dGVzdA=="), Type: types.StringNull(),
			}
			model.Mappings = types.SetValueMust(scopeType, tt.mappings)

			raw := replicationStateFrom(t, ctx, model).Raw
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: ReplicationSchema(), Raw: raw}}
			resp := resource.ValidateConfigResponse{}

			(&Replication{}).ValidateConfig(ctx, req, &resp)

			if tt.wantErr == "" {
				assertNoDiags(t, resp.Diagnostics)
				return
			}
			require.Len(t, resp.Diagnostics.Errors(), 1)
			assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), tt.wantErr)
		})
	}
}

// TestReplicationValidateConfigReportsAllErrors checks that an error in another attribute does not
// hide the conflict logging errors.
func TestReplicationValidateConfigReportsAllErrors(t *testing.T) {
	ctx := context.Background()

	model := emptyReplicationModel()
	model.OrganizationId = types.StringValue(testOrgID)
	model.ProjectId = types.StringValue(testProjectID)
	model.ClusterId = types.StringValue(testClusterID)
	model.SourceBucket = types.StringValue("orders")
	model.Target = &providerschema.ReplicationTarget{
		Cluster: types.StringValue("cluster-2"), Bucket: types.StringValue("dGVzdA=="), Type: types.StringNull(),
	}
	model.ConflictLogging = testConflictLogging()
	model.ConflictLogging.Bucket = types.StringValue("conflict_logs")

	raw := replicationStateFrom(t, ctx, model).Raw
	req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: ReplicationSchema(), Raw: raw}}
	resp := resource.ValidateConfigResponse{}

	(&Replication{}).ValidateConfig(ctx, req, &resp)

	require.Len(t, resp.Diagnostics.Errors(), 2)
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "source_bucket must be a bucket ID")
	assert.Contains(t, resp.Diagnostics.Errors()[1].Detail(), "conflict_logging.bucket must be a bucket ID")
}

// TestReplicationValidateConfigTargetNotKnown checks that a null or unknown target object gives no
// error of its own. Terraform reports a missing target, and checks an unknown one again later.
func TestReplicationValidateConfigTargetNotKnown(t *testing.T) {
	ctx := context.Background()
	replicationSchema := ReplicationSchema()

	model := emptyReplicationModel()
	model.OrganizationId = types.StringValue(testOrgID)
	model.ProjectId = types.StringValue(testProjectID)
	model.ClusterId = types.StringValue(testClusterID)
	model.SourceBucket = types.StringValue("c291cmNl")
	nullTarget := replicationStateFrom(t, ctx, model).Raw

	var values map[string]tftypes.Value
	require.NoError(t, nullTarget.As(&values))
	objectType, ok := replicationSchema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	values["target"] = tftypes.NewValue(objectType.AttributeTypes["target"], tftypes.UnknownValue)
	unknownTarget := tftypes.NewValue(objectType, values)

	for name, raw := range map[string]tftypes.Value{"null target": nullTarget, "unknown target": unknownTarget} {
		t.Run(name, func(t *testing.T) {
			req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: replicationSchema, Raw: raw}}
			resp := resource.ValidateConfigResponse{}

			(&Replication{}).ValidateConfig(ctx, req, &resp)

			assertNoDiags(t, resp.Diagnostics)
		})
	}
}

// testScopeMappingsSet builds a mappings set with one scope, and optionally one collection.
func testScopeMappingsSet(t *testing.T, scope, collection string) types.Set {
	t.Helper()
	collectionType := types.ObjectType{AttrTypes: providerschema.ReplicationCollectionMapping{}.AttributeTypes()}
	scopeType := types.ObjectType{AttrTypes: providerschema.ReplicationScopeMapping{}.AttributeTypes()}

	collections := types.SetNull(collectionType)
	if collection != "" {
		collections = types.SetValueMust(collectionType, []attr.Value{types.ObjectValueMust(collectionType.AttrTypes, map[string]attr.Value{
			"source_collection": types.StringValue(collection),
			"target_collection": types.StringValue(collection),
		})})
	}

	return types.SetValueMust(scopeType, []attr.Value{types.ObjectValueMust(scopeType.AttrTypes, map[string]attr.Value{
		"source_scope": types.StringValue(scope),
		"target_scope": types.StringValue(scope),
		"collections":  collections,
	})})
}

func allFalseDocumentExcludeOptions() *providerschema.ReplicationDocumentExcludeOptions {
	return &providerschema.ReplicationDocumentExcludeOptions{
		Deletion: types.BoolValue(false), Expiration: types.BoolValue(false),
		TTL: types.BoolValue(false), Binary: types.BoolValue(false),
	}
}

// testConflictLoggingJSON is the API shape of testConflictLogging.
const testConflictLoggingJSON = `{
	"disabled": false,
	"bucket": "bG9ncw==",
	"collection": "logs.default",
	"loggingRules": {
		"inventory": {"bucket": "bG9ncw==", "collection": "logs.inv"},
		"sales": {},
		"agents.partners": null
	}
}`

// testConflictLoggingJSONWithPause is testConflictLoggingJSON with the pause values.
func testConflictLoggingJSONWithPause(threshold, duration int) string {
	return fmt.Sprintf(`{
	"disabled": false,
	"bucket": "bG9ncw==",
	"collection": "logs.default",
	"loggingRules": {
		"inventory": {"bucket": "bG9ncw==", "collection": "logs.inv"},
		"sales": {},
		"agents.partners": null
	},
	"pauseThreshold": %d,
	"monitorDurationInSeconds": %d
}`, threshold, duration)
}

// testConflictLogging has a rule of each kind: a custom target, {} (log to the default) and null (do
// not log). A namespace with no rule, the fourth state, is not in the map.
// testConflictLoggingWithPause is testConflictLogging with the given pause values.
func testConflictLoggingWithPause(threshold, duration types.Int64) *providerschema.ReplicationConflictLogging {
	conflictLogging := testConflictLogging()
	conflictLogging.PauseThreshold = threshold
	conflictLogging.MonitorDurationInSeconds = duration
	return conflictLogging
}

func testConflictLogging() *providerschema.ReplicationConflictLogging {
	ruleType := types.ObjectType{AttrTypes: providerschema.ReplicationLoggingRule{}.AttributeTypes()}
	return &providerschema.ReplicationConflictLogging{
		Disabled:   types.BoolValue(false),
		Bucket:     types.StringValue("bG9ncw=="),
		Collection: types.StringValue("logs.default"),
		LoggingRules: types.MapValueMust(ruleType, map[string]attr.Value{
			"inventory": types.ObjectValueMust(ruleType.AttrTypes, map[string]attr.Value{
				"bucket":     types.StringValue("bG9ncw=="),
				"collection": types.StringValue("logs.inv"),
			}),
			"sales": types.ObjectValueMust(ruleType.AttrTypes, map[string]attr.Value{
				"bucket":     types.StringNull(),
				"collection": types.StringNull(),
			}),
			"agents.partners": types.ObjectNull(ruleType.AttrTypes),
		}),
	}
}

// testReplicationRequestModel is a plan with one mapping and a filter, for the request builders.
// testKeyFilter is a filter with a key expression, the deletion and expiration exclude options,
// and the two key filter flags.
func testKeyFilter(deletion, expiration, applyToDeletions, applyToExpirations bool) *providerschema.ReplicationFilter {
	return &providerschema.ReplicationFilter{
		DocumentExcludeOptions: &providerschema.ReplicationDocumentExcludeOptions{
			Deletion:   types.BoolValue(deletion),
			Expiration: types.BoolValue(expiration),
			TTL:        types.BoolValue(false),
			Binary:     types.BoolValue(false),
		},
		Expressions: &providerschema.ReplicationFilterExpressions{
			RegEx:              types.StringValue("^k"),
			SkipRestream:       types.BoolValue(false),
			ApplyToDeletions:   types.BoolValue(applyToDeletions),
			ApplyToExpirations: types.BoolValue(applyToExpirations),
		},
	}
}

func testReplicationRequestModel(t *testing.T) providerschema.Replication {
	t.Helper()
	return providerschema.Replication{
		SourceBucket: types.StringValue("c291cmNl"),
		Target: &providerschema.ReplicationTarget{
			Cluster: types.StringValue("cluster-2"),
			Bucket:  types.StringValue("dGFyZ2V0"),
			Type:    types.StringValue(providerschema.ReplicationTargetTypeCapella),
		},
		Direction:         types.StringValue("twoWay"),
		Priority:          types.StringValue("medium"),
		NetworkUsageLimit: types.Int64Value(0),
		MobileSyncMode:    types.StringValue(providerschema.ReplicationMobileSyncModeOff),
		ForwardLocalOnly:  types.BoolValue(false),
		Mappings:          testScopeMappingsSet(t, "sales", "orders"),
		Filter: &providerschema.ReplicationFilter{
			DocumentExcludeOptions: allFalseDocumentExcludeOptions(),
			Expressions: &providerschema.ReplicationFilterExpressions{
				RegEx:              types.StringValue("^a"),
				SkipRestream:       types.BoolValue(false),
				ApplyToDeletions:   types.BoolValue(false),
				ApplyToExpirations: types.BoolValue(false),
			},
		},
	}
}

func TestCreateReplicationRequest(t *testing.T) {
	got, err := createReplicationRequest(context.Background(), testReplicationRequestModel(t))
	require.NoError(t, err)

	body, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, `{
		"sourceBucket": "c291cmNl",
		"target": {"cluster": "cluster-2", "bucket": "dGFyZ2V0", "type": "capella"},
		"mode": "async",
		"direction": "twoWay",
		"priority": "medium",
		"networkUsageLimit": 0,
		"mappings": [{"sourceScope": "sales", "targetScope": "sales", "collections": [{"sourceCollection": "orders", "targetCollection": "orders"}]}],
		"filter": {
			"documentExcludeOptions": {"deletion": false, "expiration": false, "ttl": false, "binary": false},
			"expressions": {"regEx": "^a", "skipRestream": false}
		}
	}`, string(body))
}

func TestCreateReplicationRequestMobileSyncModeAndConflictLogging(t *testing.T) {
	tests := []struct {
		name   string
		change func(plan *providerschema.Replication)
		want   map[string]string
	}{
		{
			name:   "the default off is not sent, and no block sends no conflict logging",
			change: func(*providerschema.Replication) {},
			want:   map[string]string{},
		},
		{
			name: "active is sent",
			change: func(plan *providerschema.Replication) {
				plan.MobileSyncMode = types.StringValue(providerschema.ReplicationMobileSyncModeActive)
			},
			want: map[string]string{"mobileSyncMode": `"active"`},
		},
		{
			name:   "conflict logging is sent with every rule state",
			change: func(plan *providerschema.Replication) { plan.ConflictLogging = testConflictLogging() },
			want:   map[string]string{"conflictLogging": testConflictLoggingJSON},
		},
		{
			name:   "forward local only true is sent",
			change: func(plan *providerschema.Replication) { plan.ForwardLocalOnly = types.BoolValue(true) },
			want:   map[string]string{"forwardLocalOnly": `true`},
		},
		{
			name: "configured pause values are sent with the conflict logging",
			change: func(plan *providerschema.Replication) {
				plan.ConflictLogging = testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(60))
			},
			want: map[string]string{"conflictLogging": testConflictLoggingJSONWithPause(1000, 60)},
		},
		{
			name: "pause values that are not configured are unknown and not sent",
			change: func(plan *providerschema.Replication) {
				plan.ConflictLogging = testConflictLoggingWithPause(types.Int64Unknown(), types.Int64Unknown())
			},
			want: map[string]string{"conflictLogging": testConflictLoggingJSON},
		},
		{
			name:   "a key filter flag is sent only when it is true",
			change: func(plan *providerschema.Replication) { plan.Filter = testKeyFilter(true, true, true, false) },
			want: map[string]string{"filter": `{
				"documentExcludeOptions": {"deletion": true, "expiration": true, "ttl": false, "binary": false},
				"expressions": {"regEx": "^k", "skipRestream": false, "applyToDeletions": true}}`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := testReplicationRequestModel(t)
			tt.change(&plan)

			got, err := createReplicationRequest(context.Background(), plan)
			require.NoError(t, err)

			body, err := json.Marshal(got)
			require.NoError(t, err)
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(body, &fields))

			for _, key := range []string{"mobileSyncMode", "conflictLogging", "forwardLocalOnly"} {
				want, ok := tt.want[key]
				if !ok {
					assert.NotContains(t, fields, key)
					continue
				}
				require.Contains(t, fields, key)
				assert.JSONEq(t, want, string(fields[key]))
			}
			// The request model always has a filter, so it is checked only when the case expects one.
			if want, ok := tt.want["filter"]; ok {
				assert.JSONEq(t, want, string(fields["filter"]))
			}
		})
	}
}

func TestUpdateReplicationRequest(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name        string
		changeState func(state *providerschema.Replication)
		change      func(plan *providerschema.Replication)
		want        string
	}{
		{
			name:   "no change sends only priority and network usage limit",
			change: func(*providerschema.Replication) {},
			want:   `{"priority": "medium", "networkUsageLimit": 0}`,
		},
		{
			name:   "changed priority does not send the unchanged mappings or filter",
			change: func(plan *providerschema.Replication) { plan.Priority = types.StringValue("low") },
			want:   `{"priority": "low", "networkUsageLimit": 0}`,
		},
		{
			name: "removed mappings sends allScopes",
			change: func(plan *providerschema.Replication) {
				plan.Mappings = types.SetNull(plan.Mappings.ElementType(ctx))
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "allScopes": true}`,
		},
		{
			name: "changed mappings sends the new mappings",
			change: func(plan *providerschema.Replication) {
				plan.Mappings = testScopeMappingsSet(t, "inventory", "")
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "mappings": [{"sourceScope": "inventory", "targetScope": "inventory"}]}`,
		},
		{
			name:   "removed filter sends the full default filter",
			change: func(plan *providerschema.Replication) { plan.Filter = nil },
			want: `{"priority": "medium", "networkUsageLimit": 0, "filter": {
				"documentExcludeOptions": {"deletion": false, "expiration": false, "ttl": false, "binary": false},
				"expressions": {"regEx": "", "skipRestream": false}}}`,
		},
		{
			name: "removed exclude options with the expression kept sends all four flags as false",
			changeState: func(state *providerschema.Replication) {
				deletion := allFalseDocumentExcludeOptions()
				deletion.Deletion = types.BoolValue(true)
				state.Filter = &providerschema.ReplicationFilter{
					DocumentExcludeOptions: deletion,
					Expressions:            state.Filter.Expressions,
				}
			},
			change: func(plan *providerschema.Replication) {
				plan.Filter = &providerschema.ReplicationFilter{Expressions: plan.Filter.Expressions}
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "filter": {
				"documentExcludeOptions": {"deletion": false, "expiration": false, "ttl": false, "binary": false},
				"expressions": {"regEx": "^a", "skipRestream": false}}}`,
		},
		{
			name: "changed expression sends the full filter",
			change: func(plan *providerschema.Replication) {
				plan.Filter = &providerschema.ReplicationFilter{
					DocumentExcludeOptions: allFalseDocumentExcludeOptions(),
					Expressions: &providerschema.ReplicationFilterExpressions{
						RegEx:              types.StringValue("^b"),
						SkipRestream:       types.BoolValue(true),
						ApplyToDeletions:   types.BoolValue(false),
						ApplyToExpirations: types.BoolValue(false),
					},
				}
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "filter": {
				"documentExcludeOptions": {"deletion": false, "expiration": false, "ttl": false, "binary": false},
				"expressions": {"regEx": "^b", "skipRestream": true}}}`,
		},
		{
			name:        "a key filter flag turned on sends the full filter with the flag",
			changeState: func(state *providerschema.Replication) { state.Filter = testKeyFilter(true, true, false, false) },
			change:      func(plan *providerschema.Replication) { plan.Filter = testKeyFilter(true, true, false, true) },
			want: `{"priority": "medium", "networkUsageLimit": 0, "filter": {
				"documentExcludeOptions": {"deletion": true, "expiration": true, "ttl": false, "binary": false},
				"expressions": {"regEx": "^k", "skipRestream": false, "applyToExpirations": true}}}`,
		},
		{
			name:        "a key filter flag turned off is sent as false, and an unchanged true flag is sent again",
			changeState: func(state *providerschema.Replication) { state.Filter = testKeyFilter(true, true, true, true) },
			change:      func(plan *providerschema.Replication) { plan.Filter = testKeyFilter(true, true, true, false) },
			want: `{"priority": "medium", "networkUsageLimit": 0, "filter": {
				"documentExcludeOptions": {"deletion": true, "expiration": true, "ttl": false, "binary": false},
				"expressions": {"regEx": "^k", "skipRestream": false, "applyToDeletions": true, "applyToExpirations": false}}}`,
		},
		{
			name:        "removed expressions turn off the key filter flags that are on",
			changeState: func(state *providerschema.Replication) { state.Filter = testKeyFilter(true, true, true, false) },
			change: func(plan *providerschema.Replication) {
				plan.Filter = testKeyFilter(true, true, false, false)
				plan.Filter.Expressions = nil
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "filter": {
				"documentExcludeOptions": {"deletion": true, "expiration": true, "ttl": false, "binary": false},
				"expressions": {"regEx": "", "skipRestream": false, "applyToDeletions": false}}}`,
		},
		{
			name: "key filter flags with no value in state are false, so the filter is not sent again",
			changeState: func(state *providerschema.Replication) {
				state.Filter.Expressions.ApplyToDeletions = types.BoolNull()
				state.Filter.Expressions.ApplyToExpirations = types.BoolNull()
			},
			change: func(*providerschema.Replication) {},
			want:   `{"priority": "medium", "networkUsageLimit": 0}`,
		},
		{
			name: "changed mobile sync mode is sent",
			change: func(plan *providerschema.Replication) {
				plan.MobileSyncMode = types.StringValue(providerschema.ReplicationMobileSyncModeActive)
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "mobileSyncMode": "active"}`,
		},
		{
			name: "mobile sync mode set back to off is sent",
			changeState: func(state *providerschema.Replication) {
				state.MobileSyncMode = types.StringValue(providerschema.ReplicationMobileSyncModeActive)
			},
			change: func(*providerschema.Replication) {},
			want:   `{"priority": "medium", "networkUsageLimit": 0, "mobileSyncMode": "off"}`,
		},
		{
			name:   "changed forward local only is sent",
			change: func(plan *providerschema.Replication) { plan.ForwardLocalOnly = types.BoolValue(true) },
			want:   `{"priority": "medium", "networkUsageLimit": 0, "forwardLocalOnly": true}`,
		},
		{
			name:        "forward local only set back to false is sent",
			changeState: func(state *providerschema.Replication) { state.ForwardLocalOnly = types.BoolValue(true) },
			change:      func(*providerschema.Replication) {},
			want:        `{"priority": "medium", "networkUsageLimit": 0, "forwardLocalOnly": false}`,
		},
		{
			name:        "false with no value in state is not sent",
			changeState: func(state *providerschema.Replication) { state.ForwardLocalOnly = types.BoolNull() },
			change:      func(*providerschema.Replication) {},
			want:        `{"priority": "medium", "networkUsageLimit": 0}`,
		},
		{
			name:   "added conflict logging sends the full configuration",
			change: func(plan *providerschema.Replication) { plan.ConflictLogging = testConflictLogging() },
			want:   `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": ` + testConflictLoggingJSON + `}`,
		},
		{
			name: "changed pause values send the full configuration with both values",
			changeState: func(state *providerschema.Replication) {
				state.ConflictLogging = testConflictLoggingWithPause(types.Int64Value(0), types.Int64Value(0))
			},
			change: func(plan *providerschema.Replication) {
				plan.ConflictLogging = testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(60))
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": ` + testConflictLoggingJSONWithPause(1000, 60) + `}`,
		},
		{
			name: "pause values set to 0 are sent, which stops pausing",
			changeState: func(state *providerschema.Replication) {
				state.ConflictLogging = testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(60))
			},
			change: func(plan *providerschema.Replication) {
				plan.ConflictLogging = testConflictLoggingWithPause(types.Int64Value(0), types.Int64Value(0))
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": ` + testConflictLoggingJSONWithPause(0, 0) + `}`,
		},
		{
			name: "a changed rule does not send the unchanged pause values, which the API keeps",
			changeState: func(state *providerschema.Replication) {
				state.ConflictLogging = testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(60))
			},
			change: func(plan *providerschema.Replication) {
				plan.ConflictLogging = testConflictLoggingWithPause(types.Int64Value(1000), types.Int64Value(60))
				plan.ConflictLogging.Collection = types.StringValue("logs.other")
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": {
				"disabled": false,
				"bucket": "bG9ncw==",
				"collection": "logs.other",
				"loggingRules": {
					"inventory": {"bucket": "bG9ncw==", "collection": "logs.inv"},
					"sales": {},
					"agents.partners": null
				}}}`,
		},
		{
			name: "added conflict logging without pause values does not send them",
			change: func(plan *providerschema.Replication) {
				plan.ConflictLogging = testConflictLoggingWithPause(types.Int64Unknown(), types.Int64Unknown())
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": ` + testConflictLoggingJSON + `}`,
		},
		{
			name: "pause values with no value in state and none configured send no update",
			changeState: func(state *providerschema.Replication) {
				state.ConflictLogging = testConflictLoggingWithPause(types.Int64Null(), types.Int64Null())
			},
			change: func(plan *providerschema.Replication) {
				plan.ConflictLogging = testConflictLoggingWithPause(types.Int64Null(), types.Int64Null())
			},
			want: `{"priority": "medium", "networkUsageLimit": 0}`,
		},
		{
			name:        "removed conflict logging sends an empty object, which clears it",
			changeState: func(state *providerschema.Replication) { state.ConflictLogging = testConflictLogging() },
			change:      func(*providerschema.Replication) {},
			want:        `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": {}}`,
		},
		{
			name:        "a changed rule sends the full configuration, because it replaces the old one",
			changeState: func(state *providerschema.Replication) { state.ConflictLogging = testConflictLogging() },
			change: func(plan *providerschema.Replication) {
				plan.ConflictLogging = testConflictLogging()
				plan.ConflictLogging.Disabled = types.BoolValue(true)
			},
			want: `{"priority": "medium", "networkUsageLimit": 0, "conflictLogging": {
				"disabled": true,
				"bucket": "bG9ncw==",
				"collection": "logs.default",
				"loggingRules": {
					"inventory": {"bucket": "bG9ncw==", "collection": "logs.inv"},
					"sales": {},
					"agents.partners": null
				}}}`,
		},
		{
			name: "changed priority does not send the unchanged mobile sync mode or conflict logging",
			changeState: func(state *providerschema.Replication) {
				state.MobileSyncMode = types.StringValue(providerschema.ReplicationMobileSyncModeActive)
				state.ConflictLogging = testConflictLogging()
			},
			change: func(plan *providerschema.Replication) {
				plan.Priority = types.StringValue("low")
				plan.MobileSyncMode = types.StringValue(providerschema.ReplicationMobileSyncModeActive)
				plan.ConflictLogging = testConflictLogging()
			},
			want: `{"priority": "low", "networkUsageLimit": 0}`,
		},
		{
			name:        "changed priority does not send the unchanged forward local only",
			changeState: func(state *providerschema.Replication) { state.ForwardLocalOnly = types.BoolValue(true) },
			change: func(plan *providerschema.Replication) {
				plan.Priority = types.StringValue("low")
				plan.ForwardLocalOnly = types.BoolValue(true)
			},
			want: `{"priority": "low", "networkUsageLimit": 0}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := testReplicationRequestModel(t)
			if tt.changeState != nil {
				tt.changeState(&state)
			}
			plan := testReplicationRequestModel(t)
			tt.change(&plan)

			got, err := updateReplicationRequest(ctx, plan, state)
			require.NoError(t, err)

			body, err := json.Marshal(got)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(body))
		})
	}
}

func TestReplicationSchemaMemoryThrottler(t *testing.T) {
	replicationSchema := ReplicationSchema()

	tests := []struct {
		name           string
		valid, invalid []int64
	}{
		{name: "dcp_flow_control_throttle", valid: []int64{5, 50, 100}, invalid: []int64{4, 101, 0}},
		{name: "component_events_chan_length", valid: []int64{1000, 5000, 10000}, invalid: []int64{999, 10001, 0}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attribute, ok := replicationSchema.Attributes[tt.name].(*schema.Int64Attribute)
			require.True(t, ok, "%s is %T, want *schema.Int64Attribute", tt.name, replicationSchema.Attributes[tt.name])
			assert.True(t, attribute.Optional && attribute.Computed, "it must be optional and computed")
			assert.Nil(t, attribute.Default, "a value that is not configured comes from the API")

			// A value that is not configured keeps the state value, null included: the API returns none on a
			// source older than Couchbase Server 8.5.
			require.Len(t, attribute.PlanModifiers, 1)
			assert.Equal(t, int64planmodifier.UseStateForUnknown().Description(t.Context()),
				attribute.PlanModifiers[0].Description(t.Context()))

			validate := func(value int64) bool {
				resp := &validator.Int64Response{}
				for _, v := range attribute.Validators {
					v.ValidateInt64(t.Context(), validator.Int64Request{ConfigValue: types.Int64Value(value)}, resp)
				}
				return !resp.Diagnostics.HasError()
			}
			for _, value := range tt.valid {
				assert.True(t, validate(value), "%d must be accepted", value)
			}
			for _, value := range tt.invalid {
				assert.False(t, validate(value), "%d must be rejected", value)
			}
		})
	}
}

func TestCreateReplicationRequestMemoryThrottler(t *testing.T) {
	tests := []struct {
		name                 string
		throttle, chanLength types.Int64
		want                 string
	}{
		{name: "values that are not configured are unknown and not sent", throttle: types.Int64Unknown(), chanLength: types.Int64Unknown()},
		{name: "configured values are sent", throttle: types.Int64Value(50), chanLength: types.Int64Value(5000),
			want: `{"dcpFlowControlThrottle": 50, "componentEventsChanLength": 5000}`},
		{name: "one configured value is sent alone", throttle: types.Int64Value(50), chanLength: types.Int64Unknown(),
			want: `{"dcpFlowControlThrottle": 50}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := testReplicationRequestModel(t)
			plan.DcpFlowControlThrottle = tt.throttle
			plan.ComponentEventsChanLength = tt.chanLength

			got, err := createReplicationRequest(context.Background(), plan)
			require.NoError(t, err)
			body, err := json.Marshal(got)
			require.NoError(t, err)
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(body, &fields))

			sent := map[string]json.RawMessage{}
			for _, key := range []string{"dcpFlowControlThrottle", "componentEventsChanLength"} {
				if value, ok := fields[key]; ok {
					sent[key] = value
				}
			}
			if tt.want == "" {
				assert.Empty(t, sent)
				return
			}
			sentBody, err := json.Marshal(sent)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(sentBody))
		})
	}
}

func TestUpdateReplicationRequestMemoryThrottler(t *testing.T) {
	tests := []struct {
		name                           string
		stateThrottle, stateChanLength types.Int64
		planThrottle, planChanLength   types.Int64
		want                           string
	}{
		{
			name:          "values the API does not return stay null and are not sent",
			stateThrottle: types.Int64Null(), stateChanLength: types.Int64Null(),
			planThrottle: types.Int64Null(), planChanLength: types.Int64Null(),
			want: `{"priority": "medium", "networkUsageLimit": 0}`,
		},
		{
			name:          "unchanged values are not sent",
			stateThrottle: types.Int64Value(50), stateChanLength: types.Int64Value(5000),
			planThrottle: types.Int64Value(50), planChanLength: types.Int64Value(5000),
			want: `{"priority": "medium", "networkUsageLimit": 0}`,
		},
		{
			name:          "a changed value is sent alone",
			stateThrottle: types.Int64Value(100), stateChanLength: types.Int64Value(10000),
			planThrottle: types.Int64Value(50), planChanLength: types.Int64Value(10000),
			want: `{"priority": "medium", "networkUsageLimit": 0, "dcpFlowControlThrottle": 50}`,
		},
		{
			name:          "a value set where the state has none is sent",
			stateThrottle: types.Int64Null(), stateChanLength: types.Int64Null(),
			planThrottle: types.Int64Null(), planChanLength: types.Int64Value(5000),
			want: `{"priority": "medium", "networkUsageLimit": 0, "componentEventsChanLength": 5000}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := testReplicationRequestModel(t)
			state.DcpFlowControlThrottle, state.ComponentEventsChanLength = tt.stateThrottle, tt.stateChanLength
			plan := testReplicationRequestModel(t)
			plan.DcpFlowControlThrottle, plan.ComponentEventsChanLength = tt.planThrottle, tt.planChanLength

			got, err := updateReplicationRequest(context.Background(), plan, state)
			require.NoError(t, err)
			body, err := json.Marshal(got)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(body))
		})
	}
}

// TestReplicationMemoryThrottlerPlanWithNullState covers values that are null in state, as on a source older
// than Couchbase Server 8.5. An update leaves them unknown in the plan, because the API returns values once
// the source is on 8.5. The request still does not send them.
func TestReplicationMemoryThrottlerPlanWithNullState(t *testing.T) {
	ctx := context.Background()
	stateModel := testReplicationStateModel(t)
	stateModel.Status = types.StringValue("running")
	stateModel.DcpFlowControlThrottle = types.Int64Null()
	stateModel.ComponentEventsChanLength = types.Int64Null()
	state := replicationStateFrom(t, ctx, stateModel)

	for _, name := range []string{"dcp_flow_control_throttle", "component_events_chan_length"} {
		attribute, ok := ReplicationSchema().Attributes[name].(*schema.Int64Attribute)
		require.True(t, ok)

		req := planmodifier.Int64Request{
			Path:        path.Root(name),
			State:       state,
			StateValue:  types.Int64Null(),
			ConfigValue: types.Int64Null(),
			PlanValue:   types.Int64Unknown(),
		}
		resp := planmodifier.Int64Response{PlanValue: req.PlanValue}
		for _, modifier := range attribute.PlanModifiers {
			modifier.PlanModifyInt64(ctx, req, &resp)
			req.PlanValue = resp.PlanValue
		}
		assertNoDiags(t, resp.Diagnostics)
		assert.True(t, resp.PlanValue.IsUnknown(), "%s: got %s, want unknown: the API may return a value", name, resp.PlanValue)
	}

	plan := stateModel
	plan.Priority = types.StringValue("low")
	plan.DcpFlowControlThrottle = types.Int64Unknown()
	plan.ComponentEventsChanLength = types.Int64Unknown()

	got, err := updateReplicationRequest(ctx, plan, stateModel)
	require.NoError(t, err)
	assert.Nil(t, got.DcpFlowControlThrottle)
	assert.Nil(t, got.ComponentEventsChanLength)
}
