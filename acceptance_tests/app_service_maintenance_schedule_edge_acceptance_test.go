package acceptance_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/appservice_maintenance"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/appservice_self_service_upgrade"
)

// TestAccAppServiceMaintenancesDataSourceMatchesAPI compares every listed maintenance with the
// public list endpoint, so a mapping bug in the data source cannot hide behind a non-empty count.
// It runs serially: the reschedule tests move the same maintenance, and in CI the parallel shard runs
// at the same time as the serial one.
func TestAccAppServiceMaintenancesDataSourceMatchesAPI(t *testing.T) {
	skipUnlessAcceptance(t)
	dataSourceName := randomStringWithPrefix("tf_acc_app_service_maintenances_")
	dataSourceReference := "data.couchbase-capella_app_service_maintenances." + dataSourceName

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: globalProviderBlock + testAccAppServiceMaintenancesDataSourceConfig(dataSourceName),
				Check:  testAccCheckMaintenancesMatchAPI(dataSourceReference, maintenanceFixture()),
			},
		},
	})
}

// TestAccAppServiceMaintenanceScheduleInvalidQueueAt asks for a queue time in the past and one after
// reschedule_by. Both must fail without moving the maintenance, and a config with the current queue
// time must then adopt it without a reschedule.
func TestAccAppServiceMaintenanceScheduleInvalidQueueAt(t *testing.T) {
	skipUnlessAcceptance(t)
	fx := maintenanceFixture()
	maintenance, err := findReschedulableAppServiceMaintenance(context.Background())
	if err != nil {
		t.Fatalf("could not list the maintenance of app service %s: %v", fx.AppServiceId, err)
	}
	if maintenance == nil {
		t.Skip("no reschedulable maintenance on app service " + fx.AppServiceId)
	}
	original := maintenance.QueueAt.UTC()
	t.Cleanup(func() { restoreMaintenanceQueueAt(t, fx, maintenance.Id, original) })

	resourceName := randomStringWithPrefix("tf_acc_app_service_maintenance_schedule_")
	resourceReference := "couchbase-capella_app_service_maintenance_schedule." + resourceName
	past := time.Now().UTC().Add(-time.Hour).Truncate(time.Minute).Format(time.RFC3339)
	afterRescheduleBy := maintenance.RescheduleBy.UTC().Add(time.Hour).Truncate(time.Minute).Format(time.RFC3339)
	// The summary alone is emitted for any failure, a 403 or 500 included, which leaves the queue time
	// unchanged too; so each rejection must be a validation status from the API.
	rescheduleError := regexp.MustCompile(`(?s)Error rescheduling App Service maintenance.*"httpStatusCode":4(00|09|22)`)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckAppServiceMaintenanceStillExists(maintenance.Id),
		Steps: []resource.TestStep{
			{
				Config:      appServiceMaintenanceScheduleConfigFor(fx, resourceName, maintenance.Id, past),
				ExpectError: rescheduleError,
			},
			{
				PreConfig:   func() { requireMaintenanceQueueAt(t, fx, maintenance.Id, original) },
				Config:      appServiceMaintenanceScheduleConfigFor(fx, resourceName, maintenance.Id, afterRescheduleBy),
				ExpectError: rescheduleError,
			},
			{
				// The apply below reschedules any other time, so the rejected request is checked first.
				PreConfig: func() { requireMaintenanceQueueAt(t, fx, maintenance.Id, original) },
				Config:    appServiceMaintenanceScheduleConfigFor(fx, resourceName, maintenance.Id, original.Format(time.RFC3339)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "maintenance_id", maintenance.Id),
					resource.TestCheckResourceAttr(resourceReference, "current_state", "pending"),
					testAccCheckRemoteMaintenanceQueueAt(fx, maintenance.Id, original),
				),
			},
		},
	})
}

