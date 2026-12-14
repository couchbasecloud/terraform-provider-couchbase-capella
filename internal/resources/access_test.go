package resources

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// newAccess builds one access entry. Omitting buckets leaves resources nil,
// which is how a config that skipped the resources block is stored.
func newAccess(privileges string, buckets ...providerschema.BucketResource) providerschema.Access {
	entry := providerschema.Access{Privileges: newStrings(strings.Split(privileges, ",")...)}
	if buckets != nil {
		entry.Resources = &providerschema.Resources{Buckets: buckets}
	}
	return entry
}

// newBucket builds a bucket. Omitting scopes leaves scopes nil.
func newBucket(name string, scopes ...providerschema.ScopeResource) providerschema.BucketResource {
	return providerschema.BucketResource{Name: types.StringValue(name), Scopes: scopes}
}

// newScope builds a scope. Omitting collections leaves collections nil.
func newScope(name string, collections ...string) providerschema.ScopeResource {
	return providerschema.ScopeResource{Name: types.StringValue(name), Collections: newStrings(collections...)}
}

func newStrings(values ...string) []types.String {
	if values == nil {
		return nil
	}
	out := make([]types.String, len(values))
	for i, v := range values {
		out[i] = types.StringValue(v)
	}
	return out
}

func TestReconcileAccess(t *testing.T) {
	tests := []struct {
		name  string
		api   []providerschema.Access
		state []providerschema.Access
		want  []providerschema.Access
	}{
		{
			name:  "entries returned out of order follow state order",
			api:   []providerschema.Access{newAccess("dataWrite", newBucket("b2")), newAccess("dataRead", newBucket("b1"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("b1")), newAccess("dataWrite", newBucket("b2"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("b1")), newAccess("dataWrite", newBucket("b2"))},
		},
		{
			name:  "privileges follow state order within a matched entry",
			api:   []providerschema.Access{newAccess("dataWrite,dataRead")},
			state: []providerschema.Access{newAccess("dataRead,dataWrite")},
			want:  []providerschema.Access{newAccess("dataRead,dataWrite")},
		},
		{
			name:  "entry with no state counterpart is appended last",
			api:   []providerschema.Access{newAccess("dataWrite", newBucket("b2")), newAccess("dataRead", newBucket("b1"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("b1"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("b1")), newAccess("dataWrite", newBucket("b2"))},
		},
		{
			name:  "state entry missing from the api is dropped",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("b1"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("b1")), newAccess("dataWrite", newBucket("b2"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("b1"))},
		},
		{
			name:  "nil state returns the api response untouched, as on import",
			api:   []providerschema.Access{newAccess("dataWrite", newBucket("b2")), newAccess("dataRead", newBucket("b1"))},
			state: nil,
			want:  []providerschema.Access{newAccess("dataWrite", newBucket("b2")), newAccess("dataRead", newBucket("b1"))},
		},
		{
			name:  "implicit wildcard bucket is suppressed when state omitted resources",
			api:   []providerschema.Access{newAccess("analyticsAdmin", newBucket("*"))},
			state: []providerschema.Access{newAccess("analyticsAdmin")},
			want:  []providerschema.Access{newAccess("analyticsAdmin")},
		},
		{
			name:  "wildcard bucket is kept when state declared it",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("*"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("*"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("*"))},
		},
		{
			name:  "duplicate privilege sets are matched one at a time",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("b2")), newAccess("dataRead", newBucket("b1"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("b2")), newAccess("dataRead", newBucket("b1"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("b2")), newAccess("dataRead", newBucket("b1"))},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, reconcileAccess(tt.api, tt.state))
		})
	}
}

func TestReconcileAccessDoesNotMutateAPIResponse(t *testing.T) {
	api := []providerschema.Access{
		newAccess("dataWrite", newBucket("b2", newScope("s2", "c2"))),
		newAccess("dataRead", newBucket("b1", newScope("s1", "c1"))),
	}
	unchanged := []providerschema.Access{
		newAccess("dataWrite", newBucket("b2", newScope("s2", "c2"))),
		newAccess("dataRead", newBucket("b1", newScope("s1", "c1"))),
	}

	reconcileAccess(api, []providerschema.Access{newAccess("dataRead", newBucket("b1", newScope("s1", "c1")))})

	assert.Equal(t, unchanged, api, "reconcileAccess() must not mutate the api response it was given")
}

func TestReconcileBuckets(t *testing.T) {
	tests := []struct {
		name  string
		api   []providerschema.BucketResource
		state []providerschema.BucketResource
		want  []providerschema.BucketResource
	}{
		{
			name:  "buckets returned out of order follow state order",
			api:   []providerschema.BucketResource{newBucket("b2"), newBucket("b1")},
			state: []providerschema.BucketResource{newBucket("b1"), newBucket("b2")},
			want:  []providerschema.BucketResource{newBucket("b1"), newBucket("b2")},
		},
		{
			name:  "scopes and collections follow state order within a bucket",
			api:   []providerschema.BucketResource{newBucket("b1", newScope("s2", "c2"), newScope("s1", "c2", "c1"))},
			state: []providerschema.BucketResource{newBucket("b1", newScope("s1", "c1", "c2"), newScope("s2", "c2"))},
			want:  []providerschema.BucketResource{newBucket("b1", newScope("s1", "c1", "c2"), newScope("s2", "c2"))},
		},
		{
			name:  "bucket with no state counterpart is appended last",
			api:   []providerschema.BucketResource{newBucket("b2"), newBucket("b1")},
			state: []providerschema.BucketResource{newBucket("b1")},
			want:  []providerschema.BucketResource{newBucket("b1"), newBucket("b2")},
		},
		{
			name:  "state bucket missing from the api is dropped",
			api:   []providerschema.BucketResource{newBucket("b1")},
			state: []providerschema.BucketResource{newBucket("b1"), newBucket("b2")},
			want:  []providerschema.BucketResource{newBucket("b1")},
		},
		{
			name:  "nil api buckets stay nil",
			api:   nil,
			state: []providerschema.BucketResource{newBucket("b1")},
			want:  nil,
		},
		{
			name:  "nil state buckets return the api buckets unchanged",
			api:   []providerschema.BucketResource{newBucket("b2"), newBucket("b1")},
			state: nil,
			want:  []providerschema.BucketResource{newBucket("b2"), newBucket("b1")},
		},
		{
			name:  "nil scopes are not turned into an empty list",
			api:   []providerschema.BucketResource{newBucket("b1")},
			state: []providerschema.BucketResource{newBucket("b1")},
			want:  []providerschema.BucketResource{newBucket("b1")},
		},
		{
			name:  "empty scopes are not turned into nil",
			api:   []providerschema.BucketResource{{Name: types.StringValue("b1"), Scopes: []providerschema.ScopeResource{}}},
			state: []providerschema.BucketResource{{Name: types.StringValue("b1"), Scopes: []providerschema.ScopeResource{}}},
			want:  []providerschema.BucketResource{{Name: types.StringValue("b1"), Scopes: []providerschema.ScopeResource{}}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, reconcileBuckets(tt.api, tt.state))
		})
	}
}

func TestReconcileCollections(t *testing.T) {
	tests := []struct {
		name  string
		api   []types.String
		state []types.String
		want  []types.String
	}{
		{
			name:  "collections returned out of order follow state order",
			api:   newStrings("c3", "c1", "c2"),
			state: newStrings("c1", "c2", "c3"),
			want:  newStrings("c1", "c2", "c3"),
		},
		{
			name:  "collection with no state counterpart is appended last",
			api:   newStrings("c2", "c1"),
			state: newStrings("c1"),
			want:  newStrings("c1", "c2"),
		},
		{
			name:  "state collection missing from the api is dropped",
			api:   newStrings("c1"),
			state: newStrings("c1", "c2"),
			want:  newStrings("c1"),
		},
		{
			name:  "nil api collections stay nil",
			api:   nil,
			state: newStrings("c1"),
			want:  nil,
		},
		{
			name:  "nil state collections return the api collections unchanged",
			api:   newStrings("c2", "c1"),
			state: nil,
			want:  newStrings("c2", "c1"),
		},
		{
			name:  "empty api collections stay empty",
			api:   []types.String{},
			state: newStrings("c1"),
			want:  []types.String{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, reconcileCollections(tt.api, tt.state))
		})
	}
}

