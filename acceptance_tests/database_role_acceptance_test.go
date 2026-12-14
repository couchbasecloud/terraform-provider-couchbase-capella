package acceptance_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

// TestAccDatabaseRoleResource tests the full lifecycle: create, read, import, update, delete.
func TestAccDatabaseRoleResource(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_db_role_")
	resourceReference := "couchbase-capella_database_role." + resourceName
	description := "initial description"
	updatedDescription := "updated description"

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			// Create and Read
			{
				Config: testAccDatabaseRoleResourceConfig(resourceName, "", description, `"dataRead"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttr(resourceReference, "name", resourceName),
					resource.TestCheckResourceAttr(resourceReference, "description", description),
					resource.TestCheckTypeSetElemAttr(resourceReference, "access.*.privileges.*", "dataRead"),
					resource.TestCheckResourceAttrSet(resourceReference, "id"),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.created_at"),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.created_by"),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.modified_at"),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.modified_by"),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.version"),
				),
			},
			// ImportState
			{
				ResourceName:      resourceReference,
				ImportStateIdFunc: generateDatabaseRoleImportId(resourceReference),
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update description and access
			{
				Config: testAccDatabaseRoleResourceConfig(resourceName, "", updatedDescription, `"dataManage"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttr(resourceReference, "name", resourceName),
					resource.TestCheckResourceAttr(resourceReference, "description", updatedDescription),
					resource.TestCheckTypeSetElemAttr(resourceReference, "access.*.privileges.*", "dataManage"),
					resource.TestCheckResourceAttrSet(resourceReference, "id"),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.created_at"),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.modified_at"),
				),
			},
		},
	})
}

