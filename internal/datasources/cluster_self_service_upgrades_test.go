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

func TestClusterSelfServiceUpgradesDataSourceKeepsOnlySelfService(t *testing.T) {
	const window = `"window":{"startDate":"2026-12-05T00:00:00Z","endDate":"2026-12-20T00:00:00Z"}`
	body := `{"data":[` +
		`{"id":"m1","title":"t1","description":"","priority":"Critical","initiatedBy":"couchbase","currentState":"queued",` + window + `},` +
		`{"id":"u1","title":"t2","description":"","priority":"critical","initiatedBy":"selfService","currentState":"pending","versionId":"8.0.3",` + window + `},` +
		`{"id":"u2","title":"t3","description":"","priority":"critical","initiatedBy":"selfService","currentState":"completed",` + window + `}` +
		`],"cursor":{"pages":{"page":1,"next":0,"last":1,"perPage":25,"totalItems":3}}}`

	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v4/organizations/org-1/projects/proj-1/clusters/cluster-1/maintenances", r.URL.Path)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	d := &ClusterSelfServiceUpgrades{Data: &providerschema.Data{ClientV1: &api.Client{Client: srv.Client()}, HostURL: srv.URL}}

	s := ClusterSelfServiceUpgradesSchema()
	state := tfsdk.State{Schema: s}
	require.False(t, state.Set(ctx, providerschema.ClusterSelfServiceUpgrades{
		OrganizationId: types.StringValue("org-1"),
		ProjectId:      types.StringValue("proj-1"),
		ClusterId:      types.StringValue("cluster-1"),
	}).HasError())
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s}}

	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: state.Raw}}, resp)

	require.False(t, resp.Diagnostics.HasError(), resp.Diagnostics)
	var got providerschema.ClusterSelfServiceUpgrades
	require.False(t, resp.State.Get(ctx, &got).HasError())
	ids := make([]string, 0, len(got.Data))
	for _, u := range got.Data {
		ids = append(ids, u.Id.ValueString())
		assert.Equal(t, "selfService", u.InitiatedBy.ValueString())
	}
	assert.Equal(t, []string{"u1", "u2"}, ids)
}