// TestAccAppServiceMaintenanceScheduleNotFound points the resource at a maintenance that does not
// exist, which must fail with the guidance to pick one from the data source.
func TestAccAppServiceMaintenanceScheduleNotFound(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_app_service_maintenance_schedule_")
	queueAt := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Minute).Format(time.RFC3339)

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      appServiceMaintenanceScheduleConfigFor(maintenanceFixture(), resourceName, uuid.NewString(), queueAt),
				ExpectError: regexp.MustCompile("App Service maintenance not found"),
			},
		},
	})
}

// TestAccAppServiceMaintenanceScheduleInvalidRFC3339 checks queue_at is validated at plan time on
// both resources that take it.
func TestAccAppServiceMaintenanceScheduleInvalidRFC3339(t *testing.T) {
	invalid := regexp.MustCompile("Invalid RFC3339 String Value")
	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      appServiceMaintenanceScheduleConfigFor(maintenanceFixture(), randomStringWithPrefix("tf_acc_schedule_"), uuid.NewString(), "2026-13-01 10:00"),
				PlanOnly:    true,
				ExpectError: invalid,
			},
			{
				Config:      testAccAppServiceSelfServiceUpgradeResourceConfig(randomStringWithPrefix("tf_acc_ssu_"), "3.3.9-1.0.0", "tomorrow"),
				PlanOnly:    true,
				ExpectError: invalid,
			},
		},
	})
}

// TestAccAppServiceMaintenanceScheduleDrift moves the maintenance outside Terraform. The next plan
// must update it back to the configured queue time.
func TestAccAppServiceMaintenanceScheduleDrift(t *testing.T) {
	skipUnlessAcceptance(t)
	fx := maintenanceFixture()
	maintenance, err := findReschedulableAppServiceMaintenance(context.Background())
	if err != nil {
		t.Fatalf("could not list the maintenance of app service %s: %v", fx.AppServiceId, err)
	}
	if maintenance == nil {
		t.Skip("no reschedulable maintenance on app service " + fx.AppServiceId)
	}
	original := maintenance.QueueAt.UTC()
	t.Cleanup(func() { restoreMaintenanceQueueAt(t, fx, maintenance.Id, original) })

	// Both times sit between the current queue time and reschedule_by.
	window := maintenance.RescheduleBy.Sub(original)
	configured := original.Add(window / 3).Truncate(time.Minute)
	outOfBand := original.Add(2 * window / 3).Truncate(time.Minute)
	if !configured.After(original) || !outOfBand.After(configured) {
		t.Skip("the maintenance window is too short to move the queue time twice")
	}

	resourceName := randomStringWithPrefix("tf_acc_app_service_maintenance_schedule_")
	resourceReference := "couchbase-capella_app_service_maintenance_schedule." + resourceName
	config := appServiceMaintenanceScheduleConfigFor(fx, resourceName, maintenance.Id, configured.Format(time.RFC3339))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckAppServiceMaintenanceStillExists(maintenance.Id),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check:  testAccCheckRemoteMaintenanceQueueAt(fx, maintenance.Id, configured),
			},
			{
				PreConfig: func() {
					if err := rescheduleAppServiceMaintenance(context.Background(), fx, maintenance.Id, outOfBand); err != nil {
						t.Fatalf("could not move maintenance %s outside Terraform: %v", maintenance.Id, err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "queue_at", configured.Format(time.RFC3339)),
					testAccCheckRemoteMaintenanceQueueAt(fx, maintenance.Id, configured),
				),
			},
		},
	})
}

