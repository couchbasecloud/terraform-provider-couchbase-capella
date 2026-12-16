package acceptance_tests

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	replicationapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/replication"
)

// The replication tests replicate from a bucket on the global cluster to a bucket on the DM
// cluster. Each test makes its own buckets, so the tests do not change the shared fixture buckets.
//
// The tests use resource.Test, not resource.ParallelTest: the control plane runs one XDCR change
// at a time between the same two clusters.
//
// All tests use one anchor replication between the two clusters. It keeps
// the network link up for the whole run, so no test has to wait for a new link.
//
// Each test still waits until both clusters are Healthy:
//   - before it makes its buckets,
//   - after it makes its replication,
//   - after it deletes everything.
//
// A new bucket or a new replication can make a cluster busy for a short time, and the next test
// must find the clusters Healthy.

const testAccReplicationReference = "couchbase-capella_replication.replication"

// replicationImportStateVerifyIgnore lists the attributes that import cannot restore, or that can
// change between the create step and the import step.
var replicationImportStateVerifyIgnore = []string{
	"reverse_replication_id",
	"filter.expressions.skip_restream",
	"status",
	"changes_left",
	"error",
	"audit",
}

// TestAccReplicationResource creates a replication with only the required attributes, checks the
// defaults, imports it, and updates it in place.
func TestAccReplicationResource(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "id"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(testAccReplicationReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(testAccReplicationReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttrPair(testAccReplicationReference, "source_bucket", "couchbase-capella_bucket.source", "id"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "target.cluster", dmClusterId),
					resource.TestCheckResourceAttrPair(testAccReplicationReference, "target.bucket", "couchbase-capella_bucket.target", "id"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "target.type", "capella"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "direction", "oneWay"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "priority", "high"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "network_usage_limit", "0"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "forward_local_only", "false"),
					testAccCheckReplicationUnsetMemoryThrottler(testAccReplicationReference),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "reverse_replication_id"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "mappings.#"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "filter.%"),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "status"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "source_details.cluster.id", globalClusterId),
					resource.TestCheckResourceAttr(testAccReplicationReference, "source_details.bucket.name", buckets.source),
					resource.TestCheckResourceAttr(testAccReplicationReference, "target_details.cluster.id", dmClusterId),
					resource.TestCheckResourceAttr(testAccReplicationReference, "target_details.bucket.name", buckets.target),
					resource.TestCheckResourceAttr(testAccReplicationReference, "target_details.type", "capella"),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "audit.created_by"),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "audit.created_at"),
				),
			},
			testAccReplicationImportStep(),
			{
				Config: testAccReplicationConfig(buckets, replicationUpdatedSettings),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccReplicationReference, "priority", "low"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "network_usage_limit", "50"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(testAccReplicationReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(testAccReplicationReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttrPair(testAccReplicationReference, "source_bucket", "couchbase-capella_bucket.source", "id"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "target.cluster", dmClusterId),
					resource.TestCheckResourceAttrPair(testAccReplicationReference, "target.bucket", "couchbase-capella_bucket.target", "id"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "target.type", "capella"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "direction", "oneWay"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "reverse_replication_id"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "mappings.#"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "filter.%"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "source_details.bucket.name", buckets.source),
					resource.TestCheckResourceAttr(testAccReplicationReference, "target_details.bucket.name", buckets.target),
				),
			},
		},
	})
}

// TestAccReplicationResourceMappings creates a replication with scope and collection mappings,
// imports it, and removes the mappings.
func TestAccReplicationResourceMappings(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(true)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationMappings),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "mappings.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(testAccReplicationReference, "mappings.*", map[string]string{
						"source_scope":                    "sales",
						"target_scope":                    "sales",
						"collections.#":                   "1",
						"collections.0.source_collection": "orders",
						"collections.0.target_collection": "orders",
					}),
					resource.TestCheckTypeSetElemNestedAttrs(testAccReplicationReference, "mappings.*", map[string]string{
						"source_scope": "inventory",
						"target_scope": "inventory",
					}),
				),
			},
			testAccReplicationImportStep(),
			{
				Config: testAccReplicationConfig(buckets, replicationMappingsSalesOnly),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccReplicationReference, "mappings.#", "1"),
					resource.TestCheckTypeSetElemNestedAttrs(testAccReplicationReference, "mappings.*", map[string]string{
						"source_scope":                    "sales",
						"target_scope":                    "sales",
						"collections.0.source_collection": "orders",
					}),
				),
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckNoResourceAttr(testAccReplicationReference, "mappings.#"),
			},
		},
	})
}

// TestAccReplicationResourceFilter creates a replication with a full filter, imports it, keeps only
// the filter expression, and removes the filter.
func TestAccReplicationResourceFilter(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationFullFilter),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.document_exclude_options.deletion", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.document_exclude_options.expiration", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.document_exclude_options.ttl", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.document_exclude_options.binary", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.reg_ex", "REGEXP_CONTAINS(META().id, '^order')"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.skip_restream", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.apply_to_deletions", "false"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.apply_to_expirations", "false"),
				),
			},
			testAccReplicationImportStep(),
			{
				Config:      testAccReplicationConfig(buckets, replicationInvalidFilter),
				ExpectError: regexp.MustCompile(`(?s)` + terraformDiagnosticPattern("Error updating replication") + `.*` + terraformDiagnosticPattern("Validation of filter regular expression failed")),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationExpressionOnlyFilter),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "filter.document_exclude_options.%"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.reg_ex", "REGEXP_CONTAINS(META().id, '^order')"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.skip_restream", "false"),
				),
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckNoResourceAttr(testAccReplicationReference, "filter.%"),
			},
		},
	})
}

