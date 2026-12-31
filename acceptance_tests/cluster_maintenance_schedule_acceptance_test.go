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

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
)

// TestAccClusterMaintenanceSchedule needs a pending or queued maintenance on the shared cluster,
// which the provider cannot create; it skips when there is none. It restores the original queue time.
func TestAccClusterMaintenanceSchedule(t *testing.T) {
	skipUnlessAcceptance(t)
	maintenance := reschedulableClusterMaintenanceOrSkip(t)
	t.Cleanup(func() { restoreClusterMaintenanceQueueAt(t, maintenance.Id, *maintenance.QueueAt) })

	resourceName := randomStringWithPrefix("tf_acc_cluster_maintenance_schedule_")
	resourceReference := "couchbase-capella_cluster_maintenance_schedule." + resourceName
	current := maintenance.QueueAt.UTC().Truncate(time.Second)
	// Halfway to the end of the window keeps the new time inside it.
	later := current.Add(maintenance.Window.EndDate.Sub(current) / 2).Truncate(time.Second)
	sameInstantWithOffset := current.In(time.FixedZone("+05:30", 5*60*60+30*60)).Format(time.RFC3339)

	expectUpdate := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate)},
	}
	checkSchedule := func(queueAt string, want time.Time) resource.TestCheckFunc {
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
			resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
			resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
			resource.TestCheckResourceAttr(resourceReference, "maintenance_id", maintenance.Id),
			resource.TestCheckResourceAttr(resourceReference, "queue_at", queueAt),
			resource.TestCheckResourceAttr(resourceReference, "title", maintenance.Title),
			resource.TestCheckResourceAttr(resourceReference, "initiated_by", maintenance.InitiatedBy),
			resource.TestMatchResourceAttr(resourceReference, "current_state", regexp.MustCompile(`^(pending|queued)$`)),
			resource.TestCheckResourceAttrSet(resourceReference, "window.end_date"),
			testAccCheckClusterMaintenanceQueueAt(maintenance.Id, want),
		)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		// Destroy must leave the maintenance and its queue time as they are.
		CheckDestroy: testAccCheckClusterMaintenanceQueueAt(maintenance.Id, later),
		Steps: []resource.TestStep{
			{
				Config: globalProviderBlock + testAccClusterMaintenanceScheduleConfig(resourceName, maintenance.Id, current.Format(time.RFC3339)),
				Check:  checkSchedule(current.Format(time.RFC3339), current),
			},
			{
				// Capella answers in UTC, so state must keep the configured offset.
				Config:           globalProviderBlock + testAccClusterMaintenanceScheduleConfig(resourceName, maintenance.Id, sameInstantWithOffset),
				ConfigPlanChecks: expectUpdate,
				Check:            checkSchedule(sameInstantWithOffset, current),
			},
			{
				Config:           globalProviderBlock + testAccClusterMaintenanceScheduleConfig(resourceName, maintenance.Id, later.Format(time.RFC3339)),
				ConfigPlanChecks: expectUpdate,
				Check:            checkSchedule(later.Format(time.RFC3339), later),
			},
			{
				ResourceName:      resourceReference,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateId: fmt.Sprintf("organization_id=%s,project_id=%s,cluster_id=%s,maintenance_id=%s",
					globalOrgId, globalProjectId, globalClusterId, maintenance.Id),
				ImportStateVerifyIdentifierAttribute: "maintenance_id",
			},
		},
	})
}

// TestAccClusterMaintenanceScheduleInvalidMaintenanceId needs no maintenance: the plan must fail.
func TestAccClusterMaintenanceScheduleInvalidMaintenanceId(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_cluster_maintenance_schedule_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      globalProviderBlock + testAccClusterMaintenanceScheduleConfig(resourceName, "not-a-uuid", "2030-01-01T00:00:00Z"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?s)maintenance_id.*must be a valid UUID`),
			},
		},
	})
}

func testAccClusterMaintenanceScheduleConfig(resourceName, maintenanceId, queueAt string) string {
	return fmt.Sprintf(`
resource "couchbase-capella_cluster_maintenance_schedule" "%[1]s" {
  organization_id = "%[2]s"
  project_id      = "%[3]s"
  cluster_id      = "%[4]s"
  maintenance_id  = "%[5]s"
  queue_at        = "%[6]s"
}
`, resourceName, globalOrgId, globalProjectId, globalClusterId, maintenanceId, queueAt)
}

// reschedulableClusterMaintenanceOrSkip finds a maintenance whose queue time stays in the future
// while the test runs, with room to move it later before the window ends.
func reschedulableClusterMaintenanceOrSkip(t *testing.T) *cluster_maintenance.GetMaintenanceResponse {
	t.Helper()
	maintenances, err := listClusterMaintenances(context.Background())
	if err != nil {
		t.Fatalf("could not list the maintenance of cluster %s: %v", globalClusterId, err)
	}
	earliest := time.Now().Add(30 * time.Minute)
	for i := range maintenances {
		m := &maintenances[i]
		if (m.CurrentState == "pending" || m.CurrentState == "queued") && m.QueueAt != nil &&
			m.QueueAt.After(earliest) && m.Window.EndDate.Sub(*m.QueueAt) >= 2*time.Minute {
			return m
		}
	}
	t.Skipf("cluster %s has no pending or queued maintenance at least 30 minutes ahead, with room before its window ends", globalClusterId)
	return nil
}

func getClusterMaintenance(ctx context.Context, maintenanceId string) (*cluster_maintenance.GetMaintenanceResponse, error) {
	cfg := api.EndpointCfg{Url: clusterMaintenancesURL() + "/" + url.PathEscape(maintenanceId), Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := globalClient.ExecuteWithRetry(ctx, cfg, nil, globalToken, nil)
	if err != nil {
		return nil, err
	}
	var m cluster_maintenance.GetMaintenanceResponse
	if err = json.Unmarshal(response.Body, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func testAccCheckClusterMaintenanceQueueAt(maintenanceId string, want time.Time) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		m, err := getClusterMaintenance(context.Background(), maintenanceId)
		if err != nil {
			return fmt.Errorf("could not read maintenance %s: %w", maintenanceId, err)
		}
		if m.QueueAt == nil || !m.QueueAt.Equal(want) {
			return fmt.Errorf("maintenance %s is queued at %v in Capella, expected %s", maintenanceId, m.QueueAt, want.Format(time.RFC3339))
		}
		return nil
	}
}

// restoreClusterMaintenanceQueueAt puts the shared maintenance back where the test found it.
func restoreClusterMaintenanceQueueAt(t *testing.T, maintenanceId string, queueAt time.Time) {
	ctx := context.Background()
	if err := testAccCheckClusterMaintenanceQueueAt(maintenanceId, queueAt)(nil); err == nil {
		return
	}
	cfg := api.EndpointCfg{Url: clusterMaintenancesURL() + "/" + url.PathEscape(maintenanceId), Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	if _, err := globalClient.ExecuteWithRetry(ctx, cfg, cluster_maintenance.RescheduleMaintenanceRequest{QueueAt: queueAt}, globalToken, nil); err != nil {
		t.Errorf("could not restore maintenance %s to %s: %v", maintenanceId, queueAt.Format(time.RFC3339), err)
	}
}
