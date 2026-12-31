package acceptance_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
)

// TestAccClusterSelfServiceUpgradeResource schedules upgrades days ahead and cancels them, so the
// shared cluster is never upgraded. It runs serially because a cluster holds one self-service upgrade
// at a time: scheduling another cancels the first.
func TestAccClusterSelfServiceUpgradeResource(t *testing.T) {
	skipUnlessAcceptance(t)
	versions := clusterSelfServiceUpgradeVersionsOrSkip(t)
	if len(versions) == 0 {
		t.Skip("no self-service upgrade version is available for cluster " + globalClusterId)
	}
	versionId := versions[0].Id

	resourceName := randomStringWithPrefix("tf_acc_cluster_self_service_upgrade_")
	resourceReference := "couchbase-capella_cluster_self_service_upgrade." + resourceName
	dataSourceReference := "data.couchbase-capella_cluster_self_service_upgrades." + resourceName

	// The API accepts a queue time at most 7 days ahead.
	now := time.Now().UTC().Truncate(time.Minute)
	queueAt := now.Add(5 * 24 * time.Hour).Format(time.RFC3339)
	later := now.Add(6 * 24 * time.Hour)
	laterQueueAt := later.Format(time.RFC3339)
	laterQueueAtWithOffset := later.In(time.FixedZone("+05:30", 5*60*60+30*60)).Format(time.RFC3339)

	var upgradeId string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckClusterSelfServiceUpgradeCancelled(resourceReference),
		Steps: []resource.TestStep{
			// Create and Read
			{
				Config: globalProviderBlock + testAccClusterSelfServiceUpgradeResourceConfig(resourceName, versionId, queueAt),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckClusterSelfServiceUpgradePending(resourceReference, versionId, queueAt),
					resource.TestCheckResourceAttrSet(resourceReference, "audit.created_at"),
					resource.TestCheckResourceAttrWith(resourceReference, "id", func(id string) error {
						upgradeId = id
						return nil
					}),
				),
			},
			// ImportState
			{
				ResourceName: resourceReference,
				ImportStateIdFunc: func(*terraform.State) (string, error) {
					return fmt.Sprintf("id=%s,cluster_id=%s,project_id=%s,organization_id=%s",
						upgradeId, globalClusterId, globalProjectId, globalOrgId), nil
				},
				ImportState:       true,
				ImportStateVerify: true,
			},
			// Update a pending upgrade in place, with the list data source reading the same upgrade
			{
				Config: globalProviderBlock + testAccClusterSelfServiceUpgradeResourceConfig(resourceName, versionId, laterQueueAt) +
					testAccClusterSelfServiceUpgradeDataSourceConfig("cluster_self_service_upgrades", resourceName, resourceReference),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckClusterSelfServiceUpgradePending(resourceReference, versionId, laterQueueAt),
					resource.TestCheckResourceAttrWith(resourceReference, "id", func(id string) error {
						if id != upgradeId {
							return fmt.Errorf("id changed from %s to %s, expected the upgrade to be updated in place", upgradeId, id)
						}
						return nil
					}),
					testAccCheckClusterSelfServiceUpgradesMatchAPI(dataSourceReference),
					resource.TestCheckTypeSetElemAttrPair(dataSourceReference, "data.*.id", resourceReference, "id"),
				),
			},
			// The same instant in another offset must not replace a cancelled upgrade, as that would
			// schedule a new one
			{
				PreConfig: func() {
					if err := cancelClusterSelfServiceUpgrade(context.Background(), upgradeId); err != nil {
						t.Fatalf("could not cancel self-service upgrade %s outside Terraform: %v", upgradeId, err)
					}
				},
				Config: globalProviderBlock + testAccClusterSelfServiceUpgradeResourceConfig(resourceName, versionId, laterQueueAtWithOffset),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "current_state", "cancelled"),
					resource.TestCheckResourceAttr(resourceReference, "queue_at", laterQueueAtWithOffset),
					resource.TestCheckResourceAttrWith(resourceReference, "id", func(id string) error {
						if id != upgradeId {
							return fmt.Errorf("id changed from %s to %s, expected no new upgrade", upgradeId, id)
						}
						return nil
					}),
				),
			},
			// Capella refuses to update a cancelled upgrade, so moving it must replace the resource
			{
				Config: globalProviderBlock + testAccClusterSelfServiceUpgradeResourceConfig(resourceName, versionId, queueAt),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccCheckClusterSelfServiceUpgradePending(resourceReference, versionId, queueAt),
					resource.TestCheckResourceAttrWith(resourceReference, "id", func(id string) error {
						if id == upgradeId {
							return fmt.Errorf("id is still the cancelled upgrade %s, expected a new upgrade", id)
						}
						return nil
					}),
				),
			},
			// Destroy cancels the new upgrade, which CheckDestroy asserts.
		},
	})
}