// TestAccReplicationResourceKeyFilter applies the key expression to deletions and expirations, imports,
// turns one flag off, and removes the expression, which turns the other one off.
func TestAccReplicationResourceKeyFilter(t *testing.T) {
	requireKeyFilterServerVersion(t)
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, fmt.Sprintf(replicationKeyFilter, "true")),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.document_exclude_options.deletion", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.document_exclude_options.expiration", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.reg_ex", "REGEXP_CONTAINS(META().id, '^order')"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.apply_to_deletions", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.apply_to_expirations", "true"),
				),
			},
			{
				// The data source fails while a cluster is not healthy, so it is read only after the wait above.
				Config: testAccReplicationConfig(buckets, fmt.Sprintf(replicationKeyFilter, "true")) + testAccReplicationDataSourceConfig(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccReplicationDataSourceReference, "filter.expressions.apply_to_deletions", "true"),
					resource.TestCheckResourceAttr(testAccReplicationDataSourceReference, "filter.expressions.apply_to_expirations", "true"),
					testAccCheckReplicationDataSourceMatchesResource(
						"filter.document_exclude_options.deletion",
						"filter.document_exclude_options.expiration",
						"filter.expressions.reg_ex",
						"filter.expressions.apply_to_deletions",
						"filter.expressions.apply_to_expirations",
					),
				),
			},
			testAccReplicationImportStep(),
			{
				Config: testAccReplicationConfig(buckets, fmt.Sprintf(replicationKeyFilter, "false")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.apply_to_deletions", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.expressions.apply_to_expirations", "false"),
				),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationExcludeDeletionsAndExpirations),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.document_exclude_options.deletion", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "filter.document_exclude_options.expiration", "true"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "filter.expressions.%"),
				),
			},
		},
	})
}

// TestAccReplicationResourceTwoWay changes a oneWay replication to twoWay, which replaces it, and
// checks that one delete removes both directions.
func TestAccReplicationResourceTwoWay(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy: resource.ComposeTestCheckFunc(
			testAccCheckReplicationClustersHealthy(),
			testAccCheckReplicationDestroyed(t, testAccReplicationReference),
		),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "direction", "oneWay"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "reverse_replication_id"),
				),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationTwoWay),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "direction", "twoWay"),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "reverse_replication_id"),
				),
			},
		},
	})
}

// TestAccReplicationResourceMobileSyncMode creates a replication with mobile sync on, checks that it turns
// on cross cluster versioning for both buckets, imports it, and turns mobile sync off.
func TestAccReplicationResourceMobileSyncMode(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationMobileActive),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "mobile_sync_mode", "active"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "conflict_logging.%"),
					testAccCheckReplicationBucketsECCV(t),
				),
			},
			testAccReplicationImportStep(),
			{
				Config: testAccReplicationConfig(buckets, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr(testAccReplicationReference, "mobile_sync_mode", "off"),
			},
		},
	})
}

// TestAccReplicationResourceMobileSyncModeUpdateNeedsECCV checks that an update to mobile sync fails
// while cross cluster versioning is off, because only a create turns it on.
func TestAccReplicationResourceMobileSyncModeUpdateNeedsECCV(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "mobile_sync_mode", "off"),
				),
			},
			{
				Config:      testAccReplicationConfig(buckets, replicationMobileActive),
				ExpectError: regexp.MustCompile("Error updating replication"),
			},
		},
	})
}

// TestAccReplicationResourceForwardLocalOnly creates a replication with forward_local_only on, reads it
// through the data source, imports it, and turns it off and on again. Capella does not turn on cross
// cluster versioning for it, so a replication is first created with mobile_sync_mode = "active", which
// does, and then removed. The buckets keep cross cluster versioning.
func TestAccReplicationResourceForwardLocalOnly(t *testing.T) {
	requireForwardLocalOnlyServerVersion(t)
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationMobileActive),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "mobile_sync_mode", "active"),
					testAccCheckReplicationBucketsECCV(t),
				),
			},
			{
				// Removes the replication and keeps the buckets, which keep cross cluster versioning.
				Config: testAccReplicationBucketsConfig(buckets),
				Check:  testAccCheckReplicationClustersHealthy(),
			},
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationConfig(buckets, replicationForwardLocalOnly),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "id"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "forward_local_only", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "mobile_sync_mode", "off"),
				),
			},
			{
				// The data source fails while a cluster is not healthy, so it is read only after the wait above.
				Config: testAccReplicationConfig(buckets, replicationForwardLocalOnly) + testAccReplicationDataSourceConfig(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccReplicationDataSourceReference, "forward_local_only", "true"),
					testAccCheckReplicationDataSourceMatchesResource("id", "forward_local_only", "mobile_sync_mode"),
				),
			},
			testAccReplicationImportStep(),
			{
				// Removing it from the config sets it back to the default, false.
				Config: testAccReplicationConfig(buckets, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr(testAccReplicationReference, "forward_local_only", "false"),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationForwardLocalOnly),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr(testAccReplicationReference, "forward_local_only", "true"),
			},
		},
	})
}

// TestAccReplicationResourceForwardLocalOnlyNeedsECCV checks that a create and an update with
// forward_local_only on both fail while cross cluster versioning is off on the buckets.
func TestAccReplicationResourceForwardLocalOnlyNeedsECCV(t *testing.T) {
	requireForwardLocalOnlyServerVersion(t)
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config:      testAccReplicationConfig(buckets, replicationForwardLocalOnly),
				ExpectError: replicationForwardLocalOnlyECCVError,
			},
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationConfig(buckets, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "forward_local_only", "false"),
				),
			},
			{
				Config:      testAccReplicationConfig(buckets, replicationForwardLocalOnly),
				ExpectError: replicationForwardLocalOnlyECCVError,
			},
		},
	})
}

// replicationForwardLocalOnlyECCVError matches the API's error for forward_local_only without cross
// cluster versioning on the source bucket. An update gets the v4 412 message, and a failed async create
// reports the create job's error. Terraform wraps long messages, so any white space is allowed.
var replicationForwardLocalOnlyECCVError = regexp.MustCompile(`forwardLocalOnly\s+requires\s+(cross\s+cluster\s+` +
	`versioning\s+to\s+be\s+enabled\s+on\s+the\s+source\s+bucket|source\s+bucket\s+to\s+have\s+enableCrossClusterVersioning)`)