// TestAccAppServiceMaintenanceScheduleSelfServiceUpgradeRecord adopts a self-service upgrade with the
// schedule resource, which the PRD says manages both customer and Couchbase initiated records.
// Rescheduling it must move the upgrade's queue time, and destroy must leave the upgrade pending.
func TestAccAppServiceMaintenanceScheduleSelfServiceUpgradeRecord(t *testing.T) {
	skipUnlessAcceptance(t)
	ctx := context.Background()
	fx := ssuFixture()
	versions := availableSelfServiceUpgradeVersionsOrSkip(t)
	if len(versions) == 0 {
		t.Skip("no self-service upgrade version is available for app service " + fx.AppServiceId)
	}

	now := time.Now().UTC().Truncate(time.Minute)
	upgradeId, err := createAppServiceSelfServiceUpgrade(ctx, versions[0].Id, now.Add(5*24*time.Hour))
	if err != nil {
		t.Fatalf("could not create a self-service upgrade on app service %s: %v", fx.AppServiceId, err)
	}
	t.Cleanup(func() {
		if err := cancelAppServiceSelfServiceUpgrade(context.Background(), upgradeId); err != nil {
			t.Errorf("could not cancel self-service upgrade %s: %v", upgradeId, err)
		}
	})
	// The POST returns 202 before the record is readable, and the schedule resource fails on a 404.
	if err := waitForAppServiceMaintenance(ctx, fx, upgradeId, 2*time.Minute); err != nil {
		t.Fatal(err)
	}

	resourceName := randomStringWithPrefix("tf_acc_app_service_maintenance_schedule_")
	resourceReference := "couchbase-capella_app_service_maintenance_schedule." + resourceName
	rescheduled := now.Add(6 * 24 * time.Hour)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckSelfServiceUpgradeState(upgradeId, "pending"),
		Steps: []resource.TestStep{
			{
				Config: appServiceMaintenanceScheduleConfigFor(fx, resourceName, upgradeId, rescheduled.Format(time.RFC3339)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "maintenance_id", upgradeId),
					resource.TestCheckResourceAttr(resourceReference, "version_id", versions[0].Id),
					resource.TestCheckResourceAttr(resourceReference, "current_state", "pending"),
					resource.TestCheckResourceAttrSet(resourceReference, "initiated_by"),
					resource.TestCheckResourceAttrSet(resourceReference, "kind"),
					testAccCheckRemoteMaintenanceQueueAt(fx, upgradeId, rescheduled),
					testAccCheckSelfServiceUpgradeQueueAt(upgradeId, rescheduled),
				),
			},
			{
				ResourceName:                         resourceReference,
				ImportStateId:                        appServiceMaintenanceScheduleImportIdFor(fx, upgradeId),
				ImportState:                          true,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "maintenance_id",
				// A self-service maintenance moves reschedule_by on every read.
				ImportStateVerifyIgnore: []string{"reschedule_by"},
			},
		},
	})
}

func appServiceMaintenanceScheduleConfigFor(fx appServiceFixture, resourceName, maintenanceId, queueAt string) string {
	return fmt.Sprintf(`
%[1]s

resource "couchbase-capella_app_service_maintenance_schedule" "%[2]s" {
  organization_id = "%[3]s"
  project_id      = "%[4]s"
  cluster_id      = "%[5]s"
  app_service_id  = "%[6]s"
  maintenance_id  = "%[7]s"
  queue_at        = "%[8]s"
}
`, globalProviderBlock, resourceName, globalOrgId, fx.ProjectId, fx.ClusterId, fx.AppServiceId, maintenanceId, queueAt)
}

func appServiceMaintenanceScheduleImportIdFor(fx appServiceFixture, maintenanceId string) string {
	return fmt.Sprintf("organization_id=%s,project_id=%s,cluster_id=%s,app_service_id=%s,maintenance_id=%s",
		globalOrgId, fx.ProjectId, fx.ClusterId, fx.AppServiceId, maintenanceId)
}

func appServiceMaintenanceURLFor(fx appServiceFixture, maintenanceId string) string {
	return fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/maintenances/%s",
		globalHost, globalOrgId, fx.ProjectId, fx.ClusterId, fx.AppServiceId, url.PathEscape(maintenanceId))
}

