package acceptance_tests

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/appservice_maintenance_window"
)

// TestAccAppServiceMaintenanceWindowDrift changes, then deletes, the window outside Terraform. The
// change must plan an update back to the config, and the deletion must plan a create. It runs serially
// for the same reason as TestAccAppServiceMaintenanceWindow.
func TestAccAppServiceMaintenanceWindowDrift(t *testing.T) {
	skipWithoutMaintenanceAppService(t)
	resourceName := randomStringWithPrefix("tf_acc_app_service_maintenance_window_")
	resourceReference := "couchbase-capella_app_service_maintenance_window." + resourceName
	config := globalProviderBlock + testAccAppServiceMaintenanceWindowResourceConfig(resourceName, "tuesday", 4, 15)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		PreCheck: func() {
			if err := deleteAppServiceMaintenanceWindow(context.Background()); err != nil {
				t.Fatalf("could not clear the maintenance window of app service %s: %s", maintenanceFixture().AppServiceId, err)
			}
		},
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				PreConfig: func() {
					window := appservice_maintenance_window.MaintenanceWindow{PreferredDay: "friday", PreferredHour: 20, PreferredMinute: 45}
					if err := putAppServiceMaintenanceWindow(context.Background(), window); err != nil {
						t.Fatalf("could not change the maintenance window outside Terraform: %s", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(resourceReference, "preferred_day", "tuesday"),
					resource.TestCheckResourceAttr(resourceReference, "preferred_hour", "4"),
					resource.TestCheckResourceAttr(resourceReference, "preferred_minute", "15"),
				),
			},
			{
				PreConfig: func() {
					if err := deleteAppServiceMaintenanceWindow(context.Background()); err != nil {
						t.Fatalf("could not delete the maintenance window outside Terraform: %s", err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionCreate),
					},
				},
				Check: resource.TestCheckResourceAttr(resourceReference, "preferred_day", "tuesday"),
			},
		},
	})
}

func putAppServiceMaintenanceWindow(ctx context.Context, window appservice_maintenance_window.MaintenanceWindow) error {
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/maintenanceWindow",
		globalHost, globalOrgId, maintenanceFixture().ProjectId, maintenanceFixture().ClusterId, maintenanceFixture().AppServiceId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodPut, SuccessStatus: http.StatusNoContent}
	_, err := globalClient.ExecuteWithRetry(ctx, cfg, window, globalToken, nil)
	return err
}