// TestAccReplicationResourceConflictLogging creates a replication with conflict logging and every rule
// state, imports it, disables it, and removes it. It needs Couchbase Server 8.0 or later.
func TestAccReplicationResourceConflictLogging(t *testing.T) {
	requireConflictLoggingServerVersion(t)
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(true)
	buckets.log = randomStringWithPrefix("tf_acc_repl_log_")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationMobileActive+fmt.Sprintf(replicationConflictLogging, "false")),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "mobile_sync_mode", "active"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.disabled", "false"),
					resource.TestCheckResourceAttrPair(testAccReplicationReference, "conflict_logging.bucket", "couchbase-capella_bucket.log", "id"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.collection", "logs.default"),
					resource.TestCheckResourceAttrPair(testAccReplicationReference, "conflict_logging.logging_rules.inventory.bucket", "couchbase-capella_bucket.log", "id"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.logging_rules.inventory.collection", "logs.inventory"),
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "conflict_logging.logging_rules.sales.bucket"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.pause_threshold", "0"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.monitor_duration_in_seconds", "0"),
				),
			},
			testAccReplicationImportStep(),
			{
				Config: testAccReplicationConfig(buckets, replicationMobileActive+fmt.Sprintf(replicationConflictLogging, "true")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.disabled", "true"),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationMobileActive+replicationConflictLoggingDisabledEmpty),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.disabled", "true"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.bucket", ""),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.collection", ""),
				),
			},
			{
				Config: testAccReplicationConfig(buckets, replicationMobileActive),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckNoResourceAttr(testAccReplicationReference, "conflict_logging.%"),
			},
		},
	})
}

// TestAccReplicationResourceMemoryThrottler creates a replication with both memory throttler settings,
// reads them through the data source, imports it, checks that leaving them out of the config keeps the
// stored values, also when another attribute is updated, and changes them. It needs Couchbase Server 8.5
// or later.
func TestAccReplicationResourceMemoryThrottler(t *testing.T) {
	requireMemoryThrottlerServerVersion(t)
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)
	checkValues := func(throttle, chanLength string, withDataSource bool) resource.TestCheckFunc {
		checks := []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAccReplicationReference, "dcp_flow_control_throttle", throttle),
			resource.TestCheckResourceAttr(testAccReplicationReference, "component_events_chan_length", chanLength),
		}
		if withDataSource {
			checks = append(checks,
				resource.TestCheckResourceAttr(testAccReplicationDataSourceReference, "dcp_flow_control_throttle", throttle),
				resource.TestCheckResourceAttr(testAccReplicationDataSourceReference, "component_events_chan_length", chanLength),
			)
		}
		return resource.ComposeAggregateTestCheckFunc(checks...)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, fmt.Sprintf(replicationMemoryThrottler, 50, 5000)),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					checkValues("50", "5000", false),
				),
			},
			{
				// The data source fails while a cluster is not healthy, so it is read only after the wait above.
				Config: testAccReplicationConfig(buckets, fmt.Sprintf(replicationMemoryThrottler, 50, 5000)) +
					testAccReplicationDataSourceConfig(),
				Check: checkValues("50", "5000", true),
			},
			testAccReplicationImportStep(),
			{
				// Values that are not set keep the ones in state, so there is nothing to change.
				Config: testAccReplicationConfig(buckets, "") + testAccReplicationDataSourceConfig(),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: checkValues("50", "5000", true),
			},
			{
				// An update that leaves both out keeps the stored values.
				Config: testAccReplicationConfig(buckets, "  priority = \"low\"") + testAccReplicationDataSourceConfig(),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testAccReplicationReference, "priority", "low"),
					checkValues("50", "5000", true),
				),
			},
			{
				Config: testAccReplicationConfig(buckets, fmt.Sprintf(replicationMemoryThrottler, 100, 10000)) +
					testAccReplicationDataSourceConfig(),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: checkValues("100", "10000", true),
			},
		},
	})
}

// TestAccReplicationResourceConflictLoggingPause sets the conflict pause values, reads them through the
// data source, imports, and checks that the stored values are kept when the config leaves them out, and
// reset to 0 when conflict_logging is removed and added back without them. It then turns pausing back on, and
// off with 0 and 0.
// It needs Couchbase Server 8.0.3 or later.
func TestAccReplicationResourceConflictLoggingPause(t *testing.T) {
	requireConflictLoggingPauseServerVersion(t)
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(true)
	buckets.log = randomStringWithPrefix("tf_acc_repl_log_")
	config := func(conflictLogging string) string {
		return testAccReplicationConfig(buckets, replicationMobileActive+conflictLogging)
	}
	withDataSource := func(conflictLogging string) string {
		return config(conflictLogging) + testAccReplicationDataSourceConfig()
	}
	checkPause := func(threshold, duration string) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.pause_threshold", threshold),
			resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.monitor_duration_in_seconds", duration),
			resource.TestCheckResourceAttr(testAccReplicationDataSourceReference, "conflict_logging.pause_threshold", threshold),
			resource.TestCheckResourceAttr(testAccReplicationDataSourceReference, "conflict_logging.monitor_duration_in_seconds", duration),
		)
	}
	expectUpdate := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionUpdate),
		},
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: config(fmt.Sprintf(replicationConflictLoggingPause, 1000, 60)),
				Check: resource.ComposeAggregateTestCheckFunc(
					// A create can leave both clusters in the Peering state. Wait before the post-apply refresh.
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.disabled", "false"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.pause_threshold", "1000"),
					resource.TestCheckResourceAttr(testAccReplicationReference, "conflict_logging.monitor_duration_in_seconds", "60"),
				),
			},
			{
				// The data source fails while a cluster is not healthy, so it is read only after the wait above.
				Config: withDataSource(fmt.Sprintf(replicationConflictLoggingPause, 1000, 60)),
				Check:  checkPause("1000", "60"),
			},
			testAccReplicationImportStep(),
			{
				// Values that are not set keep the ones in state, so there is nothing to change.
				Config: withDataSource(fmt.Sprintf(replicationConflictLogging, "false")),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: checkPause("1000", "60"),
			},
			{
				// Removing conflict_logging clears the configuration, and the API resets the pause values.
				Config:           withDataSource(""),
				ConfigPlanChecks: expectUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(testAccReplicationReference, "conflict_logging.%"),
					resource.TestCheckNoResourceAttr(testAccReplicationDataSourceReference, "conflict_logging.%"),
				),
			},
			{
				// Added back without pause values, the block reads the 0 and 0 the API reset them to.
				Config:           withDataSource(fmt.Sprintf(replicationConflictLogging, "false")),
				ConfigPlanChecks: expectUpdate,
				Check:            checkPause("0", "0"),
			},
			{
				Config:           withDataSource(fmt.Sprintf(replicationConflictLoggingPause, 1000, 60)),
				ConfigPlanChecks: expectUpdate,
				Check:            checkPause("1000", "60"),
			},
			{
				Config:           withDataSource(fmt.Sprintf(replicationConflictLoggingPause, 0, 0)),
				ConfigPlanChecks: expectUpdate,
				Check:            checkPause("0", "0"),
			},
		},
	})
}

