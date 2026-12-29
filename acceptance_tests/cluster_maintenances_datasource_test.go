package acceptance_tests

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
)

// TestAccDatasourceClusterMaintenancesMatchesAPI compares every listed maintenance with the public
// list endpoint, so a mapping bug in the data source cannot hide behind a non-empty count. It runs
// serially so that no other test moves the cluster's maintenance between the two reads.
func TestAccDatasourceClusterMaintenancesMatchesAPI(t *testing.T) {
	dataSourceName := randomStringWithPrefix("tf_acc_cluster_maintenances_")
	dataSourceReference := "data.couchbase-capella_cluster_maintenances." + dataSourceName

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: globalProviderBlock + testAccClusterMaintenancesDataSourceConfig(dataSourceName),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(dataSourceReference, "organization_id", globalOrgId),
					resource.TestCheckResourceAttr(dataSourceReference, "project_id", globalProjectId),
					resource.TestCheckResourceAttr(dataSourceReference, "cluster_id", globalClusterId),
					testAccCheckClusterMaintenancesMatchAPI(dataSourceReference),
				),
			},
		},
	})
}

func testAccClusterMaintenancesDataSourceConfig(dataSourceName string) string {
	return fmt.Sprintf(`
data "couchbase-capella_cluster_maintenances" "%[1]s" {
  organization_id = "%[2]s"
  project_id      = "%[3]s"
  cluster_id      = "%[4]s"
}
`, dataSourceName, globalOrgId, globalProjectId, globalClusterId)
}

func clusterMaintenancesURL() string {
	return fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/maintenances", globalHost, globalOrgId, globalProjectId, globalClusterId)
}

func listClusterMaintenances(ctx context.Context) ([]cluster_maintenance.GetMaintenanceResponse, error) {
	cfg := api.EndpointCfg{Url: clusterMaintenancesURL(), Method: http.MethodGet, SuccessStatus: http.StatusOK}
	return api.GetPaginated[[]cluster_maintenance.GetMaintenanceResponse](ctx, globalClient, globalToken, cfg, "")
}

// testAccCheckClusterMaintenancesMatchAPI asserts the data source lists the same maintenance as the
// API, in the same order, attribute by attribute.
func testAccCheckClusterMaintenancesMatchAPI(dataSourceReference string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		attrs, err := appServiceSelfServiceUpgradeAttributes(state, dataSourceReference)
		if err != nil {
			return err
		}
		maintenances, err := listClusterMaintenances(context.Background())
		if err != nil {
			return err
		}
		if got := attrs["data.#"]; got != fmt.Sprint(len(maintenances)) {
			return fmt.Errorf("data source lists %s maintenance, the API lists %d", got, len(maintenances))
		}

		for i, m := range maintenances {
			prefix := fmt.Sprintf("data.%d.", i)
			// A null attribute is absent from attrs, so it reads as "".
			want := map[string]string{
				"id":                             m.Id,
				"title":                          m.Title,
				"description":                    m.Description,
				"priority":                       m.Priority,
				"initiated_by":                   m.InitiatedBy,
				"current_state":                  m.CurrentState,
				"version_id":                     "",
				"progress.current_step":          "",
				"progress.completion_percentage": "",
				"audit.created_by":               m.Audit.CreatedBy,
				"audit.modified_by":              m.Audit.ModifiedBy,
				"audit.version":                  fmt.Sprint(m.Audit.Version),
			}
			if m.VersionId != nil {
				want["version_id"] = *m.VersionId
			}
			var progressStart *time.Time
			if m.Progress != nil {
				want["progress.current_step"] = m.Progress.CurrentStep
				want["progress.completion_percentage"] = fmt.Sprint(m.Progress.CompletionPercentage)
				progressStart = &m.Progress.StartTime
			}
			if len(m.ReleaseNotes) > 0 {
				want["release_notes.#"] = fmt.Sprint(len(m.ReleaseNotes))
			}
			for j, note := range m.ReleaseNotes {
				want[fmt.Sprintf("release_notes.%d", j)] = note
			}
			for name, value := range want {
				if got := attrs[prefix+name]; got != value {
					return fmt.Errorf("maintenance %s: %s is %q, the API has %q", m.Id, name, got, value)
				}
			}

			for name, value := range map[string]*time.Time{
				"queue_at":              m.QueueAt,
				"window.start_date":     &m.Window.StartDate,
				"window.end_date":       &m.Window.EndDate,
				"self_service_end_date": m.SelfServiceEndDate,
				"progress.start_time":   progressStart,
				"completed_at":          m.CompletedAt,
			} {
				if err := sameInstant(m.Id, name, attrs[prefix+name], value); err != nil {
					return err
				}
			}
		}
		return nil
	}
}