func getAppServiceMaintenance(ctx context.Context, fx appServiceFixture, maintenanceId string) (*appservice_maintenance.GetMaintenanceResponse, error) {
	cfg := api.EndpointCfg{Url: appServiceMaintenanceURLFor(fx, maintenanceId), Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := globalClient.ExecuteWithRetry(ctx, cfg, nil, globalToken, nil)
	if err != nil {
		return nil, err
	}
	var m appservice_maintenance.GetMaintenanceResponse
	if err = json.Unmarshal(response.Body, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// rescheduleAppServiceMaintenance moves a maintenance through the public API, as a user would in the UI.
func rescheduleAppServiceMaintenance(ctx context.Context, fx appServiceFixture, maintenanceId string, queueAt time.Time) error {
	cfg := api.EndpointCfg{Url: appServiceMaintenanceURLFor(fx, maintenanceId), Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	_, err := globalClient.ExecuteWithRetry(ctx, cfg, appservice_maintenance.RescheduleMaintenanceRequest{QueueAt: queueAt}, globalToken, nil)
	return err
}

// restoreMaintenanceQueueAt puts the shared maintenance back where the test found it, so the next
// test still finds it reschedulable.
func restoreMaintenanceQueueAt(t *testing.T, fx appServiceFixture, maintenanceId string, queueAt time.Time) {
	ctx := context.Background()
	m, err := getAppServiceMaintenance(ctx, fx, maintenanceId)
	if err != nil {
		t.Errorf("could not read maintenance %s to restore it: %v", maintenanceId, err)
		return
	}
	if m.QueueAt != nil && m.QueueAt.Equal(queueAt) {
		return
	}
	if err := rescheduleAppServiceMaintenance(ctx, fx, maintenanceId, queueAt); err != nil {
		t.Errorf("could not restore maintenance %s to %s: %v", maintenanceId, queueAt.Format(time.RFC3339), err)
	}
}

func testAccCheckRemoteMaintenanceQueueAt(fx appServiceFixture, maintenanceId string, want time.Time) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		m, err := getAppServiceMaintenance(context.Background(), fx, maintenanceId)
		if err != nil {
			return err
		}
		if m.QueueAt == nil || !m.QueueAt.Equal(want) {
			return fmt.Errorf("maintenance %s is queued at %v in Capella, expected %s", maintenanceId, m.QueueAt, want.Format(time.RFC3339))
		}
		return nil
	}
}

// testAccCheckMaintenancesMatchAPI checks the data source lists the same maintenance as the API,
// attribute by attribute. Order is not compared.
func testAccCheckMaintenancesMatchAPI(dataSourceReference string, fx appServiceFixture) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		attrs, err := appServiceSelfServiceUpgradeAttributes(state, dataSourceReference)
		if err != nil {
			return err
		}
		listURL := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/maintenances",
			globalHost, globalOrgId, fx.ProjectId, fx.ClusterId, fx.AppServiceId)
		cfg := api.EndpointCfg{Url: listURL, Method: http.MethodGet, SuccessStatus: http.StatusOK}
		want, err := api.GetPaginated[[]appservice_maintenance.GetMaintenanceResponse](context.Background(), globalClient, globalToken, cfg, "")
		if err != nil {
			return err
		}
		if got := attrs["data.#"]; got != fmt.Sprint(len(want)) {
			return fmt.Errorf("data source lists %s maintenance, the API lists %d", got, len(want))
		}

		listed := map[string]int{}
		for i := range want {
			listed[attrs[fmt.Sprintf("data.%d.id", i)]] = i
		}
		for _, m := range want {
			i, ok := listed[m.Id]
			if !ok {
				return fmt.Errorf("maintenance %s is missing from %s", m.Id, dataSourceReference)
			}
			prefix := fmt.Sprintf("data.%d.", i)
			expected := map[string]string{"kind": m.Type, "initiated_by": m.InitiatedBy, "current_state": m.CurrentState}
			if m.VersionId != nil {
				expected["version_id"] = *m.VersionId
			} else {
				expected["version_id"] = ""
			}
			expected["audit.created_by"] = m.Audit.CreatedBy
			expected["audit.modified_by"] = m.Audit.ModifiedBy
			expected["audit.version"] = fmt.Sprint(m.Audit.Version)
			for name, value := range expected {
				if attrs[prefix+name] != value {
					return fmt.Errorf("maintenance %s: %s is %q, the API has %q", m.Id, name, attrs[prefix+name], value)
				}
			}
			if err := sameInstant(m.Id, "queue_at", attrs[prefix+"queue_at"], m.QueueAt); err != nil {
				return err
			}
			if err := sameInstant(m.Id, "completed_at", attrs[prefix+"completed_at"], m.CompletedAt); err != nil {
				return err
			}
			createdAt, modifiedAt := m.Audit.CreatedAt, m.Audit.ModifiedAt
			if err := sameInstant(m.Id, "audit.created_at", attrs[prefix+"audit.created_at"], &createdAt); err != nil {
				return err
			}
			if err := sameInstant(m.Id, "audit.modified_at", attrs[prefix+"audit.modified_at"], &modifiedAt); err != nil {
				return err
			}
		}
		return nil
	}
}

