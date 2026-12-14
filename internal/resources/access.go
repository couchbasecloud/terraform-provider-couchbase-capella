package resources

import (
	"maps"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

func convertScopes(scopes []providerschema.ScopeResource) []api.Scope {
	result := make([]api.Scope, len(scopes))
	for s, scope := range scopes {
		result[s].Name = scope.Name.ValueString()
		if scope.Collections != nil {
			result[s].Collections = make([]string, len(scope.Collections))
			for c, coll := range scope.Collections {
				result[s].Collections[c] = coll.ValueString()
			}
		}
	}
	return result
}

func convertStrings(values []types.String) []string {
	if values == nil {
		return nil
	}
	result := make([]string, len(values))
	for i, v := range values {
		result[i] = v.ValueString()
	}
	return result
}

func convertBuckets(buckets []providerschema.BucketResource) []api.Bucket {
	result := make([]api.Bucket, len(buckets))
	for k, bucket := range buckets {
		result[k].Name = bucket.Name.ValueString()
		if bucket.Scopes != nil {
			result[k].Scopes = convertScopes(bucket.Scopes)
		}
	}
	return result
}

// createAccessFromSlice converts the terraform schema Access slice to the API Access slice.
func createAccessFromSlice(access []providerschema.Access) []api.Access {
	result := make([]api.Access, len(access))
	for i, acc := range access {
		result[i] = api.Access{Privileges: make([]string, len(acc.Privileges))}
		for j, priv := range acc.Privileges {
			result[i].Privileges[j] = priv.ValueString()
		}
		if acc.Resources == nil {
			// Global privileges (e.g. analyticsAdmin) can be created without a
			// resources field. Pass an empty buckets slice so the API receives a
			// well-formed request body rather than a nil pointer.
			result[i].Resources = &api.AccessibleResources{Buckets: make([]api.Bucket, 0)}
			continue
		}
		resources := &api.AccessibleResources{
			Catalogs:    convertStrings(acc.Resources.Catalogs),
			Credentials: convertStrings(acc.Resources.Credentials),
		}
		switch {
		case acc.Resources.Buckets != nil:
			resources.Buckets = convertBuckets(acc.Resources.Buckets)
		case resources.Catalogs != nil || resources.Credentials != nil:
			// Catalog and credential privileges carry no bucket scope.
			resources.Buckets = make([]api.Bucket, 0)
		default:
			continue
		}
		result[i].Resources = resources
	}
	return result
}

func copyScopeResources(scopes []providerschema.ScopeResource) []providerschema.ScopeResource {
	result := make([]providerschema.ScopeResource, len(scopes))
	for s, scope := range scopes {
		result[s].Name = scope.Name
		if scope.Collections != nil {
			result[s].Collections = make([]types.String, len(scope.Collections))
			copy(result[s].Collections, scope.Collections)
		}
	}
	return result
}

func copyStrings(values []types.String) []types.String {
	if values == nil {
		return nil
	}
	result := make([]types.String, len(values))
	copy(result, values)
	return result
}

func copyBucketResources(buckets []providerschema.BucketResource) []providerschema.BucketResource {
	result := make([]providerschema.BucketResource, len(buckets))
	for k, bucket := range buckets {
		result[k].Name = bucket.Name
		if bucket.Scopes != nil {
			result[k].Scopes = copyScopeResources(bucket.Scopes)
		}
	}
	return result
}

// mapAccessFromAPI converts the API Access slice to the terraform schema Access slice.
func mapAccessFromAPI(apiAccess []api.Access) []providerschema.Access {
	access := make([]providerschema.Access, len(apiAccess))
	for i, acc := range apiAccess {
		access[i] = providerschema.Access{Privileges: make([]types.String, len(acc.Privileges))}
		for j, permission := range acc.Privileges {
			access[i].Privileges[j] = types.StringValue(permission)
		}
		access[i].Resources = providerschema.MapResourcesFromAPI(acc.Resources)
	}
	return access
}

// readAccess picks the access value Read stores. The API regroups access on
// read: it sorts entries, merges entries on the same resource and splits an
// entry with several buckets (AV-140027, AV-141825). So when the API grants
// exactly what state grants, state is kept as written.
//
// On import there is no state. The API shows a "*" bucket both for privileges
// granted on every bucket and for cluster-only privileges, which take no
// resources. clusterOnly names the latter, and their "*" is dropped so a config
// that omits resources matches (AV-141827).
func readAccess(apiAccess, stateAccess []providerschema.Access, clusterOnly map[string]bool) []providerschema.Access {
	if stateAccess == nil {
		result := make([]providerschema.Access, len(apiAccess))
		for i, entry := range apiAccess {
			dropWildcard := isWildcardOnlyResourcesSchema(entry.Resources)
			for _, p := range entry.Privileges {
				dropWildcard = dropWildcard && clusterOnly[p.ValueString()]
			}
			if dropWildcard {
				entry.Resources = nil
			}
			result[i] = entry
		}
		return result
	}
	if maps.Equal(accessGrants(apiAccess), accessGrants(stateAccess)) {
		return mapAccessFromSlice(stateAccess)
	}
	return reconcileAccess(apiAccess, stateAccess)
}

// grant is one privilege on one keyspace. An empty scope or collection means
// everything at that level.
type grant struct{ privilege, bucket, scope, collection, catalog, credential string }

// accessGrants flattens access into one grant per privilege and keyspace,
// however the entries group them. Omitted resources or no buckets mean every
// bucket, the same as a lone "*" bucket, as the API treats them.
func accessGrants(access []providerschema.Access) map[grant]struct{} {
	grants := make(map[grant]struct{})
	for _, entry := range access {
		var keyspaces []grant
		switch {
		case entry.Resources != nil && len(entry.Resources.Catalogs)+len(entry.Resources.Credentials) > 0:
			for _, c := range entry.Resources.Catalogs {
				keyspaces = append(keyspaces, grant{catalog: c.ValueString()})
			}
			for _, c := range entry.Resources.Credentials {
				keyspaces = append(keyspaces, grant{credential: c.ValueString()})
			}
		case entry.Resources == nil || len(entry.Resources.Buckets) == 0:
			keyspaces = []grant{{bucket: "*"}}
		default:
			for _, bucket := range entry.Resources.Buckets {
				b := bucket.Name.ValueString()
				if len(bucket.Scopes) == 0 {
					keyspaces = append(keyspaces, grant{bucket: b})
				}
				for _, scope := range bucket.Scopes {
					sc := scope.Name.ValueString()
					if len(scope.Collections) == 0 {
						keyspaces = append(keyspaces, grant{bucket: b, scope: sc})
					}
					for _, c := range scope.Collections {
						keyspaces = append(keyspaces, grant{bucket: b, scope: sc, collection: c.ValueString()})
					}
				}
			}
		}
		for _, p := range entry.Privileges {
			for _, g := range keyspaces {
				g.privilege = p.ValueString()
				grants[g] = struct{}{}
			}
		}
	}
	return grants
}

// reconcileAccess merges the API response access with the prior state so
// Terraform does not report a diff for a logically unchanged role.
//
// access and its nested resources are List attributes, so element order is
// significant and the API does not guarantee it echoes back the order it was
// sent. Entries are therefore paired with prior state by privilege set and
// emitted in state order. A nil prior state means there is nothing to align to,
// as on import.
func reconcileAccess(apiAccess, stateAccess []providerschema.Access) []providerschema.Access {
	return reorderToState(apiAccess, stateAccess,
		func(entry providerschema.Access) string { return privilegesKey(entry.Privileges) },
		mergeAccessEntry)
}

// mergeAccessEntry combines a matched API and prior state access entry, keeping
// the state's ordering and its choice to omit the resources block.
func mergeAccessEntry(apiEntry, stateEntry providerschema.Access) providerschema.Access {
	merged := apiEntry

	// Both slices hold the same privileges by construction, so adopting the
	// state ordering keeps element order stable across reads.
	if len(stateEntry.Privileges) == len(apiEntry.Privileges) {
		merged.Privileges = stateEntry.Privileges
	}

	switch {
	case stateEntry.Resources == nil && isWildcardOnlyResourcesSchema(apiEntry.Resources):
		// For global privileges the V4 API returns an implicit wildcard bucket
		// even when the user omitted resources. Keep nil to suppress the diff.
		merged.Resources = nil
	case stateEntry.Resources != nil && apiEntry.Resources != nil:
		buckets := reconcileBuckets(apiEntry.Resources.Buckets, stateEntry.Resources.Buckets)
		if stateEntry.Resources.Buckets == nil && (len(buckets) == 0 || isWildcardOnlyBuckets(buckets)) {
			// The API returns an empty bucket list for catalog and credential grants,
			// and an implicit wildcard bucket for global privileges. Keep the
			// configured null so refresh does not report a diff.
			buckets = nil
		}
		merged.Resources = &providerschema.Resources{
			Buckets:     buckets,
			Catalogs:    reconcileOptionalStrings(apiEntry.Resources.Catalogs, stateEntry.Resources.Catalogs),
			Credentials: reconcileOptionalStrings(apiEntry.Resources.Credentials, stateEntry.Resources.Credentials),
		}
	}

	return merged
}

func reconcileBuckets(apiBuckets, stateBuckets []providerschema.BucketResource) []providerschema.BucketResource {
	return reorderToState(apiBuckets, stateBuckets,
		func(bucket providerschema.BucketResource) string { return bucket.Name.ValueString() },
		func(apiBucket, stateBucket providerschema.BucketResource) providerschema.BucketResource {
			apiBucket.Scopes = reconcileScopes(apiBucket.Scopes, stateBucket.Scopes)
			return apiBucket
		})
}

func reconcileScopes(apiScopes, stateScopes []providerschema.ScopeResource) []providerschema.ScopeResource {
	return reorderToState(apiScopes, stateScopes,
		func(scope providerschema.ScopeResource) string { return scope.Name.ValueString() },
		func(apiScope, stateScope providerschema.ScopeResource) providerschema.ScopeResource {
			apiScope.Collections = reconcileCollections(apiScope.Collections, stateScope.Collections)
			return apiScope
		})
}

func reconcileCollections(apiCollections, stateCollections []types.String) []types.String {
	return reconcileStrings(apiCollections, stateCollections)
}

// reconcileOptionalStrings is reconcileStrings for lists the API omits when empty.
// An explicitly empty list in state is kept, so `catalogs = []` does not read back
// as null and produce a diff on every refresh.
func reconcileOptionalStrings(apiValues, stateValues []types.String) []types.String {
	if len(apiValues) == 0 && stateValues != nil && len(stateValues) == 0 {
		return stateValues
	}
	return reconcileStrings(apiValues, stateValues)
}

// reconcileStrings returns the API strings in prior state order.
func reconcileStrings(apiValues, stateValues []types.String) []types.String {
	return reorderToState(apiValues, stateValues,
		types.String.ValueString,
		func(apiValue, _ types.String) types.String { return apiValue })
}

// reorderToState returns the API elements in prior state order, pairing them by
// key and combining each matched pair with merge. Elements the API added are
// appended so the addition still surfaces as a diff; state elements absent from
// the API are dropped because they no longer exist remotely. A nil slice on
// either side is returned untouched, preserving Terraform's null/empty
// distinction. The API elements are never modified in place.
func reorderToState[T any](apiItems, stateItems []T, key func(T) string, merge func(apiItem, stateItem T) T) []T {
	if apiItems == nil || stateItems == nil {
		return apiItems
	}

	apiByKey := make(map[string][]int, len(apiItems))
	for i, item := range apiItems {
		k := key(item)
		apiByKey[k] = append(apiByKey[k], i)
	}

	consumed := make([]bool, len(apiItems))
	result := make([]T, 0, len(apiItems))

	for _, stateItem := range stateItems {
		k := key(stateItem)
		candidates := apiByKey[k]
		if len(candidates) == 0 {
			continue
		}

		// Pop the first unconsumed match so duplicate keys pair up one at a time.
		i := candidates[0]
		apiByKey[k] = candidates[1:]
		consumed[i] = true
		result = append(result, merge(apiItems[i], stateItem))
	}

	for i, item := range apiItems {
		if !consumed[i] {
			result = append(result, item)
		}
	}

	return result
}

// isWildcardOnlyResourcesSchema returns true when the resources contain only
// a single wildcard ("*") bucket with no scopes.
func isWildcardOnlyResourcesSchema(res *providerschema.Resources) bool {
	if res == nil || len(res.Catalogs) > 0 || len(res.Credentials) > 0 {
		return false
	}
	return isWildcardOnlyBuckets(res.Buckets)
}

// isWildcardOnlyBuckets returns true when buckets holds only a single wildcard
// ("*") bucket with no scopes.
func isWildcardOnlyBuckets(buckets []providerschema.BucketResource) bool {
	if len(buckets) != 1 {
		return false
	}
	return buckets[0].Name.ValueString() == "*" && len(buckets[0].Scopes) == 0
}

// privilegesKey builds a deterministic string from a set of privilege values
// for use as a map key.
func privilegesKey(privs []types.String) string {
	sorted := make([]string, len(privs))
	for i, p := range privs {
		sorted[i] = p.ValueString()
	}
	// Sort for deterministic matching regardless of API ordering.
	sort.Strings(sorted)
	return strings.Join(sorted, "\x00")
}

// mapAccessFromSlice creates a copy of the terraform schema Access slice for state storage.
func mapAccessFromSlice(access []providerschema.Access) []providerschema.Access {
	result := make([]providerschema.Access, len(access))
	for i, acc := range access {
		result[i] = providerschema.Access{Privileges: make([]types.String, len(acc.Privileges))}
		copy(result[i].Privileges, acc.Privileges)
		if acc.Resources == nil {
			continue
		}
		resources := &providerschema.Resources{
			Catalogs:    copyStrings(acc.Resources.Catalogs),
			Credentials: copyStrings(acc.Resources.Credentials),
		}
		if acc.Resources.Buckets != nil {
			resources.Buckets = copyBucketResources(acc.Resources.Buckets)
		}
		result[i].Resources = resources
	}
	return result
}
