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

func TestClusterSelfServiceUpgradeAvailableVersionsDataSourceRead(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		body        string
		expectError bool
		wantIDs     []string
	}{
		{
			name:   "lists every version",
			status: http.StatusOK,
			body: `{"data":[{"id":"8.0.3","title":"Couchbase Server 8.0.3","description":"Patch","releaseNotes":["fix"],"priority":"critical"},` +
				`{"id":"8.1.0","title":"Couchbase Server 8.1.0","description":"Minor","releaseNotes":[],"priority":"severe"}]}`,
			wantIDs: []string{"8.0.3", "8.1.0"},
		},
		{
			name:    "no upgrade available is an empty list",
			status:  http.StatusOK,
			body:    `{"data":[]}`,
			wantIDs: []string{},
		},
		{
			name:        "API error is a diagnostic",
			status:      http.StatusForbidden,
			body:        `{"code":1002,"message":"forbidden","httpStatusCode":403}`,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v4/organizations/org-1/projects/proj-1/clusters/cluster-1/selfServiceUpgrades/availableVersions", r.URL.Path)
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(srv.Close)
			d := &ClusterSelfServiceUpgradeAvailableVersions{Data: &providerschema.Data{ClientV1: &api.Client{Client: srv.Client()}, HostURL: srv.URL}}

			s := ClusterSelfServiceUpgradeAvailableVersionsSchema()
			state := tfsdk.State{Schema: s}
			require.False(t, state.Set(ctx, providerschema.ClusterSelfServiceUpgradeAvailableVersions{
				OrganizationId: types.StringValue("org-1"),
				ProjectId:      types.StringValue("proj-1"),
				ClusterId:      types.StringValue("cluster-1"),
			}).HasError())
			resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s}}

			d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: state.Raw}}, resp)

			require.Equal(t, tt.expectError, resp.Diagnostics.HasError(), resp.Diagnostics)
			if tt.expectError {
				return
			}
			var got providerschema.ClusterSelfServiceUpgradeAvailableVersions
			require.False(t, resp.State.Get(ctx, &got).HasError())
			ids := make([]string, 0, len(got.Data))
			for _, v := range got.Data {
				ids = append(ids, v.Id.ValueString())
			}
			assert.Equal(t, tt.wantIDs, ids)
		})
	}
}
