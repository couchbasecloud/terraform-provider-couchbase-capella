package datasources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

func TestClusterMaintenancesDataSourceRead(t *testing.T) {
	const window = `"window":{"startDate":"2026-12-05T00:00:00Z","endDate":"2026-12-20T00:00:00Z"}`
	tests := []struct {
		name        string
		status      int
		body        string
		expectError bool
		wantIDs     []string
	}{
		{
			name:   "lists every record",
			status: http.StatusOK,
			body: `{"data":[` +
				`{"id":"m1","title":"t1","description":"","priority":"Critical","initiatedBy":"couchbase","currentState":"pending",` +
				`"queueAt":"2026-12-10T11:50:00Z",` + window + `},` +
				`{"id":"m2","title":"t2","description":"d","priority":"Patch","initiatedBy":"selfService","currentState":"completed",` +
				`"versionId":"8.0.3","releaseNotes":["fix"],"queueAt":"2026-12-01T00:00:00Z","completedAt":"2026-12-01T01:00:00Z",` +
				`"progress":{"startTime":"2026-12-01T00:01:00Z","completionPercentage":100,"currentStep":"done"},` + window + `}` +
				`],"cursor":{"pages":{"page":1,"next":0,"last":1,"perPage":25,"totalItems":2}}}`,
			wantIDs: []string{"m1", "m2"},
		},
		{
			name:    "no records is an empty list",
			status:  http.StatusOK,
			body:    `{"data":[],"cursor":{"pages":{"page":1,"next":0,"last":1,"perPage":25,"totalItems":0}}}`,
			wantIDs: []string{},
		},
		{
			name:        "API error is a diagnostic",
			status:      http.StatusNotFound,
			body:        `{"code":4025,"message":"cluster not found","httpStatusCode":404}`,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v4/organizations/org-1/projects/proj-1/clusters/cluster-1/maintenances", r.URL.Path)
				assert.Empty(t, r.URL.Query().Get("sortBy"), "the list endpoint takes no sortBy")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(srv.Close)
			d := &ClusterMaintenances{Data: &providerschema.Data{
				ClientV1: &api.Client{Client: srv.Client()},
				HostURL:  srv.URL,
			}}

			s := ClusterMaintenancesSchema()
			config := tfsdk.Config{Schema: s}
			state := tfsdk.State{Schema: s}
			require.False(t, state.Set(ctx, providerschema.ClusterMaintenances{
				OrganizationId: types.StringValue("org-1"),
				ProjectId:      types.StringValue("proj-1"),
				ClusterId:      types.StringValue("cluster-1"),
			}).HasError())
			config.Raw = state.Raw
			resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s}}

			d.Read(ctx, datasource.ReadRequest{Config: config}, resp)

			require.Equal(t, tt.expectError, resp.Diagnostics.HasError(), resp.Diagnostics)
			if tt.expectError {
				return
			}
			var got providerschema.ClusterMaintenances
			require.False(t, resp.State.Get(ctx, &got).HasError())
			ids := make([]string, 0, len(got.Data))
			for _, m := range got.Data {
				ids = append(ids, m.Id.ValueString())
			}
			assert.Equal(t, tt.wantIDs, ids)
		})
	}
}

// A cluster with more records than one page holds must not have its history cut short.
func TestClusterMaintenancesDataSourceReadsEveryPage(t *testing.T) {
	const window = `"window":{"startDate":"2026-12-05T00:00:00Z","endDate":"2026-12-20T00:00:00Z"}`
	pages := map[string]string{
		"1": `{"data":[{"id":"m1","title":"t1","description":"","priority":"Critical","initiatedBy":"couchbase","currentState":"pending",` + window + `}],` +
			`"cursor":{"pages":{"page":1,"next":2,"last":2,"perPage":25,"totalItems":2}}}`,
		"2": `{"data":[{"id":"m2","title":"t2","description":"","priority":"Patch","initiatedBy":"couchbase","currentState":"completed",` + window + `}],` +
			`"cursor":{"pages":{"page":2,"next":0,"last":2,"perPage":25,"totalItems":2}}}`,
	}

	ctx := context.Background()
	var requested []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		requested = append(requested, page)
		_, _ = w.Write([]byte(pages[page]))
	}))
	t.Cleanup(srv.Close)
	d := &ClusterMaintenances{Data: &providerschema.Data{ClientV1: &api.Client{Client: srv.Client()}, HostURL: srv.URL}}

	s := ClusterMaintenancesSchema()
	state := tfsdk.State{Schema: s}
	require.False(t, state.Set(ctx, providerschema.ClusterMaintenances{
		OrganizationId: types.StringValue("org-1"),
		ProjectId:      types.StringValue("proj-1"),
		ClusterId:      types.StringValue("cluster-1"),
	}).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s}}

	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: state.Raw}}, resp)

	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	assert.Equal(t, []string{"1", "2"}, requested)
	var got providerschema.ClusterMaintenances
	require.False(t, resp.State.Get(ctx, &got).HasError())
	ids := make([]string, 0, len(got.Data))
	for _, m := range got.Data {
		ids = append(ids, m.Id.ValueString())
	}
	assert.Equal(t, []string{"m1", "m2"}, ids)
}