func testAccClusterSelfServiceUpgradeResourceConfig(resourceName, versionId, queueAt string) string {
	return fmt.Sprintf(`
resource "couchbase-capella_cluster_self_service_upgrade" "%[1]s" {
  organization_id = "%[2]s"
  project_id      = "%[3]s"
  cluster_id      = "%[4]s"
  version_id      = "%[5]s"
  queue_at        = "%[6]s"
}
`, resourceName, globalOrgId, globalProjectId, globalClusterId, versionId, queueAt)
}

// testAccCheckClusterSelfServiceUpgradePending asserts the state holds a pending upgrade with these
// values, and that Capella holds them too.
func testAccCheckClusterSelfServiceUpgradePending(resourceReference, versionId, queueAt string) resource.TestCheckFunc {
	return resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
		resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
		resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
		resource.TestCheckResourceAttr(resourceReference, "version_id", versionId),
		resource.TestCheckResourceAttr(resourceReference, "queue_at", queueAt),
		resource.TestCheckResourceAttr(resourceReference, "current_state", "pending"),
		resource.TestCheckNoResourceAttr(resourceReference, "completed_at"),
		resource.TestCheckResourceAttrWith(resourceReference, "id", func(id string) error {
			upgrade, err := getClusterSelfServiceUpgrade(context.Background(), id)
			if err != nil {
				return err
			}
			if upgrade.VersionId == nil || *upgrade.VersionId != versionId {
				return fmt.Errorf("capella does not hold version %s for upgrade %s", versionId, id)
			}
			if upgrade.QueueAt == nil || upgrade.QueueAt.Format(time.RFC3339) != queueAt {
				return fmt.Errorf("capella holds queueAt %v for upgrade %s, expected %s", upgrade.QueueAt, id, queueAt)
			}
			return nil
		}),
	)
}

// testAccCheckClusterSelfServiceUpgradeCancelled asserts destroy cancelled the upgrade, so the shared
// cluster is not upgraded.
func testAccCheckClusterSelfServiceUpgradeCancelled(resourceReference string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		rs, ok := state.RootModule().Resources[resourceReference]
		if !ok {
			return fmt.Errorf("resource %s not found in state", resourceReference)
		}
		upgrade, err := getClusterSelfServiceUpgrade(context.Background(), rs.Primary.ID)
		if err != nil {
			return err
		}
		if upgrade.CurrentState != "cancelled" {
			return fmt.Errorf("upgrade %s is %s after destroy, expected cancelled", upgrade.Id, upgrade.CurrentState)
		}
		return nil
	}
}

// getClusterSelfServiceUpgrade reads the upgrade through its maintenance record, as clusters have no
// get upgrade endpoint.
func getClusterSelfServiceUpgrade(ctx context.Context, upgradeId string) (*cluster_maintenance.GetMaintenanceResponse, error) {
	cfg := api.EndpointCfg{Url: clusterURL() + "/maintenances/" + upgradeId, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := globalClient.ExecuteWithRetry(ctx, cfg, nil, globalToken, nil)
	if err != nil {
		return nil, err
	}
	var upgrade cluster_maintenance.GetMaintenanceResponse
	if err = json.Unmarshal(response.Body, &upgrade); err != nil {
		return nil, err
	}
	return &upgrade, nil
}

// cancelClusterSelfServiceUpgrade cancels an upgrade through the API, as a user would in the UI.
func cancelClusterSelfServiceUpgrade(ctx context.Context, upgradeId string) error {
	cfg := api.EndpointCfg{Url: clusterURL() + "/selfServiceUpgrades/" + upgradeId, Method: http.MethodDelete, SuccessStatus: http.StatusNoContent}
	_, err := globalClient.ExecuteWithRetry(ctx, cfg, nil, globalToken, nil)
	return err
}