func newResourcesAccess(privileges string, catalogs, credentials []string) providerschema.Access {
	return providerschema.Access{
		Privileges: newStrings(strings.Split(privileges, ",")...),
		Resources: &providerschema.Resources{
			Catalogs:    newStrings(catalogs...),
			Credentials: newStrings(credentials...),
		},
	}
}

func TestCreateAccessFromSliceCatalogsAndCredentials(t *testing.T) {
	got := createAccessFromSlice([]providerschema.Access{
		newResourcesAccess("externalCatalogRead", []string{"*"}, nil),
		newResourcesAccess("credentialConsumer", nil, []string{"cred-1"}),
		newAccess("dataRead", newBucket("b")),
		{Privileges: newStrings("analyticsAdmin")},
	})

	assert.Equal(t, []string{"*"}, got[0].Resources.Catalogs)
	assert.Nil(t, got[0].Resources.Credentials)
	assert.NotNil(t, got[0].Resources.Buckets, "catalog privileges send an empty bucket list")
	assert.Empty(t, got[0].Resources.Buckets)

	assert.Equal(t, []string{"cred-1"}, got[1].Resources.Credentials)
	assert.Nil(t, got[1].Resources.Catalogs)

	assert.Len(t, got[2].Resources.Buckets, 1)
	assert.Nil(t, got[2].Resources.Catalogs)

	assert.NotNil(t, got[3].Resources, "global privileges keep the empty bucket list")
	assert.Empty(t, got[3].Resources.Buckets)
}

