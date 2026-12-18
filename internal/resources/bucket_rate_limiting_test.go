package resources

import (
	"io"
	"net/http"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bucketapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/bucket"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// recordedRequest is a request the fake settings API received.
type recordedRequest struct {
	method string
	body   string
}

// bucketRateLimitingBackend records every request and answers GET with getBody.
func bucketRateLimitingBackend(t *testing.T, getBody string) (*providerschema.Data, func() []recordedRequest) {
	t.Helper()
	var (
		mu       sync.Mutex
		requests []recordedRequest
	)
	data := newTestProviderData(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		requests = append(requests, recordedRequest{method: r.Method, body: string(body)})
		mu.Unlock()

		assert.Equal(t, "/v4/organizations/"+testOrgID+"/projects/"+testProjectID+"/clusters/"+testClusterID+"/bucketRateLimiting", r.URL.Path)
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, getBody)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return data, func() []recordedRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]recordedRequest(nil), requests...)
	}
}

func bucketRateLimitingModel(enabled bool, nodeCapacity types.Int64) providerschema.BucketRateLimiting {
	return providerschema.BucketRateLimiting{
		OrganizationId:  types.StringValue(testOrgID),
		ProjectId:       types.StringValue(testProjectID),
		ClusterId:       types.StringValue(testClusterID),
		ThrottleEnabled: types.BoolValue(enabled),
		NodeCapacity:    nodeCapacity,
	}
}

func TestBucketRateLimitingCreate(t *testing.T) {
	tests := []struct {
		name     string
		model    providerschema.BucketRateLimiting
		getBody  string
		wantBody string
	}{
		{
			name:     "node capacity is sent when set",
			model:    bucketRateLimitingModel(true, types.Int64Value(25000)),
			getBody:  `{"throttleEnabled":true,"nodeCapacity":25000}`,
			wantBody: `{"throttleEnabled":true,"nodeCapacity":25000}`,
		},
		{
			name:     "a null node capacity is omitted, which means no limit",
			model:    bucketRateLimitingModel(true, types.Int64Null()),
			getBody:  `{"throttleEnabled":true}`,
			wantBody: `{"throttleEnabled":true}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, requests := bucketRateLimitingBackend(t, tt.getBody)
			r := &BucketRateLimiting{Data: data}

			s := BucketRateLimitingSchema()
			plan := tfsdk.Plan{Schema: s}
			assertNoDiags(t, plan.Set(t.Context(), tt.model))
			resp := &resource.CreateResponse{State: tfsdk.State{Schema: s}}

			r.Create(t.Context(), resource.CreateRequest{Plan: plan}, resp)

			assertNoDiags(t, resp.Diagnostics)
			got := requests()
			require.Len(t, got, 2)
			assert.Equal(t, http.MethodPut, got[0].method)
			assert.JSONEq(t, tt.wantBody, got[0].body)
			assert.Equal(t, http.MethodGet, got[1].method)

			var state providerschema.BucketRateLimiting
			assertNoDiags(t, resp.State.Get(t.Context(), &state))
			assert.Equal(t, tt.model, state)
		})
	}
}

func TestBucketRateLimitingDeleteResetsToDefaults(t *testing.T) {
	data, requests := bucketRateLimitingBackend(t, "")
	r := &BucketRateLimiting{Data: data}

	s := BucketRateLimitingSchema()
	state := tfsdk.State{Schema: s}
	assertNoDiags(t, state.Set(t.Context(), bucketRateLimitingModel(true, types.Int64Value(25000))))
	resp := &resource.DeleteResponse{State: state}

	r.Delete(t.Context(), resource.DeleteRequest{State: state}, resp)

	assertNoDiags(t, resp.Diagnostics)
	got := requests()
	require.Len(t, got, 1)
	assert.Equal(t, http.MethodPut, got[0].method)
	assert.JSONEq(t, `{}`, got[0].body)
}

func TestSetThrottleUpdates(t *testing.T) {
	bucket := func(reserved, hardLimit types.Int64) providerschema.Bucket {
		return providerschema.Bucket{ThrottleReserved: reserved, ThrottleHardLimit: hardLimit}
	}
	u := func(v uint64) *uint64 { return &v }

	tests := []struct {
		name          string
		plan, state   providerschema.Bucket
		wantReserved  *uint64
		wantHardLimit *uint64
	}{
		{
			name:  "unchanged values are not sent",
			plan:  bucket(types.Int64Value(100), types.Int64Value(500)),
			state: bucket(types.Int64Value(100), types.Int64Value(500)),
		},
		{
			name:  "unset on both sides sends nothing, so pre-8.5 clusters still update",
			plan:  bucket(types.Int64Value(0), types.Int64Null()),
			state: bucket(types.Int64Value(0), types.Int64Null()),
		},
		{
			name:  "a null prior reservation counts as 0",
			plan:  bucket(types.Int64Value(0), types.Int64Null()),
			state: bucket(types.Int64Null(), types.Int64Null()),
		},
		{
			name:          "changed values are sent",
			plan:          bucket(types.Int64Value(200), types.Int64Value(800)),
			state:         bucket(types.Int64Value(100), types.Int64Value(500)),
			wantReserved:  u(200),
			wantHardLimit: u(800),
		},
		{
			name:          "removing both sends 0 and the no-limit value",
			plan:          bucket(types.Int64Value(0), types.Int64Null()),
			state:         bucket(types.Int64Value(100), types.Int64Value(500)),
			wantReserved:  u(0),
			wantHardLimit: u(bucketapi.NoThrottleHardLimit),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var req bucketapi.PutBucketRequest
			setThrottleUpdates(&req, tt.plan, tt.state)
			assert.Equal(t, tt.wantReserved, req.ThrottleReserved)
			assert.Equal(t, tt.wantHardLimit, req.ThrottleHardLimit)
		})
	}
}