func sameInstant(maintenanceId, name, got string, want *time.Time) error {
	if want == nil {
		if got != "" {
			return fmt.Errorf("maintenance %s: %s is %q, the API has none", maintenanceId, name, got)
		}
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, got)
	if err != nil {
		// Audit timestamps are stored in time.Time.String() form, see NewCouchbaseAuditData.
		parsed, err = time.Parse("2006-01-02 15:04:05.999999999 -0700 MST", got)
	}
	if err != nil || !parsed.Equal(*want) {
		return fmt.Errorf("maintenance %s: %s is %q, the API has %s", maintenanceId, name, got, want.Format(time.RFC3339))
	}
	return nil
}

// createAppServiceSelfServiceUpgrade queues an upgrade through the public API, as a user would in the UI.
func createAppServiceSelfServiceUpgrade(ctx context.Context, versionId string, queueAt time.Time) (string, error) {
	cfg := api.EndpointCfg{Url: appServiceSelfServiceUpgradesURL(), Method: http.MethodPost, SuccessStatus: http.StatusAccepted}
	request := appservice_self_service_upgrade.CreateRequest{VersionId: versionId, QueueAt: &queueAt}
	response, err := globalClient.ExecuteWithRetry(ctx, cfg, request, globalToken, nil)
	if err != nil {
		return "", err
	}
	var created appservice_self_service_upgrade.CreateResponse
	if err = json.Unmarshal(response.Body, &created); err != nil {
		return "", err
	}
	return created.Id, nil
}

func testAccCheckSelfServiceUpgradeQueueAt(upgradeId string, want time.Time) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		upgrade, err := getAppServiceSelfServiceUpgrade(context.Background(), upgradeId)
		if err != nil {
			return err
		}
		if upgrade.QueueAt == nil || !upgrade.QueueAt.Equal(want) {
			return fmt.Errorf("self-service upgrade %s is queued at %v, expected %s", upgradeId, upgrade.QueueAt, want.Format(time.RFC3339))
		}
		return nil
	}
}

func testAccCheckSelfServiceUpgradeState(upgradeId, want string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		upgrade, err := getAppServiceSelfServiceUpgrade(context.Background(), upgradeId)
		if err != nil {
			return err
		}
		if upgrade.CurrentState != want {
			return fmt.Errorf("self-service upgrade %s is %s, expected %s", upgradeId, upgrade.CurrentState, want)
		}
		return nil
	}
}

// requireMaintenanceQueueAt stops the test unless Capella still queues the maintenance at want.
func requireMaintenanceQueueAt(t *testing.T, fx appServiceFixture, maintenanceId string, want time.Time) {
	t.Helper()
	if err := testAccCheckRemoteMaintenanceQueueAt(fx, maintenanceId, want)(nil); err != nil {
		t.Fatalf("a rejected reschedule changed the maintenance: %v", err)
	}
}

// waitForAppServiceMaintenance polls until the maintenance can be read, or timeout passes.
func waitForAppServiceMaintenance(ctx context.Context, fx appServiceFixture, maintenanceId string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		_, err := getAppServiceMaintenance(ctx, fx, maintenanceId)
		if err == nil {
			return nil
		}
		if notFound, _ := api.CheckResourceNotFoundError(err); !notFound && !retryableAPIError(err) {
			return fmt.Errorf("could not read maintenance %s: %w", maintenanceId, err)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("maintenance %s was not readable after %s: %w", maintenanceId, timeout, err)
		}
		time.Sleep(5 * time.Second)
	}
}
