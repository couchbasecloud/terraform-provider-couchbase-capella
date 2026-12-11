package acceptance_tests

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/appservice_maintenance"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/appservice_self_service_upgrade"
)

// TestAccAppServiceSelfServiceUpgradeInvalidInputs asks for upgrades the API must refuse: a version
// that is not offered, and queue times outside the 7 day window. The queue time in the past only runs
// on a dedicated fixture, because an API that took it as "now" would upgrade the App Service.
func TestAccAppServiceSelfServiceUpgradeInvalidInputs(t *testing.T) {
	skipUnlessAcceptance(t)
	fx := ssuFixture()
	versions, err := listAvailableSelfServiceUpgradeVersions(context.Background())
	if err != nil {
		t.Fatalf("could not list the available versions of app service %s: %v", fx.AppServiceId, err)
	}
	if len(versions) == 0 {
		t.Skip("no self-service upgrade version is available for app service " + fx.AppServiceId)
	}
	started := time.Now().UTC()
	t.Cleanup(func() { cancelSelfServiceUpgradesCreatedSince(t, started) })

	now := started.Truncate(time.Minute)
	// The summary alone is emitted for every create failure, so each case also requires a 4xx
	// rejection whose message names the field at fault. The provider's own detail text names neither.
	rejected := func(keyword string) *regexp.Regexp {
		return regexp.MustCompile(`(?s)Error creating App Service self-service upgrade.*"httpStatusCode":4(00|04|22).*(?i:` + keyword + `)`)
	}
	versionRejected, queueAtRejected := rejected("version"), rejected("queue")
	steps := []resource.TestStep{
		{
			Config:      testAccAppServiceSelfServiceUpgradeResourceConfig(randomStringWithPrefix("tf_acc_ssu_"), "0.0.0-0.0.0", now.Add(5*24*time.Hour).Format(time.RFC3339)),
			ExpectError: versionRejected,
		},
		{
			Config:      testAccAppServiceSelfServiceUpgradeResourceConfig(randomStringWithPrefix("tf_acc_ssu_"), versions[0].Id, now.Add(8*24*time.Hour).Format(time.RFC3339)),
			ExpectError: queueAtRejected,
		},
	}
	if fx.Dedicated {
		steps = append(steps, resource.TestStep{
			Config:      testAccAppServiceSelfServiceUpgradeResourceConfig(randomStringWithPrefix("tf_acc_ssu_"), versions[0].Id, now.Add(-time.Hour).Format(time.RFC3339)),
			ExpectError: queueAtRejected,
		})
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps:                    steps,
	})
}

// TestAccAppServiceSelfServiceUpgradeDrift changes a pending upgrade outside Terraform, then removes
// queue_at from the config. The drift must plan an update back, and the removal must plan nothing,
// since queue_at is computed and only a create without it upgrades now.
func TestAccAppServiceSelfServiceUpgradeDrift(t *testing.T) {
	skipUnlessAcceptance(t)
	fx := ssuFixture()
	versions, err := listAvailableSelfServiceUpgradeVersions(context.Background())
	if err != nil {
		t.Fatalf("could not list the available versions of app service %s: %v", fx.AppServiceId, err)
	}
	if len(versions) == 0 {
		t.Skip("no self-service upgrade version is available for app service " + fx.AppServiceId)
	}
	versionId := versions[0].Id

	resourceName := randomStringWithPrefix("tf_acc_app_service_self_service_upgrade_")
	resourceReference := "couchbase-capella_app_service_self_service_upgrade." + resourceName
	now := time.Now().UTC().Truncate(time.Minute)
	queueAt := now.Add(5 * 24 * time.Hour)
	outOfBand := now.Add(6 * 24 * time.Hour)
	config := testAccAppServiceSelfServiceUpgradeResourceConfig(resourceName, versionId, queueAt.Format(time.RFC3339))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckAppServiceSelfServiceUpgradeCancelled(resourceReference),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr(resourceReference, "current_state", "pending"),
			},
			{
				PreConfig: func() {
					if err := updateSelfServiceUpgradeOutOfBand(versionId, outOfBand); err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "queue_at", queueAt.Format(time.RFC3339)),
					testAccCheckRemoteSelfServiceUpgradeQueueAt(resourceReference, queueAt),
				),
			},
			{
				Config: testAccAppServiceSelfServiceUpgradeNowConfig(resourceName, versionId),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "queue_at", queueAt.Format(time.RFC3339)),
					resource.TestCheckResourceAttr(resourceReference, "current_state", "pending"),
				),
			},
		},
	})
}

// updateSelfServiceUpgradeOutOfBand changes the pending upgrade through the public API, as a user would
// in the UI. PreConfig cannot see the state, so it finds the upgrade in the list: the App Service holds
// at most one pending upgrade, and these tests run one at a time.
func updateSelfServiceUpgradeOutOfBand(versionId string, queueAt time.Time) error {
	upgrades, err := listSelfServiceUpgrades(context.Background())
	if err != nil {
		return err
	}
	for _, u := range upgrades {
		if u.CurrentState != "pending" {
			continue
		}
		cfg := api.EndpointCfg{Url: appServiceSelfServiceUpgradesURL() + "/" + u.Id, Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
		_, err := globalClient.ExecuteWithRetry(context.Background(), cfg,
			appservice_self_service_upgrade.UpdateRequest{VersionId: versionId, QueueAt: queueAt}, globalToken, nil)
		return err
	}
	return errors.New("no pending self-service upgrade to change outside Terraform")
}

func testAccCheckRemoteSelfServiceUpgradeQueueAt(resourceReference string, want time.Time) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		attrs, err := appServiceSelfServiceUpgradeAttributes(state, resourceReference)
		if err != nil {
			return err
		}
		return testAccCheckSelfServiceUpgradeQueueAt(attrs["id"], want)(state)
	}
}

func listSelfServiceUpgrades(ctx context.Context) ([]appservice_maintenance.GetMaintenanceResponse, error) {
	cfg := api.EndpointCfg{Url: appServiceSelfServiceUpgradesURL(), Method: http.MethodGet, SuccessStatus: http.StatusOK}
	return api.GetPaginated[[]appservice_maintenance.GetMaintenanceResponse](ctx, globalClient, globalToken, cfg, "")
}

// cancelSelfServiceUpgradesCreatedSince cancels any pending upgrade a failed assertion left behind,
// so an API that wrongly accepted the request does not upgrade the shared App Service.
func cancelSelfServiceUpgradesCreatedSince(t *testing.T, since time.Time) {
	upgrades, err := listSelfServiceUpgrades(context.Background())
	if err != nil {
		t.Errorf("could not list the self-service upgrades to clean up: %v", err)
		return
	}
	for _, u := range upgrades {
		if u.CurrentState != "pending" || u.Audit.CreatedAt.Before(since) {
			continue
		}
		t.Errorf("the API accepted self-service upgrade %s; cancelling it", u.Id)
		if err := cancelAppServiceSelfServiceUpgrade(context.Background(), u.Id); err != nil {
			t.Errorf("could not cancel self-service upgrade %s: %v", u.Id, err)
		}
	}
}