func TestMapAccessFromAPICatalogsAndCredentials(t *testing.T) {
	got := mapAccessFromAPI([]api.Access{
		{
			Privileges: []string{"externalCatalogRead"},
			Resources:  &api.AccessibleResources{Buckets: []api.Bucket{}, Catalogs: []string{"*"}},
		},
		{
			Privileges: []string{"credentialConsumer"},
			Resources:  &api.AccessibleResources{Credentials: []string{"cred-1"}},
		},
	})

	assert.Equal(t, newStrings("*"), got[0].Resources.Catalogs)
	assert.Equal(t, newStrings("cred-1"), got[1].Resources.Credentials)
	assert.Nil(t, got[1].Resources.Buckets)
}

func TestReconcileAccessKeepsCatalogAndCredentialStateOrder(t *testing.T) {
	apiAccess := []providerschema.Access{newResourcesAccess("externalCatalogRead", []string{"b", "a"}, nil)}
	state := []providerschema.Access{newResourcesAccess("externalCatalogRead", []string{"a", "b"}, nil)}

	got := reconcileAccess(apiAccess, state)

	assert.Equal(t, newStrings("a", "b"), got[0].Resources.Catalogs)
}

func TestIsWildcardOnlyResourcesSchemaIgnoresCatalogs(t *testing.T) {
	res := &providerschema.Resources{
		Buckets:  []providerschema.BucketResource{newBucket("*")},
		Catalogs: newStrings("*"),
	}
	assert.False(t, isWildcardOnlyResourcesSchema(res))
}

func TestReconcileAccessKeepsExplicitlyEmptyCatalogsAndCredentials(t *testing.T) {
	apiAccess := []providerschema.Access{newAccess("dataRead", newBucket("b"))}
	state := []providerschema.Access{newAccess("dataRead", newBucket("b"))}
	state[0].Resources.Catalogs = []types.String{}
	state[0].Resources.Credentials = []types.String{}

	got := reconcileAccess(apiAccess, state)

	assert.NotNil(t, got[0].Resources.Catalogs)
	assert.Empty(t, got[0].Resources.Catalogs)
	assert.NotNil(t, got[0].Resources.Credentials)
	assert.Empty(t, got[0].Resources.Credentials)

	state[0].Resources.Catalogs = nil
	got = reconcileAccess(apiAccess, state)
	assert.Nil(t, got[0].Resources.Catalogs, "an omitted list stays null")
}

