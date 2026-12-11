package acceptance_tests

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// selfServiceUpgradeNowTimeout bounds the wait for an App Service upgrade to finish. It stays under
// the 60 minute go test timeout the Jenkins job uses for a single TEST_RUN.
const selfServiceUpgradeNowTimeout = 45 * time.Minute

// TestAccAppServiceSelfServiceUpgradeNow really upgrades an App Service: it creates the upgrade
// without queue_at, waits for it to complete, then changes the version. Capella only updates a
// pending upgrade, so the change must replace the finished one with a new upgrade, and destroying the
// finished one must not try to cancel it.
//
// It only runs against the dedicated out-of-date App Service the Jenkins setup provisions, never the
// shared one. It upgrades to the lowest available version so the highest stays available for the
// replacement. Its file name sorts after the other self-service upgrade tests, so in a full run it
// goes last and they still see every version; run out of order, they skip rather than fail.
func TestAccAppServiceSelfServiceUpgradeNow(t *testing.T) {
	skipUnlessAcceptance(t)

	fixture := ssuFixture()
	if !fixture.Dedicated {
		t.Skipf("needs the dedicated out-of-date App Service exported as %s: this test really upgrades it", envSelfServiceUpgradeAppServiceId)
	}

	versions, err := listAvailableSelfServiceUpgradeVersions(context.Background())
	if err != nil {
		t.Fatalf("could not list the available versions of app service %s: %v", fixture.AppServiceId, err)
	}
	if len(versions) < 2 {
		t.Skipf("app service %s has %d available self-service upgrade versions, need 2", fixture.AppServiceId, len(versions))
	}
	versionIds := make([]string, 0, len(versions))
	for _, v := range versions {
		versionIds = append(versionIds, v.Id)
	}
	sort.Slice(versionIds, func(i, j int) bool { return compareAppServiceVersionIds(versionIds[i], versionIds[j]) < 0 })
	nowVersionId, laterVersionId := versionIds[0], versionIds[len(versionIds)-1]

	resourceName := randomStringWithPrefix("tf_acc_app_service_self_service_upgrade_")
	resourceReference := "couchbase-capella_app_service_self_service_upgrade." + resourceName

	// The API accepts a queue time at most 7 days ahead.
	laterQueueAt := time.Now().UTC().Truncate(time.Minute).Add(5 * 24 * time.Hour).Format(time.RFC3339)

	var finishedId string
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckAppServiceSelfServiceUpgradeCancelled(resourceReference),
		Steps: []resource.TestStep{
			// Upgrade now: queue_at is computed from Capella's queue time.
			{
				Config: testAccAppServiceSelfServiceUpgradeNowConfig(resourceName, nowVersionId),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "version_id", nowVersionId),
					resource.TestCheckResourceAttrSet(resourceReference, "queue_at"),
					resource.TestCheckResourceAttrWith(resourceReference, "id", func(id string) error {
						finishedId = id
						return nil
					}),
					testAccWaitForSelfServiceUpgradeState(resourceReference, "completed", selfServiceUpgradeNowTimeout),
				),
			},
			// Refreshing picks up the completion without planning any change, even though queue_at
			// is not configured.
			{
				Config: testAccAppServiceSelfServiceUpgradeNowConfig(resourceName, nowVersionId),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(resourceReference, "id", func(id string) error {
						if id != finishedId {
							return fmt.Errorf("id changed from %s to %s, expected the same upgrade", finishedId, id)
						}
						return nil
					}),
					resource.TestCheckResourceAttr(resourceReference, "current_state", "completed"),
					resource.TestCheckResourceAttrSet(resourceReference, "completed_at"),
				),
			},
			// A version change after completion replaces the finished upgrade with a new one.
			{
				Config: testAccAppServiceSelfServiceUpgradeResourceConfig(resourceName, laterVersionId, laterQueueAt),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "version_id", laterVersionId),
					resource.TestCheckResourceAttr(resourceReference, "queue_at", laterQueueAt),
					resource.TestCheckResourceAttr(resourceReference, "current_state", "pending"),
					resource.TestCheckResourceAttrWith(resourceReference, "id", func(id string) error {
						if id == finishedId {
							return fmt.Errorf("id is still the finished upgrade %s, expected a new upgrade", id)
						}
						return nil
					}),
					testAccCheckFinishedSelfServiceUpgradeKept(func() string { return finishedId }, "completed"),
				),
			},
			// Destroy cancels the new pending upgrade, which CheckDestroy asserts.
		},
	})
}

// testAccCheckFinishedSelfServiceUpgradeKept asserts the replaced upgrade was left as it was:
// destroying a finished upgrade only removes it from the state, it must not be cancelled.
func testAccCheckFinishedSelfServiceUpgradeKept(upgradeId func() string, want string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		upgrade, err := getAppServiceSelfServiceUpgrade(context.Background(), upgradeId())
		if err != nil {
			return fmt.Errorf("finished upgrade %s must survive its replacement: %w", upgradeId(), err)
		}
		if upgrade.CurrentState != want {
			return fmt.Errorf("finished upgrade %s is %s after its replacement, expected %s", upgrade.Id, upgrade.CurrentState, want)
		}
		return nil
	}
}