// TestAccDatabaseRoleResourceWithRequiredFieldsOnly tests creation with no optional fields.
func TestAccDatabaseRoleResourceWithRequiredFieldsOnly(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_db_role_")
	resourceReference := "couchbase-capella_database_role." + resourceName

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabaseRoleResourceConfig(resourceName, "", "", `"dataRead"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttr(resourceReference, "name", resourceName),
					resource.TestCheckTypeSetElemAttr(resourceReference, "access.*.privileges.*", "dataRead"),
					resource.TestCheckResourceAttrSet(resourceReference, "id"),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.created_at"),
				),
			},
		},
	})
}

// TestAccDatabaseRoleResourceWithScopedAccess tests creation with bucket and scope level access.
func TestAccDatabaseRoleResourceWithScopedAccess(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_db_role_")
	resourceReference := "couchbase-capella_database_role." + resourceName

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabaseRoleResourceConfigWithScopedAccess(resourceName),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttr(resourceReference, "name", resourceName),
					resource.TestCheckTypeSetElemAttr(resourceReference, "access.*.privileges.*", "dataRead"),
					resource.TestCheckTypeSetElemAttr(resourceReference, "access.*.privileges.*", "dataManage"),
					resource.TestCheckResourceAttrSet(resourceReference, "id"),
				),
			},
		},
	})
}

// TestAccDatabaseRoleResourceWithCatalogAndCredentialAccess tests create, update, revoke and
// import of a role granting external catalog and credential privileges. It needs a Couchbase Server 8.5
// cluster and an existing external credential whose ID is set in ACC_EXTERNAL_CREDENTIAL_ID. When
// ACC_EXTERNAL_CATALOG_NAME names an existing catalog, the catalogs are also changed from "*" to it.
func TestAccDatabaseRoleResourceWithCatalogAndCredentialAccess(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	credentialID := os.Getenv("ACC_EXTERNAL_CREDENTIAL_ID")
	if credentialID == "" {
		t.Skip("ACC_EXTERNAL_CREDENTIAL_ID is not set")
	}

	// Without a named catalog the update keeps "*", so only the credential revoke is exercised.
	updatedCatalog := os.Getenv("ACC_EXTERNAL_CATALOG_NAME")
	if updatedCatalog == "" {
		updatedCatalog = "*"
	}

	resourceName := randomStringWithPrefix("tf_acc_db_role_")
	resourceReference := "couchbase-capella_database_role." + resourceName

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabaseRoleResourceConfigWithCatalogAccess(resourceName, `["*"]`, credentialID),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "access.#", "2"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", "*"),
					resource.TestCheckResourceAttr(resourceReference, "access.1.resources.credentials.0", credentialID),
				),
			},
			// Import has no prior state to realign entry order against, so the two
			// entries are compared order-independently (AV-143880).
			{
				ResourceName:            resourceReference,
				ImportStateIdFunc:       generateDatabaseRoleImportId(resourceReference),
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"access"},
				ImportStateCheck: checkImportedAccess(
					accessShape{
						privileges: []string{"externalCatalogSelect"},
						catalogs:   []string{"*"},
					},
					accessShape{
						privileges:  []string{"credentialConsumer"},
						credentials: []string{credentialID},
					},
				),
			},
			// Update: change the catalogs and keep the credential grant.
			{
				Config: testAccDatabaseRoleResourceConfigWithCatalogAccess(resourceName, fmt.Sprintf("[%q]", updatedCatalog), credentialID),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "access.#", "2"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.#", "1"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", updatedCatalog),
					resource.TestCheckResourceAttr(resourceReference, "access.1.resources.credentials.0", credentialID),
				),
			},
			// Update: revoke the credential grant.
			{
				Config: testAccDatabaseRoleResourceConfigWithCatalogAccess(resourceName, fmt.Sprintf("[%q]", updatedCatalog), ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "access.#", "1"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", updatedCatalog),
					resource.TestCheckNoResourceAttr(resourceReference, "access.0.resources.credentials"),
				),
			},
		},
	})
}

// TestAccDatabaseRoleCatalogDriftDetected checks that a catalog changed outside
// Terraform is detected on refresh and reverted on apply (AV-155813). It needs a
// Couchbase Server 8.5 cluster and an existing catalog named in ACC_EXTERNAL_CATALOG_NAME.
func TestAccDatabaseRoleCatalogDriftDetected(t *testing.T) {
	skipUnlessCatalogAccessEnabled(t)

	catalogName := os.Getenv("ACC_EXTERNAL_CATALOG_NAME")
	if catalogName == "" || catalogName == "*" {
		t.Skip("ACC_EXTERNAL_CATALOG_NAME is not set to a named catalog")
	}

	resourceName := randomStringWithPrefix("tf_acc_role_catdrift_")
	resourceReference := "couchbase-capella_database_role." + resourceName
	config := testAccDatabaseRoleResourceConfigWithCatalogAccess(resourceName, `["*"]`, "")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsDatabaseRoleResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", "*"),
					// Same privilege, different catalog: the flattened grants alone cannot tell them apart.
					testAccDatabaseRoleUpdateAccessOOB(resourceReference, []api.Access{{
						Privileges: []string{"externalCatalogSelect"},
						Resources:  &api.AccessibleResources{Catalogs: []string{catalogName}},
					}}),
				),
				ExpectNonEmptyPlan: true,
			},
			// Refresh must surface the out-of-band catalog and plan to revert it.
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "access.#", "1"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.#", "1"),
					resource.TestCheckResourceAttr(resourceReference, "access.0.resources.catalogs.0", "*"),
				),
			},
		},
	})
}

// TestAccDatabaseRoleResourceInvalidName tests that a name with leading/trailing spaces is rejected.
func TestAccDatabaseRoleResourceInvalidName(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_db_role_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      testAccDatabaseRoleResourceConfig(resourceName, "  "+resourceName+"  ", "", `"dataRead"`),
				ExpectError: regexp.MustCompile(`(?s)leading.*trailing spaces`),
			},
		},
	})
}

// TestAccDatasourceDatabaseRoles tests the list database roles datasource.
func TestAccDatasourceDatabaseRoles(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_db_role_")
	dsName := randomStringWithPrefix("tf_acc_db_role_ds_")
	datasourceReference := "data.couchbase-capella_database_roles." + dsName

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckDatabaseRoleDestroy,
		Steps: []resource.TestStep{
			{
				Config: testAccDatabaseRolesDatasourceConfig(resourceName, dsName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(datasourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(datasourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(datasourceReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttrSet(datasourceReference, "data.#"),
				),
			},
		},
	})
}

// --- Config Builders ---

// databaseRoleAccessBlock returns a Terraform HCL access block with a wildcard bucket
// to match the API's default response when no resources are explicitly scoped.
func databaseRoleAccessBlock(privileges string) string {
	return fmt.Sprintf(`
		access = [
			{
				privileges = [%s]
				resources = {
					buckets = [
						{
							name = "*"
						},
					]
				}
			},
		]`, privileges)
}

func testAccDatabaseRoleResourceConfig(resourceName, name, description, privileges string) string {
	if name == "" {
		name = resourceName
	}
	descBlock := ""
	if description != "" {
		descBlock = fmt.Sprintf(`description     = "%s"`, description)
	}
	return fmt.Sprintf(`
	%[1]s

	resource "couchbase-capella_database_role" "%[2]s" {
		organization_id = "%[3]s"
		project_id      = "%[4]s"
		cluster_id      = "%[5]s"
		name            = "%[6]s"
		%[7]s
		%[8]s
	}
	`, globalProviderBlock, resourceName, globalOrgId, globalProjectId, globalClusterId,
		name, descBlock, databaseRoleAccessBlock(privileges))
}

func testAccDatabaseRoleResourceConfigWithScopedAccess(resourceName string) string {
	return fmt.Sprintf(`
	%[1]s

	resource "couchbase-capella_database_role" "%[2]s" {
		organization_id = "%[3]s"
		project_id      = "%[4]s"
		cluster_id      = "%[5]s"
		name            = "%[2]s"
		description     = "role with scoped access"
		access = [
			{
				privileges = ["dataRead", "dataManage"]
				resources = {
					buckets = [
						{
							name = "%[6]s"
							scopes = [
								{
									name        = "%[7]s"
									collections = ["%[8]s"]
								},
							]
						},
					]
				}
			},
		]
	}
	`, globalProviderBlock, resourceName, globalOrgId, globalProjectId, globalClusterId,
		globalBucketName, globalScopeName, globalCollectionName)
}

// testAccDatabaseRoleResourceConfigWithCatalogAccess grants externalCatalogSelect on catalogs, and
// credentialConsumer on credentialID when it is not empty.
func testAccDatabaseRoleResourceConfigWithCatalogAccess(resourceName, catalogs, credentialID string) string {
	credentialAccess := ""
	if credentialID != "" {
		credentialAccess = fmt.Sprintf(`,
			{
				privileges = ["credentialConsumer"]
				resources = {
					credentials = ["%s"]
				}
			}`, credentialID)
	}
	return fmt.Sprintf(`
	%[1]s

	resource "couchbase-capella_database_role" "%[2]s" {
		organization_id = "%[3]s"
		project_id      = "%[4]s"
		cluster_id      = "%[5]s"
		name            = "%[2]s"
		access = [
			{
				privileges = ["externalCatalogSelect"]
				resources = {
					catalogs = %[6]s
				}
			}%[7]s
		]
	}
	`, globalProviderBlock, resourceName, globalOrgId, globalProjectId, globalClusterId, catalogs, credentialAccess)
}

func testAccDatabaseRolesDatasourceConfig(resourceName, dsName string) string {
	return fmt.Sprintf(`
	%[1]s

	resource "couchbase-capella_database_role" "%[2]s" {
		organization_id = "%[3]s"
		project_id      = "%[4]s"
		cluster_id      = "%[5]s"
		name            = "%[2]s"
		access = [
			{
				privileges = ["dataRead"]
				resources = {
					buckets = [
						{
							name = "*"
						},
					]
				}
			},
		]
	}

	data "couchbase-capella_database_roles" "%[6]s" {
		organization_id = "%[3]s"
		project_id      = "%[4]s"
		cluster_id      = "%[5]s"

		depends_on = [couchbase-capella_database_role.%[2]s]
	}
	`, globalProviderBlock, resourceName, globalOrgId, globalProjectId, globalClusterId, dsName)
}

// --- State Helpers ---

func databaseRoleAttrsFromState(state *terraform.State, resourceReference string) map[string]string {
	for _, m := range state.Modules {
		if v, ok := m.Resources[resourceReference]; ok {
			return v.Primary.Attributes
		}
	}
	return nil
}

// --- Import ID Generator ---

func generateDatabaseRoleImportId(resourceReference string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		attrs := databaseRoleAttrsFromState(state, resourceReference)
		return fmt.Sprintf(
			"id=%s,cluster_id=%s,project_id=%s,organization_id=%s",
			attrs["id"], attrs["cluster_id"], attrs["project_id"], attrs["organization_id"],
		), nil
	}
}

// --- Existence Check ---

func testAccExistsDatabaseRoleResource(t *testing.T, resourceReference string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := databaseRoleAttrsFromState(s, resourceReference)
		data := newTestClient(t)
		return retrieveDatabaseRoleFromServer(
			data,
			attrs["organization_id"],
			attrs["project_id"],
			attrs["cluster_id"],
			attrs["id"],
		)
	}
}

func retrieveDatabaseRoleFromServer(data *providerschema.Data, organizationId, projectId, clusterId, id string) error {
	url := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/roles/%s",
		data.HostURL, organizationId, projectId, clusterId, id,
	)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := data.ClientV1.ExecuteWithRetry(context.Background(), cfg, nil, data.Token, nil)
	if err != nil {
		return err
	}

	var roleResp api.GetDatabaseRoleResponse
	err = json.Unmarshal(response.Body, &roleResp)
	if err != nil {
		return err
	}
	if roleResp.Id.String() != id {
		return errors.ErrNotFound
	}
	return nil
}
