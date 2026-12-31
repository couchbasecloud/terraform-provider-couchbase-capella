package acceptance_tests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
)

// TestAccClusterMaintenanceWindow runs serially: a cluster has at most one window, so every step
// works against the same singleton on the shared cluster.
func TestAccClusterMaintenanceWindow(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_cluster_maintenance_window_")
	resourceReference := "couchbase-capella_cluster_maintenance_window." + resourceName
	dataSourceReference := "data.couchbase-capella_cluster_maintenance_window." + resourceName

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		PreCheck: func() {
			if err := deleteClusterMaintenanceWindow(context.Background()); err != nil {
				t.Fatalf("could not clear the maintenance window of cluster %s: %s", globalClusterId, err)
			}
		},
		Steps: []resource.TestStep{
			{
				Config: globalProviderBlock + testAccClusterMaintenanceWindowResourceConfig(resourceName, "sunday", 2, 30),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttr(resourceReference, "preferred_day", "sunday"),
					resource.TestCheckResourceAttr(resourceReference, "preferred_hour", "2"),
					resource.TestCheckResourceAttr(resourceReference, "preferred_minute", "30"),
				),
			},
			{
				// Midnight, so an update that drops zero values fails.
				Config: globalProviderBlock +
					testAccClusterMaintenanceWindowResourceConfig(resourceName, "wednesday", 0, 0) +
					testAccClusterMaintenanceWindowDataSourceConfig(resourceName, resourceReference),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
					resource.TestCheckResourceAttr(resourceReference, "preferred_day", "wednesday"),
					resource.TestCheckResourceAttr(resourceReference, "preferred_hour", "0"),
					resource.TestCheckResourceAttr(resourceReference, "preferred_minute", "0"),
					resource.TestCheckResourceAttrPair(dataSourceReference, "preferred_day", resourceReference, "preferred_day"),
					resource.TestCheckResourceAttrPair(dataSourceReference, "preferred_hour", resourceReference, "preferred_hour"),
					resource.TestCheckResourceAttrPair(dataSourceReference, "preferred_minute", resourceReference, "preferred_minute"),
				),
			},
			{
				ResourceName:      resourceReference,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId: fmt.Sprintf("organization_id=%s,project_id=%s,cluster_id=%s",
					globalOrgId, globalProjectId, globalClusterId),
				ImportStateVerifyIdentifierAttribute: "cluster_id",
			},
			{
				// A second resource on the same cluster must not overwrite the first window.
				Config: globalProviderBlock +
					testAccClusterMaintenanceWindowResourceConfig(resourceName, "wednesday", 0, 0) +
					testAccClusterMaintenanceWindowResourceConfig(resourceName+"_duplicate", "monday", 1, 0),
				ExpectError: regexp.MustCompile(`(?s)already exists.*terraform import`),
			},
			{
				Config: globalProviderBlock,
			},
			{
				// The window is gone from Capella, not only from the state.
				Config: globalProviderBlock + testAccClusterMaintenanceWindowDataSourceConfig(resourceName, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(dataSourceReference, "preferred_day"),
					resource.TestCheckNoResourceAttr(dataSourceReference, "preferred_hour"),
					resource.TestCheckNoResourceAttr(dataSourceReference, "preferred_minute"),
				),
			},
		},
	})
}

func testAccClusterMaintenanceWindowResourceConfig(resourceName, day string, hour, minute int) string {
	return fmt.Sprintf(`
resource "couchbase-capella_cluster_maintenance_window" "%[1]s" {
  organization_id  = "%[2]s"
  project_id       = "%[3]s"
  cluster_id       = "%[4]s"
  preferred_day    = "%[5]s"
  preferred_hour   = %[6]d
  preferred_minute = %[7]d
}
`, resourceName, globalOrgId, globalProjectId, globalClusterId, day, hour, minute)
}

// testAccClusterMaintenanceWindowDataSourceConfig reads the window after dependsOn, when given, so
// the data source sees the resource's latest write.
func testAccClusterMaintenanceWindowDataSourceConfig(dataSourceName, dependsOn string) string {
	dependsOnLine := ""
	if dependsOn != "" {
		dependsOnLine = fmt.Sprintf("  depends_on      = [%s]\n", dependsOn)
	}
	return fmt.Sprintf(`
data "couchbase-capella_cluster_maintenance_window" "%[1]s" {
  organization_id = "%[2]s"
  project_id      = "%[3]s"
  cluster_id      = "%[4]s"
%[5]s}
`, dataSourceName, globalOrgId, globalProjectId, globalClusterId, dependsOnLine)
}

// deleteClusterMaintenanceWindow clears any window already set on the shared cluster.
func deleteClusterMaintenanceWindow(ctx context.Context) error {
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/maintenanceWindow",
		globalHost, globalOrgId, globalProjectId, globalClusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodDelete, SuccessStatus: http.StatusNoContent}
	_, err := globalClient.ExecuteWithRetry(ctx, cfg, nil, globalToken, nil)
	var apiErr *api.Error
	if errors.As(err, &apiErr) && apiErr.HttpStatusCode == http.StatusNotFound {
		return nil
	}
	return err
}