// TestAccReplicationResourceInvalidConfig checks the plan-time validation. It makes no API call.
func TestAccReplicationResourceInvalidConfig(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      testAccReplicationPlanOnlyConfig(replicationExternalTwoWay),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("must be oneWay"),
			},
			{
				Config:      testAccReplicationPlanOnlyConfig(replicationBucketNameAsId),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile("source_bucket must be a bucket ID"),
			},
			{
				Config:   testAccReplicationPlanOnlyConfig(replicationConflictLoggingHalfRule),
				PlanOnly: true,
				// Terraform wraps long error messages, so the pattern allows any white space between the words.
				ExpectError: regexp.MustCompile(`must\s+set\s+both\s+bucket\s+and\s+collection,\s+or\s+neither`),
			},
			{
				Config:      testAccReplicationPlanOnlyConfig(replicationForwardLocalOnlyWithMobile),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`forward_local_only\s+=\s+true\s+cannot\s+be\s+used\s+with\s+mobile_sync_mode\s+=\s+"active"`),
			},
			{
				Config:      testAccReplicationPlanOnlyConfig(replicationKeyFilterWithoutDeletion),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`apply_to_deletions\s+=\s+true\s+needs\s+filter.document_exclude_options.deletion\s+=\s+true`),
			},
			{
				Config:      testAccReplicationPlanOnlyConfig(replicationConflictLoggingPauseHalf),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must\s+both\s+be\s+0,\s+or\s+both\s+be\s+greater\s+than\s+0`),
			},
			{
				Config:      testAccReplicationPlanOnlyConfig(fmt.Sprintf(replicationMemoryThrottlerPlanOnly, 4, 5000)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must\s+be\s+between\s+5\s+and\s+100,\s+got:\s+4`),
			},
			{
				Config:      testAccReplicationPlanOnlyConfig(fmt.Sprintf(replicationMemoryThrottlerPlanOnly, 50, 10001)),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must\s+be\s+between\s+1000\s+and\s+10000,\s+got:\s+10001`),
			},
			{
				Config:      testAccReplicationPlanOnlyConfig(replicationNetworkUsageLimitAboveMax),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must\s+be\s+between\s+0\s+and\s+1000000,\s+got:\s+1000001`),
			},
			{
				Config:      testAccReplicationPlanOnlyConfig(replicationNetworkUsageLimitNegative),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must\s+be\s+between\s+0\s+and\s+1000000,\s+got:\s+-1`),
			},
		},
	})
}

func TestAccReplicationResourceReplaceTarget(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)
	target2 := testAccReplicationSecondTargetBucketConfig(randomStringWithPrefix("tf_acc_repl_tgt2_"))
	var oldId string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets) + target2,
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, "") + target2,
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckReplicationClustersHealthy(),
					testAccCheckReplicationCaptureId(&oldId),
				),
			},
			{
				Config: testAccReplicationBucketsConfig(buckets) + target2 +
					testAccReplicationResourceConfig("replication", "couchbase-capella_bucket.target2", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttrPair(testAccReplicationReference, "target.bucket", "couchbase-capella_bucket.target2", "id"),
					resource.TestCheckResourceAttrPair(testAccReplicationReference, "target_details.bucket.name", "couchbase-capella_bucket.target2", "name"),
					testAccCheckReplicationIdChanged(&oldId),
					testAccCheckReplicationGone(t, &oldId),
				),
			},
		},
	})
}

func TestAccReplicationResourceDuplicate(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				Check:  testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, "") +
					testAccReplicationResourceConfig("duplicate", "couchbase-capella_bucket.target", "  depends_on = [couchbase-capella_replication.replication]\n"),
				ExpectError: regexp.MustCompile(`(?s)already\s+exists.*terraform\s+import`),
			},
			{
				Config:   testAccReplicationConfig(buckets, ""),
				PlanOnly: true,
			},
		},
	})
}

func TestAccReplicationResourceDeletedOutsideTerraform(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckReplicationClustersHealthy(),
					testAccCheckReplicationCaptureId(&id),
				),
			},
			{
				PreConfig:          testAccDeleteReplicationOutsideTerraform(t, &id),
				Config:             testAccReplicationConfig(buckets, ""),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionCreate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "id"),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "status"),
				),
			},
		},
	})
}

func TestAccReplicationResourceCreateFailure(t *testing.T) {
	requireReplicationAnchor(t)
	buckets := newReplicationTestBuckets(false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckReplicationClustersHealthy(),
		Steps: []resource.TestStep{
			{
				PreConfig: testAccPreConfigWaitForReplicationClusters(t),
				Config:    testAccReplicationBucketsConfig(buckets),
				Check:     testAccCheckReplicationClustersHealthy(),
			},
			{
				Config:      testAccReplicationConfig(buckets, replicationInvalidFilter),
				ExpectError: regexp.MustCompile(`(?s)` + terraformDiagnosticPattern("Error creating replication") + `.*` + terraformDiagnosticPattern("Validation of filter regular expression failed")),
			},
			{
				Config: testAccReplicationConfig(buckets, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(testAccReplicationReference, plancheck.ResourceActionCreate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckReplicationClustersHealthy(),
					resource.TestCheckResourceAttrSet(testAccReplicationReference, "id"),
				),
			},
		},
	})
}

func TestAccReplicationResourceImportNotFound(t *testing.T) {
	missingId := base64.StdEncoding.EncodeToString([]byte("00000000000000000000000000000000/tf_acc_missing/tf_acc_missing"))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				PreConfig:     testAccPreConfigWaitForReplicationClusters(t),
				Config:        testAccReplicationPlanOnlyConfig(replicationBucketIds),
				ResourceName:  testAccReplicationReference,
				ImportState:   true,
				ImportStateId: fmt.Sprintf("id=%s,cluster_id=%s,project_id=%s,organization_id=%s", missingId, globalClusterId, globalProjectId, globalOrgId),
				ExpectError:   regexp.MustCompile(`(?s)` + terraformDiagnosticPattern("Cannot import non-existent remote object")),
			},
			{
				Config:        testAccReplicationPlanOnlyConfig(replicationBucketIds),
				ResourceName:  testAccReplicationReference,
				ImportState:   true,
				ImportStateId: fmt.Sprintf("id=%s,cluster_id=%s", missingId, globalClusterId),
				ExpectError:   regexp.MustCompile(`(?s)` + terraformDiagnosticPattern("terraform import parameters did not match those expected for the resource")),
			},
		},
	})
}

// testAccReplicationImportStep imports the replication and compares the result with the state.
func testAccReplicationImportStep() resource.TestStep {
	return resource.TestStep{
		ResourceName:            testAccReplicationReference,
		ImportState:             true,
		ImportStateIdFunc:       generateReplicationImportIdForResource(testAccReplicationReference),
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: replicationImportStateVerifyIgnore,
	}
}

// testAccCheckReplicationClustersHealthy waits until both clusters are Healthy. It is for Check and
// CheckDestroy, which take a function that returns an error. For PreConfig, use
// testAccPreConfigWaitForReplicationClusters.
func testAccCheckReplicationClustersHealthy() resource.TestCheckFunc {
	return func(*terraform.State) error {
		return waitForReplicationClusters()
	}
}

// testAccPreConfigWaitForReplicationClusters is the same wait for PreConfig. PreConfig takes a
// function with no return value, so this one stops the test with t.Fatalf when the wait fails.
func testAccPreConfigWaitForReplicationClusters(t *testing.T) func() {
	return func() {
		if err := waitForReplicationClusters(); err != nil {
			t.Fatalf("waiting for the replication clusters: %v", err)
		}
	}
}

// requireMemoryThrottlerServerVersion skips a test below Couchbase Server 8.5, which the memory
// throttler settings need.
func requireMemoryThrottlerServerVersion(t *testing.T) {
	t.Helper()
	if !hasMemoryThrottler() {
		t.Skipf("the memory throttler settings need Couchbase Server 8.5 or later, and TF_VAR_server_version is %q", globalServerVersion)
	}
}

// hasMemoryThrottler reports whether the clusters are on Couchbase Server 8.5 or later.
func hasMemoryThrottler() bool {
	majorText, minorText, _ := strings.Cut(globalServerVersion, ".")
	major, majorErr := strconv.Atoi(majorText)
	minor, minorErr := strconv.Atoi(minorText)
	return majorErr == nil && minorErr == nil && (major > 8 || (major == 8 && minor >= 5))
}

// testAccCheckReplicationUnsetMemoryThrottler checks a replication that never set the memory throttler
// settings. Couchbase Server 8.5 and later return values for them, and older versions do not have them.
func testAccCheckReplicationUnsetMemoryThrottler(reference string) resource.TestCheckFunc {
	if !hasMemoryThrottler() {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckNoResourceAttr(reference, "dcp_flow_control_throttle"),
			resource.TestCheckNoResourceAttr(reference, "component_events_chan_length"),
		)
	}
	return resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttrSet(reference, "dcp_flow_control_throttle"),
		resource.TestCheckResourceAttrSet(reference, "component_events_chan_length"),
	)
}

// requireConflictLoggingServerVersion skips the test when the clusters are older than Couchbase Server 8.0.
func requireConflictLoggingServerVersion(t *testing.T) {
	t.Helper()
	major, _, _ := strings.Cut(globalServerVersion, ".")
	if version, err := strconv.Atoi(major); err != nil || version < 8 {
		t.Skipf("conflict logging needs Couchbase Server 8.0 or later, and TF_VAR_server_version is %q", globalServerVersion)
	}
}

// requireKeyFilterServerVersion skips a test below Couchbase Server 7.6. The key filter flags need 7.6.10
// or a later 7.6 release, or 8.0.1 or later, but TF_VAR_server_version has no patch level, so an older 7.6
// or 8.0 cluster fails the test instead of skipping it.
func requireKeyFilterServerVersion(t *testing.T) {
	t.Helper()
	version, err := strconv.ParseFloat(globalServerVersion, 64)
	if err != nil || version < 7.6 {
		t.Skipf("the key filter flags need Couchbase Server 7.6.10 or later, and TF_VAR_server_version is %q", globalServerVersion)
	}
}

// requireConflictLoggingPauseServerVersion skips a test below Couchbase Server 8.0. The pause values
// need 8.0.3 or later, but TF_VAR_server_version has no patch level, so an 8.0 cluster older than
// 8.0.3 fails the test instead of skipping it.
func requireConflictLoggingPauseServerVersion(t *testing.T) {
	t.Helper()
	major, _, _ := strings.Cut(globalServerVersion, ".")
	if version, err := strconv.Atoi(major); err != nil || version < 8 {
		t.Skipf("conflict logging pause needs Couchbase Server 8.0.3 or later, and TF_VAR_server_version is %q", globalServerVersion)
	}
}

// requireForwardLocalOnlyServerVersion skips a test below Couchbase Server 8.0. forward_local_only needs
// 8.0.3 or later, but TF_VAR_server_version has no patch level, so an 8.0 cluster older than 8.0.3
// fails the test instead of skipping it.
func requireForwardLocalOnlyServerVersion(t *testing.T) {
	t.Helper()
	major, _, _ := strings.Cut(globalServerVersion, ".")
	if version, err := strconv.Atoi(major); err != nil || version < 8 {
		t.Skipf("forward_local_only needs Couchbase Server 8.0.3 or later, and TF_VAR_server_version is %q", globalServerVersion)
	}
}

// testAccCheckReplicationBucketsECCV checks that cross cluster versioning is on for the source and target buckets.
func testAccCheckReplicationBucketsECCV(t *testing.T) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		data := newTestClient(t)
		for _, resourceReference := range []string{"couchbase-capella_bucket.source", "couchbase-capella_bucket.target"} {
			bucket, ok := state.RootModule().Resources[resourceReference]
			if !ok {
				return fmt.Errorf("resource %q not found in the state", resourceReference)
			}
			attrs := bucket.Primary.Attributes

			cfg := api.EndpointCfg{
				Url: fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/buckets/%s",
					globalHost, attrs["organization_id"], attrs["project_id"], attrs["cluster_id"], attrs["id"]),
				Method:        http.MethodGet,
				SuccessStatus: http.StatusOK,
			}
			response, err := data.ClientV1.ExecuteWithRetry(context.Background(), cfg, nil, globalToken, nil)
			if err != nil {
				return fmt.Errorf("getting bucket %s: %w", attrs["name"], err)
			}

			var got struct {
				EnableCrossClusterVersioning bool `json:"enableCrossClusterVersioning"`
			}
			if err = json.Unmarshal(response.Body, &got); err != nil {
				return err
			}
			if !got.EnableCrossClusterVersioning {
				return fmt.Errorf("cross cluster versioning is off for bucket %s", attrs["name"])
			}
		}
		return nil
	}
}

// testAccCheckReplicationDestroyed checks that both legs are gone after destroy. One DELETE on
// the forward leg removes both legs of a twoWay replication.
func testAccCheckReplicationDestroyed(t *testing.T, resourceReference string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		replication, ok := state.RootModule().Resources[resourceReference]
		if !ok {
			return fmt.Errorf("resource %q not found in the state captured before destroy", resourceReference)
		}
		attrs := replication.Primary.Attributes

		legs := map[string]string{attrs["cluster_id"]: attrs["id"]}
		if attrs["reverse_replication_id"] != "" {
			legs[attrs["target.cluster"]] = attrs["reverse_replication_id"]
		}

		data := newTestClient(t)
		for clusterId, replicationId := range legs {
			cfg := api.EndpointCfg{
				Url:           replicationapi.ReplicationURL(globalHost, attrs["organization_id"], attrs["project_id"], clusterId, replicationId),
				Method:        http.MethodGet,
				SuccessStatus: http.StatusOK,
			}
			_, err := data.ClientV1.ExecuteWithRetry(context.Background(), cfg, nil, globalToken, nil)
			if err == nil {
				return fmt.Errorf("replication %s on cluster %s still exists after destroy", replicationId, clusterId)
			}
			if resourceNotFound, errString := api.CheckResourceNotFoundError(err); !resourceNotFound {
				return fmt.Errorf("could not confirm replication %s was destroyed: %s", replicationId, errString)
			}
		}
		return nil
	}
}

// generateReplicationImportIdForResource builds the import ID from the state of the created replication.
func generateReplicationImportIdForResource(resourceReference string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		var rawState map[string]string
		for _, m := range state.Modules {
			if len(m.Resources) > 0 {
				if v, ok := m.Resources[resourceReference]; ok {
					rawState = v.Primary.Attributes
				}
			}
		}
		return fmt.Sprintf(
			"id=%s,cluster_id=%s,project_id=%s,organization_id=%s",
			rawState["id"], rawState["cluster_id"], rawState["project_id"], rawState["organization_id"],
		), nil
	}
}

// replicationTestBuckets holds the names of a test's buckets.
// withScopes indicates whether to include scopes and collections.
// log, when set, is the name of a conflict log bucket on the source cluster.
type replicationTestBuckets struct {
	source     string
	target     string
	log        string
	withScopes bool
}

// newReplicationTestBuckets returns random names for a test's two buckets. Set withScopes for a test
// that needs the scopes and the collection of the mappings test.
func newReplicationTestBuckets(withScopes bool) replicationTestBuckets {
	return replicationTestBuckets{
		source:     randomStringWithPrefix("tf_acc_repl_src_"),
		target:     randomStringWithPrefix("tf_acc_repl_tgt_"),
		withScopes: withScopes,
	}
}

// testAccReplicationBucketsConfig makes a source bucket on the global cluster and a target bucket
// on the DM cluster, with the same settings, and their scopes when the test needs them.
func testAccReplicationBucketsConfig(buckets replicationTestBuckets) string {
	config := fmt.Sprintf(`
%[1]s

resource "couchbase-capella_bucket" "source" {
  organization_id            = "%[2]s"
  project_id                 = "%[3]s"
  cluster_id                 = "%[4]s"
  name                       = "%[6]s"
  storage_backend            = "couchstore"
  memory_allocation_in_mb    = 100
  bucket_conflict_resolution = "seqno"
}

resource "couchbase-capella_bucket" "target" {
  organization_id            = "%[2]s"
  project_id                 = "%[3]s"
  cluster_id                 = "%[5]s"
  name                       = "%[7]s"
  storage_backend            = "couchstore"
  memory_allocation_in_mb    = 100
  bucket_conflict_resolution = "seqno"
}
`, globalProviderBlock, globalOrgId, globalProjectId, globalClusterId, dmClusterId, buckets.source, buckets.target)

	if buckets.withScopes {
		config += testAccReplicationScopesAndCollectionsConfig()
	}
	if buckets.log != "" {
		config += testAccReplicationLogBucketConfig(buckets.log)
	}
	return config
}

// testAccReplicationLogBucketConfig makes a conflict log bucket on the source cluster, with a "logs"
// scope and two collections. A oneWay replication logs on the source cluster only.
func testAccReplicationLogBucketConfig(name string) string {
	return fmt.Sprintf(`
resource "couchbase-capella_bucket" "log" {
  organization_id            = "%[1]s"
  project_id                 = "%[2]s"
  cluster_id                 = "%[3]s"
  name                       = "%[4]s"
  storage_backend            = "couchstore"
  memory_allocation_in_mb    = 100
  bucket_conflict_resolution = "seqno"
}

resource "couchbase-capella_scope" "log_logs" {
  organization_id = couchbase-capella_bucket.log.organization_id
  project_id      = couchbase-capella_bucket.log.project_id
  cluster_id      = couchbase-capella_bucket.log.cluster_id
  bucket_id       = couchbase-capella_bucket.log.id
  scope_name      = "logs"
}

resource "couchbase-capella_collection" "log_default" {
  organization_id = couchbase-capella_scope.log_logs.organization_id
  project_id      = couchbase-capella_scope.log_logs.project_id
  cluster_id      = couchbase-capella_scope.log_logs.cluster_id
  bucket_id       = couchbase-capella_scope.log_logs.bucket_id
  scope_name      = couchbase-capella_scope.log_logs.scope_name
  collection_name = "default"
}

resource "couchbase-capella_collection" "log_inventory" {
  organization_id = couchbase-capella_scope.log_logs.organization_id
  project_id      = couchbase-capella_scope.log_logs.project_id
  cluster_id      = couchbase-capella_scope.log_logs.cluster_id
  bucket_id       = couchbase-capella_scope.log_logs.bucket_id
  scope_name      = couchbase-capella_scope.log_logs.scope_name
  collection_name = "inventory"
}
`, globalOrgId, globalProjectId, globalClusterId, name)
}

// testAccReplicationConfig is testAccReplicationBucketsConfig plus the replication.
func testAccReplicationConfig(buckets replicationTestBuckets, settings string) string {
	return testAccReplicationBucketsConfig(buckets) + testAccReplicationResourceConfig("replication", "couchbase-capella_bucket.target", settings)
}

func testAccReplicationResourceConfig(name, targetBucket, settings string) string {
	return fmt.Sprintf(`
resource "couchbase-capella_replication" "%[6]s" {
  organization_id = "%[1]s"
  project_id      = "%[2]s"
  cluster_id      = "%[3]s"
  source_bucket   = couchbase-capella_bucket.source.id

  target = {
    cluster = "%[4]s"
    bucket  = %[7]s.id
  }
%[5]s
}
`, globalOrgId, globalProjectId, globalClusterId, dmClusterId, settings, name, targetBucket)
}

func testAccReplicationSecondTargetBucketConfig(name string) string {
	return fmt.Sprintf(`
resource "couchbase-capella_bucket" "target2" {
  organization_id            = "%[1]s"
  project_id                 = "%[2]s"
  cluster_id                 = "%[3]s"
  name                       = "%[4]s"
  storage_backend            = "couchstore"
  memory_allocation_in_mb    = 100
  bucket_conflict_resolution = "seqno"
}
`, globalOrgId, globalProjectId, dmClusterId, name)
}

func testAccCheckReplicationCaptureId(id *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		replication, ok := state.RootModule().Resources[testAccReplicationReference]
		if !ok {
			return fmt.Errorf("resource %q not found in the state", testAccReplicationReference)
		}
		*id = replication.Primary.Attributes["id"]
		return nil
	}
}

func testAccCheckReplicationIdChanged(oldId *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		replication, ok := state.RootModule().Resources[testAccReplicationReference]
		if !ok {
			return fmt.Errorf("resource %q not found in the state", testAccReplicationReference)
		}
		if replication.Primary.Attributes["id"] == *oldId {
			return fmt.Errorf("replication ID %s did not change after the replace", *oldId)
		}
		return nil
	}
}

func testAccCheckReplicationGone(t *testing.T, id *string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		cfg := api.EndpointCfg{
			Url:           replicationapi.ReplicationURL(globalHost, globalOrgId, globalProjectId, globalClusterId, *id),
			Method:        http.MethodGet,
			SuccessStatus: http.StatusOK,
		}
		_, err := newTestClient(t).ClientV1.ExecuteWithRetry(context.Background(), cfg, nil, globalToken, nil)
		if err == nil {
			return fmt.Errorf("replication %s still exists", *id)
		}
		if notFound, errString := api.CheckResourceNotFoundError(err); !notFound {
			return fmt.Errorf("could not confirm replication %s was deleted: %s", *id, errString)
		}
		return nil
	}
}

func testAccDeleteReplicationOutsideTerraform(t *testing.T, id *string) func() {
	return func() {
		url := replicationapi.ReplicationURL(globalHost, globalOrgId, globalProjectId, globalClusterId, *id)
		if err := deleteReplicationAnchorResource(context.Background(), newTestClient(t).ClientV1, url); err != nil {
			t.Fatalf("deleting replication %s: %s", *id, api.ParseError(err))
		}
	}
}

// testAccReplicationScopesAndCollectionsConfig makes the scopes and the collections for the replication test.
func testAccReplicationScopesAndCollectionsConfig() string {
	var config string
	for _, side := range []string{"source", "target"} {
		config += fmt.Sprintf(`
resource "couchbase-capella_scope" "%[1]s_sales" {
  organization_id = couchbase-capella_bucket.%[1]s.organization_id
  project_id      = couchbase-capella_bucket.%[1]s.project_id
  cluster_id      = couchbase-capella_bucket.%[1]s.cluster_id
  bucket_id       = couchbase-capella_bucket.%[1]s.id
  scope_name      = "sales"
}

resource "couchbase-capella_collection" "%[1]s_orders" {
  organization_id = couchbase-capella_scope.%[1]s_sales.organization_id
  project_id      = couchbase-capella_scope.%[1]s_sales.project_id
  cluster_id      = couchbase-capella_scope.%[1]s_sales.cluster_id
  bucket_id       = couchbase-capella_scope.%[1]s_sales.bucket_id
  scope_name      = couchbase-capella_scope.%[1]s_sales.scope_name
  collection_name = "orders"
}

resource "couchbase-capella_scope" "%[1]s_inventory" {
  organization_id = couchbase-capella_bucket.%[1]s.organization_id
  project_id      = couchbase-capella_bucket.%[1]s.project_id
  cluster_id      = couchbase-capella_bucket.%[1]s.cluster_id
  bucket_id       = couchbase-capella_bucket.%[1]s.id
  scope_name      = "inventory"
}
`, side)
	}
	return config
}

// testAccReplicationPlanOnlyConfig is a replication with no bucket resources, for the plan-only
// tests that fail before any API call. body holds the source and the target.
func testAccReplicationPlanOnlyConfig(body string) string {
	return fmt.Sprintf(`
%[1]s

resource "couchbase-capella_replication" "replication" {
  organization_id = "%[2]s"
  project_id      = "%[3]s"
  cluster_id      = "%[4]s"
%[5]s
}
`, globalProviderBlock, globalOrgId, globalProjectId, globalClusterId, body)
}

// The settings that the tests put inside the replication block and the
// bodies of the plan-only configs.
const (
	replicationUpdatedSettings = `
  priority            = "low"
  network_usage_limit = 50
`

	replicationMappings = `
  mappings = [
    {
      source_scope = "sales"
      target_scope = "sales"
      collections  = [{ source_collection = "orders", target_collection = "orders" }]
    },
    {
      source_scope = "inventory"
      target_scope = "inventory"
    },
  ]

  depends_on = [
    couchbase-capella_collection.source_orders,
    couchbase-capella_collection.target_orders,
    couchbase-capella_scope.source_inventory,
    couchbase-capella_scope.target_inventory,
  ]
`

	replicationMappingsSalesOnly = `
  mappings = [
    {
      source_scope = "sales"
      target_scope = "sales"
      collections  = [{ source_collection = "orders", target_collection = "orders" }]
    },
  ]

  depends_on = [
    couchbase-capella_collection.source_orders,
    couchbase-capella_collection.target_orders,
  ]
`

	replicationInvalidFilter = `
  filter = {
    expressions = {
      reg_ex = "REGEXP_CONTAINS(META().id"
    }
  }
`

	replicationFullFilter = `
  filter = {
    document_exclude_options = {
      deletion   = true
      expiration = true
      ttl        = true
      binary     = true
    }
    expressions = {
      reg_ex        = "REGEXP_CONTAINS(META().id, '^order')"
      skip_restream = true
    }
  }
`

	replicationExpressionOnlyFilter = `
  filter = {
    expressions = {
      reg_ex = "REGEXP_CONTAINS(META().id, '^order')"
    }
  }
`

	replicationKeyFilter = `
  filter = {
    document_exclude_options = {
      deletion   = true
      expiration = true
    }
    expressions = {
      reg_ex               = "REGEXP_CONTAINS(META().id, '^order')"
      apply_to_deletions   = true
      apply_to_expirations = %s
    }
  }
`

	replicationExcludeDeletionsAndExpirations = `
  filter = {
    document_exclude_options = {
      deletion   = true
      expiration = true
    }
  }
`

	replicationKeyFilterWithoutDeletion = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
  filter = {
    expressions = {
      reg_ex             = "REGEXP_CONTAINS(META().id, '^order')"
      apply_to_deletions = true
    }
  }
`

	replicationTwoWay = `
  direction = "twoWay"
`

	replicationExternalTwoWay = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "my-remote-reference"
    bucket  = "travel-sample"
    type    = "external"
  }
  direction = "twoWay"
