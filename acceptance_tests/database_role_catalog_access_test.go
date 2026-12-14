package acceptance_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	clusterapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster"
)

// Coverage for external catalog and credential access on database roles (AV-147941).
//
// The catalog and credential privileges exist only on Couchbase Server 8.5+, and the
// catalogs and credentials fields are internal API fields until AV-151816 makes them
// public. Tests that send them are skipped unless ACC_RUN_AV_151816 is true and the
// cluster under test runs Couchbase Server 8.5 or later.
//
// Catalog names and credential IDs must exist on the cluster: the API rejects an
// unknown one with a bare 400, so these tests only grant the "*" catalog wildcard.

// minCatalogAccessServerVersion is the first Couchbase Server version with the
// external catalog and credential privileges.
var minCatalogAccessServerVersion = [2]int{8, 5}

var clusterServerVersion struct {
	once    sync.Once
	version string
	err     error
}

// skipUnlessCatalogAccessEnabled skips tests that need the internal catalog and
// credential fields, or a cluster older than Server 8.5. Remove the
// ACC_RUN_AV_151816 gate once AV-151816 ships; keep the version check.
func skipUnlessCatalogAccessEnabled(t *testing.T) {
	t.Helper()
	if enabled, _ := strconv.ParseBool(os.Getenv("ACC_RUN_AV_151816")); !enabled {
		t.Skip("AV-151816: catalogs and credentials are internal API fields; set ACC_RUN_AV_151816=true against a Server 8.5 cluster to run")
	}
	skipUnlessCatalogAccessServerVersion(t)
}

// skipUnlessCatalogAccessServerVersion skips the test unless the shared cluster
// runs Server 8.5 or later.
func skipUnlessCatalogAccessServerVersion(t *testing.T) {
	t.Helper()
	// The cluster may be pre-existing (TF_VAR_cluster_id), so TF_VAR_server_version
	// does not say what it runs. Ask the API instead.
	version, err := getClusterServerVersion()
	if err != nil {
		t.Fatalf("reading the cluster's Couchbase Server version: %v", err)
	}
	atLeast, err := versionAtLeast(version, minCatalogAccessServerVersion)
	if err != nil {
		t.Fatalf("parsing Couchbase Server version %q: %v", version, err)
	}
	if !atLeast {
		t.Skipf("catalog and credential privileges need Couchbase Server %d.%d or later; cluster %s runs %s",
			minCatalogAccessServerVersion[0], minCatalogAccessServerVersion[1], globalClusterId, version)
	}
}

// getClusterServerVersion returns the shared cluster's Couchbase Server version,
// fetched once per test run.
func getClusterServerVersion() (string, error) {
	clusterServerVersion.once.Do(func() {
		url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s",
			globalHost, globalOrgId, globalProjectId, globalClusterId)
		cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
		response, err := globalClient.ExecuteWithRetry(context.Background(), cfg, nil, globalToken, nil)
		if err != nil {
			clusterServerVersion.err = err
			return
		}
		var cluster clusterapi.GetClusterResponse
		if err := json.Unmarshal(response.Body, &cluster); err != nil {
			clusterServerVersion.err = err
			return
		}
		if cluster.CouchbaseServer.Version == nil || *cluster.CouchbaseServer.Version == "" {
			clusterServerVersion.err = fmt.Errorf("cluster %s reported no server version", globalClusterId)
			return
		}
		clusterServerVersion.version = *cluster.CouchbaseServer.Version
	})
	return clusterServerVersion.version, clusterServerVersion.err
}

// versionAtLeast reports whether a MAJOR.MINOR[.PATCH] version is at least minVersion.
func versionAtLeast(version string, minVersion [2]int) (bool, error) {
	parts := strings.SplitN(version, ".", 3)
	if len(parts) < 2 {
		return false, fmt.Errorf("expected MAJOR.MINOR, got %q", version)
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return false, err
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return false, err
	}
	if major != minVersion[0] {
		return major > minVersion[0], nil
	}
	return minor >= minVersion[1], nil
}