func TestReconcileAccessKeepsNullBucketsForNonBucketGrants(t *testing.T) {
	apiAccess := []providerschema.Access{{
		Privileges: newStrings("externalCatalogRead"),
		Resources: &providerschema.Resources{
			Buckets:  []providerschema.BucketResource{},
			Catalogs: newStrings("*"),
		},
	}}
	state := []providerschema.Access{newResourcesAccess("externalCatalogRead", []string{"*"}, nil)}

	got := reconcileAccess(apiAccess, state)
	assert.Nil(t, got[0].Resources.Buckets)

	// Import has no prior state, so the API value is kept as is.
	got = reconcileAccess(apiAccess, nil)
	assert.NotNil(t, got[0].Resources.Buckets)
}

func TestReconcileAccessKeepsNullBucketsForGlobalPrivilegeWildcard(t *testing.T) {
	wildcardAPI := func() []providerschema.Access {
		return []providerschema.Access{newAccess("statsRead", newBucket("*"))}
	}
	emptyListsState := func() []providerschema.Access {
		return []providerschema.Access{{
			Privileges: newStrings("statsRead"),
			Resources: &providerschema.Resources{
				Catalogs:    []types.String{},
				Credentials: []types.String{},
			},
		}}
	}

	got := reconcileAccess(wildcardAPI(), emptyListsState())
	assert.Nil(t, got[0].Resources.Buckets, "the implicit wildcard must not replace null buckets")
	assert.NotNil(t, got[0].Resources.Catalogs)
	assert.Empty(t, got[0].Resources.Catalogs)
	assert.NotNil(t, got[0].Resources.Credentials)
	assert.Empty(t, got[0].Resources.Credentials)

	// An explicitly configured wildcard bucket is kept.
	explicit := []providerschema.Access{newAccess("statsRead", newBucket("*"))}
	got = reconcileAccess(wildcardAPI(), explicit)
	assert.Equal(t, []providerschema.BucketResource{newBucket("*")}, got[0].Resources.Buckets)

	// A wildcard bucket with scopes is a real grant, so it still surfaces.
	scoped := []providerschema.Access{newAccess("statsRead", newBucket("*", newScope("s")))}
	got = reconcileAccess(scoped, emptyListsState())
	assert.Len(t, got[0].Resources.Buckets, 1)

	// Import has no prior state, so the API value is kept as is.
	got = reconcileAccess(wildcardAPI(), nil)
	assert.Equal(t, []providerschema.BucketResource{newBucket("*")}, got[0].Resources.Buckets)
}

func TestIsWildcardOnlyBuckets(t *testing.T) {
	assert.True(t, isWildcardOnlyBuckets([]providerschema.BucketResource{newBucket("*")}))
	assert.False(t, isWildcardOnlyBuckets(nil))
	assert.False(t, isWildcardOnlyBuckets([]providerschema.BucketResource{}))
	assert.False(t, isWildcardOnlyBuckets([]providerschema.BucketResource{newBucket("b")}))
	assert.False(t, isWildcardOnlyBuckets([]providerschema.BucketResource{newBucket("*", newScope("s"))}))
	assert.False(t, isWildcardOnlyBuckets([]providerschema.BucketResource{newBucket("*"), newBucket("b")}))
}

