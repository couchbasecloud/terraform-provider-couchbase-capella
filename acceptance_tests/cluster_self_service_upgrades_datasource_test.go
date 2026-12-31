package acceptance_tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_self_service_upgrade"
)

func TestAccDatasourceClusterSelfServiceUpgradeAvailableVersions(t *testing.T) {
	skipUnlessAcceptance(t)
	dataSourceName := randomStringWithPrefix("tf_acc_cluster_self_service_upgrade_available_versions_")
	dataSourceReference := "data.couchbase-capella_cluster_self_service_upgrade_available_versions." + dataSourceName

	versions := clusterSelfServiceUpgradeVersionsOrSkip(t)
	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttr(dataSourceReference, "organization_id", globalOrgId),
		resource.TestCheckResourceAttr(dataSourceReference, "project_id", globalProjectId),
		resource.TestCheckResourceAttr(dataSourceReference, "cluster_id", globalClusterId),
		resource.TestCheckResourceAttr(dataSourceReference, "data.#", fmt.Sprint(len(versions))),
	}
	// The data source must expose every field of each version as the API returns it.
	for i, v := range versions {
		item := fmt.Sprintf("data.%d.", i)
		checks = append(checks,
			resource.TestCheckResourceAttr(dataSourceReference, item+"id", v.Id),
			resource.TestCheckResourceAttr(dataSourceReference, item+"title", v.Title),
			resource.TestCheckResourceAttr(dataSourceReference, item+"description", v.Description),
			resource.TestCheckResourceAttr(dataSourceReference, item+"priority", v.Priority),
			resource.TestCheckResourceAttr(dataSourceReference, item+"release_notes.#", fmt.Sprint(len(v.ReleaseNotes))),
		)
		for j, note := range v.ReleaseNotes {
			checks = append(checks, resource.TestCheckResourceAttr(dataSourceReference, fmt.Sprintf("%srelease_notes.%d", item, j), note))
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: globalProviderBlock + testAccClusterSelfServiceUpgradeDataSourceConfig("cluster_self_service_upgrade_available_versions", dataSourceName, ""),
				Check:  resource.ComposeAggregateTestCheckFunc(checks...),
			},
		},
	})
}

// TestAccDatasourceClusterSelfServiceUpgrades compares the filtered list with the API's. It runs
// serially so that no other test changes the cluster's upgrades between the two reads.
func TestAccDatasourceClusterSelfServiceUpgrades(t *testing.T) {
	skipUnlessAcceptance(t)
	clusterSelfServiceUpgradeVersionsOrSkip(t)
	dataSourceName := randomStringWithPrefix("tf_acc_cluster_self_service_upgrades_")
	dataSourceReference := "data.couchbase-capella_cluster_self_service_upgrades." + dataSourceName

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: globalProviderBlock + testAccClusterSelfServiceUpgradeDataSourceConfig("cluster_self_service_upgrades", dataSourceName, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(dataSourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(dataSourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(dataSourceReference, "cluster_id", globalClusterId),
					testAccCheckClusterSelfServiceUpgradesMatchAPI(dataSourceReference),
				),
			},
		},
	})
}

// testAccClusterSelfServiceUpgradeDataSourceConfig builds a data source that takes only the cluster's
// IDs. It is read after dependsOn, when given.
func testAccClusterSelfServiceUpgradeDataSourceConfig(typeName, dataSourceName, dependsOn string) string {
	return fmt.Sprintf(`
data "couchbase-capella_%[1]s" "%[2]s" {
  organization_id = "%[3]s"
  project_id      = "%[4]s"
  cluster_id      = "%[5]s"
  depends_on      = [%[6]s]
}
`, typeName, dataSourceName, globalOrgId, globalProjectId, globalClusterId, dependsOn)
}

// testAccCheckClusterSelfServiceUpgradesMatchAPI asserts the data source lists exactly the
// maintenance records the customer initiated, in the API's order.
func testAccCheckClusterSelfServiceUpgradesMatchAPI(dataSourceReference string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		cfg := api.EndpointCfg{Url: clusterURL() + "/maintenances", Method: http.MethodGet, SuccessStatus: http.StatusOK}
		maintenances, err := api.GetPaginated[[]cluster_maintenance.GetMaintenanceResponse](context.Background(), globalClient, globalToken, cfg, "")
		if err != nil {
			return err
		}

		var checks []resource.TestCheckFunc
		for _, m := range maintenances {
			if m.InitiatedBy == "selfService" {
				item := fmt.Sprintf("data.%d.", len(checks))
				checks = append(checks, resource.TestCheckResourceAttr(dataSourceReference, item+"id", m.Id))
			}
		}
		checks = append(checks, resource.TestCheckResourceAttr(dataSourceReference, "data.#", fmt.Sprint(len(checks))))
		return resource.ComposeAggregateTestCheckFunc(checks...)(state)
	}
}

func clusterURL() string {
	return fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s", globalHost, globalOrgId, globalProjectId, globalClusterId)
}

// clusterSelfServiceUpgradeVersionsOrSkip lists the versions the shared cluster can be upgraded to.
// A 403 or 404 means the organization or environment does not offer self-service upgrades, so the
// test skips. An empty list is returned as it is.
func clusterSelfServiceUpgradeVersionsOrSkip(t *testing.T) []cluster_self_service_upgrade.AvailableVersion {
	t.Helper()
	cfg := api.EndpointCfg{Url: clusterURL() + "/selfServiceUpgrades/availableVersions", Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := globalClient.ExecuteWithRetry(context.Background(), cfg, nil, globalToken, nil)
	var apiErr *api.Error
	if errors.As(err, &apiErr) && (apiErr.HttpStatusCode == http.StatusForbidden || apiErr.HttpStatusCode == http.StatusNotFound) {
		t.Skipf("self-service upgrades are not available for cluster %s (HTTP %d)", globalClusterId, apiErr.HttpStatusCode)
	}
	if err != nil {
		t.Fatalf("could not list the available versions of cluster %s: %v", globalClusterId, err)
	}
	var versions cluster_self_service_upgrade.ListAvailableVersionsResponse
	if err = json.Unmarshal(response.Body, &versions); err != nil {
		t.Fatalf("could not decode the available versions of cluster %s: %v", globalClusterId, err)
	}
	return versions.Data
}