// TestAccDatabaseRoleCatalogAccess covers create, import, update and
// in-place changes of a role granting catalog-scoped privileges.
func TestAccDatabaseRoleCatalogAccess(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	resourceName := randomStringWithPrefix("tf_acc_role_cat_")
	resourceReference := "couchbase-capella_database_role." + resourceName

	catalogOnly := `[
    {
      privileges = ["externalCatalogSelect", "externalCatalogInsert"]
      resources  = { catalogs = ["*"] }
    },
  ]`
	// A catalog grant alongside a bucket grant: reads must keep each entry's resources
	// apart and in configured order.
	withBucket := fmt.Sprintf(`[
    {
      privileges = ["externalCatalogSelect", "externalCatalogUpdate", "externalCatalogDelete"]
      resources  = { catalogs = ["*"] }
    },
    {
      privileges = ["dataRead"]
      resources  = { buckets = [{ name = %q }] }
    },
  ]`, globalBucketName)
	// A catalog grant alongside a global catalog privilege, which the API reads back
	// with an implicit wildcard bucket. A global privilege is not combined with a
	// bucket grant here: the API drops bucket grants from such a role.
	withGlobal := `[
    {
      privileges = ["externalCatalogSelect"]
      resources  = { catalogs = ["*"] }
    },
    {
      privileges = ["externalCatalogRead"]
    },
  ]`

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", catalogOnly),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "access.#", "1"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.privileges.#", "2"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.#", "1"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", "*"),
					resource.TestCheckNoResourceAttr(resourceReference, "access.0.resources.buckets.#"),
					resource.TestCheckNoResourceAttr(resourceReference, "access.0.resources.credentials.#"),
				),
			},
			{
				ResourceName:      resourceReference,
				ImportStateIdFunc: generateDatabaseRoleImportId(resourceReference),
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", withBucket),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "access.#", "2"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.privileges.#", "3"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", "*"),
					resource.TestCheckNoResourceAttr(resourceReference, "access.0.resources.buckets.#"),
					resource.TestCheckResourceAttr(resourceReference, "access.1.resources.buckets.0.name", globalBucketName),
					resource.TestCheckNoResourceAttr(resourceReference, "access.1.resources.catalogs.#"),
				),
			},
			{
				Config: testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", withGlobal),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "access.#", "2"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", "*"),
					resource.TestCheckResourceAttr(resourceReference, "access.1.privileges.0", "externalCatalogRead"),
					resource.TestCheckNoResourceAttr(resourceReference, "access.1.resources"),
				),
			},
			// Back to catalog-only: revokes the global grant in place.
			{
				Config: testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", catalogOnly),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "access.#", "1"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", "*"),
				),
			},
		},
	})
}

// TestAccDatasourceDatabaseRolesCatalogAccess checks the roles data source
// maps catalog grants.
func TestAccDatasourceDatabaseRolesCatalogAccess(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	resourceName := randomStringWithPrefix("tf_acc_role_catds_")
	dsReference := "data.couchbase-capella_database_roles." + resourceName

	config := testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", `[
    {
      privileges = ["externalCatalogSelect"]
      resources  = { catalogs = ["*"] }
    },
  ]`) + fmt.Sprintf(`
data "couchbase-capella_database_roles" %[1]q {
  organization_id = %[2]q
  project_id      = %[3]q
  cluster_id      = %[4]q
  depends_on      = [couchbase-capella_database_role.%[1]s]
}
`, resourceName, globalOrgId, globalProjectId, globalClusterId)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.TestCheckTypeSetElemNestedAttrs(dsReference, "data.*", map[string]string{
					"name":                          resourceName,
					"access.#":                      "1",
					"access.0.privileges.0":         "externalCatalogSelect",
					"access.0.resources.catalogs.#": "1",
					"access.0.resources.catalogs.0": "*",
				}),
			},
		},
	})
}

// TestAccDatasourceDatabasePrivilegesCatalogAndCredentialResources checks the
// privileges data source maps the catalogs and credentials templates. Before
// AV-147941 it kept only buckets, so these privileges read back with no resources.
func TestAccDatasourceDatabasePrivilegesCatalogAndCredentialResources(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	dsName := randomStringWithPrefix("tf_acc_db_privs_cat_")
	dsReference := "data.couchbase-capella_database_privileges." + dsName

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabasePrivilegesDataSourceConfig(dsName, globalClusterId),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckDatabasePrivilegeTemplate(dsReference, "externalCatalogSelect", "catalogs"),
					testAccCheckDatabasePrivilegeTemplate(dsReference, "credentialConsumer", "credentials"),
				),
			},
		},
	})
}

// testAccCheckDatabasePrivilegeTemplate asserts privilegeName is granted on the "*"
// wildcard of resourceKind (catalogs or credentials) and carries no buckets.
func testAccCheckDatabasePrivilegeTemplate(dsReference, privilegeName, resourceKind string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs, count, err := databasePrivilegeAttrs(s, dsReference)
		if err != nil {
			return err
		}
		for i := 0; i < count; i++ {
			prefix := fmt.Sprintf("data.%d.", i)
			if attrs[prefix+"name"] != privilegeName {
				continue
			}
			if got := attrs[prefix+"resources."+resourceKind+".#"]; got != "1" {
				return fmt.Errorf("privilege %q has %q %s, want 1", privilegeName, got, resourceKind)
			}
			if got := attrs[prefix+"resources."+resourceKind+".0"]; got != "*" {
				return fmt.Errorf("privilege %q %s.0 = %q, want \"*\"", privilegeName, resourceKind, got)
			}
			if got, ok := attrs[prefix+"resources.buckets.#"]; ok {
				return fmt.Errorf("privilege %q has buckets.# = %q, want none", privilegeName, got)
			}
			return nil
		}
		return fmt.Errorf("privilege %q not found among the %d privileges returned by %s",
			privilegeName, count, dsReference)
	}
}

// TestAccDatabaseRoleCatalogPrivilegeWithBuckets checks the API rejects a catalog
// privilege scoped to buckets.
func TestAccDatabaseRoleCatalogPrivilegeWithBuckets(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	resourceName := randomStringWithPrefix("tf_acc_role_catbkt_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", `[
    {
      privileges = ["externalCatalogSelect"]
      resources  = { buckets = [{ name = "*" }] }
    },
  ]`),
				ExpectError: apiErrorPattern("Error creating database role",
					"access is not a allowed for the mentioned privilege", "422"),
			},
		},
	})
}

// TestAccDatabaseRoleCredentialWildcardRejected checks the API rejects "*" as a
// credential ID, which the schema description documents.
func TestAccDatabaseRoleCredentialWildcardRejected(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	resourceName := randomStringWithPrefix("tf_acc_role_credwc_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", `[
    {
      privileges = ["credentialConsumer"]
      resources  = { credentials = ["*"] }
    },
  ]`),
				ExpectError: apiErrorPattern("Error creating database role",
					"credential IDs must be non-empty and must not contain", "400"),
			},
		},
	})
}

// TestAccDatabaseCredentialRejectsCatalogPrivilege checks that a catalog privilege
// is rejected for a basic database credential. It pins the privilege validation only:
// externalCatalogSelect is invalid for a credential whether or not catalogs is set.
func TestAccDatabaseCredentialRejectsCatalogPrivilege(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	resourceName := randomStringWithPrefix("tf_acc_cred_cat_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
%[1]s

resource "couchbase-capella_database_credential" %[2]q {
  organization_id = %[3]q
  project_id      = %[4]q
  cluster_id      = %[5]q
  name            = %[2]q
  access = [
    {
      privileges = ["externalCatalogSelect"]
      resources  = { catalogs = ["*"] }
    },
  ]
}
`, globalProviderBlock, resourceName, globalOrgId, globalProjectId, globalClusterId),
				ExpectError: regexp.MustCompile(`(?s)Error creating database credential.*Please\s+select\s+data_reader`),
			},
		},
	})
}