func TestReadAccess(t *testing.T) {
	clusterOnly := map[string]bool{"statsRead": true, "analyticsAdmin": true}

	tests := []struct {
		name  string
		api   []providerschema.Access
		state []providerschema.Access
		want  []providerschema.Access
	}{
		{
			name:  "AV-140027 same privilege on two buckets, api sorts the entries",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("bucketA")), newAccess("dataRead", newBucket("bucketB"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("bucketB")), newAccess("dataRead", newBucket("bucketA"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("bucketB")), newAccess("dataRead", newBucket("bucketA"))},
		},
		{
			name:  "AV-141825 api merges entries on the same resource",
			api:   []providerschema.Access{newAccess("dataRead,viewsReader", newBucket("travel-sample"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("travel-sample")), newAccess("viewsReader", newBucket("travel-sample"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("travel-sample")), newAccess("viewsReader", newBucket("travel-sample"))},
		},
		{
			name:  "api splits one entry with two buckets",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("b1")), newAccess("dataRead", newBucket("b2"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("b1"), newBucket("b2"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("b1"), newBucket("b2"))},
		},
		{
			name:  "api splits scopes of one bucket into separate entries",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("b1", newScope("s1"))), newAccess("dataRead", newBucket("b1", newScope("s2", "c2")))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("b1", newScope("s2", "c2"), newScope("s1")))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("b1", newScope("s2", "c2"), newScope("s1")))},
		},
		{
			name:  "global privilege with omitted resources matches the api wildcard",
			api:   []providerschema.Access{newAccess("analyticsAdmin", newBucket("*"))},
			state: []providerschema.Access{newAccess("analyticsAdmin")},
			want:  []providerschema.Access{newAccess("analyticsAdmin")},
		},
		{
			name:  "real drift falls back to reconcile so the change shows",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("b1"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("b1"), newBucket("b2"))},
			want:  []providerschema.Access{newAccess("dataRead", newBucket("b1"))},
		},
		{
			name:  "AV-155813 catalog drift falls back to reconcile so the change shows",
			api:   []providerschema.Access{newResourcesAccess("externalCatalogRead", []string{"cat2"}, nil)},
			state: []providerschema.Access{newResourcesAccess("externalCatalogRead", []string{"cat1"}, nil)},
			want:  []providerschema.Access{newResourcesAccess("externalCatalogRead", []string{"cat2"}, nil)},
		},
		{
			name:  "AV-155813 credential drift falls back to reconcile so the change shows",
			api:   []providerschema.Access{newResourcesAccess("credentialConsumer", nil, []string{"cred-2"})},
			state: []providerschema.Access{newResourcesAccess("credentialConsumer", nil, []string{"cred-1"})},
			want:  []providerschema.Access{newResourcesAccess("credentialConsumer", nil, []string{"cred-2"})},
		},
		{
			name:  "privilege added out of band falls back to reconcile",
			api:   []providerschema.Access{newAccess("dataRead,dataWriter", newBucket("b1"))},
			state: []providerschema.Access{newAccess("dataRead", newBucket("b1"))},
			want:  []providerschema.Access{newAccess("dataRead,dataWriter", newBucket("b1"))},
		},
		{
			name:  "AV-141827 import drops the wildcard of a cluster-only privilege",
			api:   []providerschema.Access{newAccess("statsRead,analyticsAdmin", newBucket("*"))},
			state: nil,
			want:  []providerschema.Access{newAccess("statsRead,analyticsAdmin")},
		},
		{
			name:  "import keeps the wildcard of a privilege granted on every bucket",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("*"))},
			state: nil,
			want:  []providerschema.Access{newAccess("dataRead", newBucket("*"))},
		},
		{
			name:  "import keeps scoped entries as the api returned them",
			api:   []providerschema.Access{newAccess("dataRead", newBucket("b1", newScope("s1"))), newAccess("dataWriter", newBucket("b2"))},
			state: nil,
			want:  []providerschema.Access{newAccess("dataRead", newBucket("b1", newScope("s1"))), newAccess("dataWriter", newBucket("b2"))},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, readAccess(tt.api, tt.state, clusterOnly))
		})
	}
}

func TestReadAccessDoesNotMutateAPIResponse(t *testing.T) {
	api := []providerschema.Access{newAccess("statsRead", newBucket("*"))}

	readAccess(api, nil, map[string]bool{"statsRead": true})

	assert.Equal(t, []providerschema.Access{newAccess("statsRead", newBucket("*"))}, api)
}