`

	replicationBucketIds = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
`

	replicationBucketNameAsId = `
  source_bucket = "orders"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
`

	replicationNetworkUsageLimitAboveMax = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
  network_usage_limit = 1000001
`

	replicationMemoryThrottler = `
  dcp_flow_control_throttle    = %d
  component_events_chan_length = %d
`

	replicationMemoryThrottlerPlanOnly = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
  dcp_flow_control_throttle    = %d
  component_events_chan_length = %d
`

	replicationNetworkUsageLimitNegative = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
  network_usage_limit = -1
`

	replicationMobileActive = `
  mobile_sync_mode = "active"
`

	replicationForwardLocalOnly = `
  forward_local_only = true
`

	replicationForwardLocalOnlyWithMobile = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
  mobile_sync_mode   = "active"
  forward_local_only = true
`

	replicationConflictLogging = `
  conflict_logging = {
    disabled   = %s
    bucket     = couchbase-capella_bucket.log.id
    collection = "logs.default"

    logging_rules = {
      "inventory"    = { bucket = couchbase-capella_bucket.log.id, collection = "logs.inventory" }
      "sales"        = {}
      "sales.orders" = null
    }
  }

  depends_on = [
    couchbase-capella_collection.source_orders,
    couchbase-capella_collection.target_orders,
    couchbase-capella_scope.source_inventory,
    couchbase-capella_scope.target_inventory,
    couchbase-capella_collection.log_default,
    couchbase-capella_collection.log_inventory,
  ]
`

	replicationConflictLoggingPause = `
  conflict_logging = {
    disabled                    = false
    bucket                      = couchbase-capella_bucket.log.id
    collection                  = "logs.default"
    pause_threshold             = %d
    monitor_duration_in_seconds = %d

    logging_rules = {
      "inventory"    = { bucket = couchbase-capella_bucket.log.id, collection = "logs.inventory" }
      "sales"        = {}
      "sales.orders" = null
    }
  }

  depends_on = [
    couchbase-capella_collection.source_orders,
    couchbase-capella_collection.target_orders,
    couchbase-capella_scope.source_inventory,
    couchbase-capella_scope.target_inventory,
    couchbase-capella_collection.log_default,
    couchbase-capella_collection.log_inventory,
  ]
`

	replicationConflictLoggingPauseHalf = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
  conflict_logging = {
    disabled                    = false
    bucket                      = "bG9ncw=="
    collection                  = "logs.default"
    pause_threshold             = 1000
    monitor_duration_in_seconds = 0
  }
`

	replicationConflictLoggingDisabledEmpty = `
  conflict_logging = {
    disabled   = true
    bucket     = ""
    collection = ""
  }
`

	replicationConflictLoggingHalfRule = `
  source_bucket = "c291cmNl"
  target = {
    cluster = "ffffffff-aaaa-1414-eeee-000000000000"
    bucket  = "dGFyZ2V0"
  }
  conflict_logging = {
    disabled      = false
    bucket        = "bG9ncw=="
    collection    = "logs.default"
    logging_rules = { "inventory" = { bucket = "bG9ncw==" } }
  }
`
)