// TestAccDatabaseCredentialRejectsCatalogAccess checks that catalogs, which the
// credential schema exposes only because it shares the Access model with database
// roles, is rejected for a database credential. The privilege and bucket are valid, so
// the catalogs field is the only reason to fail: a regression that silently drops
// catalogs would create the credential and fail this test.
func TestAccDatabaseCredentialRejectsCatalogAccess(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	resourceName := randomStringWithPrefix("tf_acc_cred_catres_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseCredentialDestroy,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
%[1]s

resource "couchbase-capella_database_credential" %[2]q {
  organization_id = %[3]q
  project_id      = %[4]q
  cluster_id      = %[5]q
  name            = %[2]q
  access = [
    {
      privileges = ["data_reader"]
      resources  = {
        buckets  = [{ name = %[6]q }]
        catalogs = ["*"]
      }
    },
  ]
}
`, globalProviderBlock, resourceName, globalOrgId, globalProjectId, globalClusterId, globalBucketName),
				// The API's message does not name catalogs, but the same config without catalogs
				// is accepted (TestAccDatabaseCredentialWithBucketScopeAccess), so the 422 is
				// caused by the catalogs field.
				ExpectError: apiErrorPattern("Error creating database credential",
					"access is not a allowed for the mentioned privilege", "422"),
			},
		},
	})
}

// TestAccDatabaseRoleGlobalPrivilegeWithEmptyResourceLists checks that a global
// privilege configured with an explicitly empty resources block does not drift: the
// API adds an implicit wildcard bucket, which must not read back as a change. It sends
// no catalog or credential values, so it is not behind ACC_RUN_AV_151816, but like the
// rest of this file it only runs against Server 8.5 or later.
func TestAccDatabaseRoleGlobalPrivilegeWithEmptyResourceLists(t *testing.T) {
	// Known provider bug: mergeAccessEntry suppresses the implicit wildcard bucket only
	// when the configured resources is null, so an explicitly empty resources block reads
	// back with buckets = [{ name = "*" }] and the second plan is not empty.
	t.Skip("explicitly empty catalogs/credentials keep the API's implicit wildcard bucket on read; unskip once the reconciliation fix lands")
	skipUnlessCatalogAccessServerVersion(t)

	resourceName := randomStringWithPrefix("tf_acc_role_gempty_")
	resourceReference := "couchbase-capella_database_role." + resourceName

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", `[
    {
      privileges = ["statsRead"]
      resources  = { catalogs = [], credentials = [] }
    },
  ]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.#", "0"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.credentials.#", "0"),
					resource.TestCheckNoResourceAttr(resourceReference, "access.0.resources.buckets.#"),
				),
			},
			// A second plan of the same config must be empty.
			{
				Config: testAccDatabaseRoleConfigAccess(resourceName, resourceName, "", `[
    {
      privileges = ["statsRead"]
      resources  = { catalogs = [], credentials = [] }
    },
  ]`),
				PlanOnly: true,
			},
		},
	})
}
