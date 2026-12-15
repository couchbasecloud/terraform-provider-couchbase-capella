package acceptance_tests

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/appservice_self_service_upgrade"
)

// The self-service upgrade and maintenance schedule tests need App Services that are behind the
// newest release, and one with a pending Couchbase maintenance. Neither can be produced through the
// public API, so the Jenkins job provisions them with internal support APIs before the suite runs
// and exports their IDs below. The tests never call internal APIs themselves.
//
// Self-service upgrades and support-scheduled maintenance cannot share an App Service: scheduling a
// maintenance cancels any pending self-service upgrade of the same App Service. Hence two fixtures,
// each on its own cluster, since a cluster holds at most one App Service.
const (
	envSelfServiceUpgradeProjectId    = "ACC_SSU_PROJECT_ID"
	envSelfServiceUpgradeClusterId    = "ACC_SSU_CLUSTER_ID"
	envSelfServiceUpgradeAppServiceId = "ACC_SSU_APP_SERVICE_ID"
	// envSelfServiceUpgradeAppServiceVersion is the version the dedicated App Service was deployed
	// on, as the public API reports it, for example "3.3.2".
	envSelfServiceUpgradeAppServiceVersion = "ACC_SSU_APP_SERVICE_VERSION"

	envMaintenanceProjectId    = "ACC_MAINTENANCE_PROJECT_ID"
	envMaintenanceClusterId    = "ACC_MAINTENANCE_CLUSTER_ID"
	envMaintenanceAppServiceId = "ACC_MAINTENANCE_APP_SERVICE_ID"
)

// appServiceFixture identifies the App Service a test acts on.
type appServiceFixture struct {
	ProjectId    string
	ClusterId    string
	AppServiceId string

	// Dedicated is true for an App Service provisioned for these tests alone, which a test may
	// really upgrade. The shared App Service must only ever get upgrades the test cancels.
	Dedicated bool
}

// ssuFixture is the App Service the self-service upgrade tests act on: the dedicated out-of-date one
// when the ACC_SSU_* variables are set, otherwise the shared App Service.
func ssuFixture() appServiceFixture {
	return fixtureFromEnv(envSelfServiceUpgradeProjectId, envSelfServiceUpgradeClusterId, envSelfServiceUpgradeAppServiceId)
}

// maintenanceFixture is the App Service the maintenance schedule tests act on: the dedicated one
// with a support-scheduled maintenance when the ACC_MAINTENANCE_* variables are set, otherwise the
// shared App Service.
func maintenanceFixture() appServiceFixture {
	return fixtureFromEnv(envMaintenanceProjectId, envMaintenanceClusterId, envMaintenanceAppServiceId)
}

// fixtureFromEnv is read on every call, not once in TestMain, because the shared IDs it falls back
// to are only known after setup provisions them. It uses the dedicated fixture only when all three
// variables are set, so a partly exported fixture can never mix with the shared IDs.
func fixtureFromEnv(projectEnv, clusterEnv, appServiceEnv string) appServiceFixture {
	projectId, clusterId, appServiceId := os.Getenv(projectEnv), os.Getenv(clusterEnv), os.Getenv(appServiceEnv)
	if projectId != "" && clusterId != "" && appServiceId != "" {
		return appServiceFixture{ProjectId: projectId, ClusterId: clusterId, AppServiceId: appServiceId, Dedicated: true}
	}
	return appServiceFixture{ProjectId: globalProjectId, ClusterId: globalClusterId, AppServiceId: globalAppServiceId}
}

// skipUnlessAcceptance applies the TF_ACC gate for tests that call the API before resource.Test,
// which only applies it once it runs.
func skipUnlessAcceptance(t *testing.T) {
	t.Helper()
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skipf("Acceptance tests skipped unless env '%s' set", resource.EnvTfAcc)
	}
}

// compareAppServiceVersionIds orders App Service version IDs such as "3.2.4-1.0.0" by their numeric
// parts, so "3.10.0-1.0.0" sorts after "3.9.1-1.0.0". It returns -1, 0 or 1.
func compareAppServiceVersionIds(a, b string) int {
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == '.' || r == '-' })
	}
	pa, pb := split(a), split(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var na, nb int
		if i < len(pa) {
			na, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			nb, _ = strconv.Atoi(pb[i])
		}
		switch {
		case na < nb:
			return -1
		case na > nb:
			return 1
		}
	}
	return strings.Compare(a, b)
}

// testAccWaitForSelfServiceUpgradeState polls the upgrade the resource holds until it reaches a
// final state, then fails unless that state is want. An App Service upgrade replaces its nodes, so
// it takes many minutes.
func testAccWaitForSelfServiceUpgradeState(resourceReference, want string, timeout time.Duration) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		attributes, err := appServiceSelfServiceUpgradeAttributes(state, resourceReference)
		if err != nil {
			return err
		}
		upgradeId := attributes["id"]

		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()

		lastState, lastErr := "", error(nil)
		for {
			upgrade, err := getAppServiceSelfServiceUpgrade(ctx, upgradeId)
			lastErr = err
			if err != nil && !retryableAPIError(err) {
				return fmt.Errorf("could not read self-service upgrade %s: %w", upgradeId, err)
			}
			if err == nil {
				lastState = upgrade.CurrentState
				switch lastState {
				case "completed", "failed", "cancelled", "invalidated":
					if lastState != want {
						return fmt.Errorf("self-service upgrade %s finished as %s, expected %s", upgradeId, lastState, want)
					}
					return nil
				}
			}

			select {
			case <-ctx.Done():
				if lastErr != nil {
					return fmt.Errorf("self-service upgrade %s is still %q after %s, expected %s; last error: %w", upgradeId, lastState, timeout, want, lastErr)
				}
				return fmt.Errorf("self-service upgrade %s is still %q after %s, expected %s", upgradeId, lastState, timeout, want)
			case <-ticker.C:
			}
		}
	}
}

// checkVersionsNotOlderThanDeployed fails when an available version's release is older than the one
// the dedicated App Service was deployed on. Only the release part before the first "-" is compared:
// a newer image of the same release, such as 3.3.2-1.0.1 over 3.3.2, can still be an upgrade.
func checkVersionsNotOlderThanDeployed(versionIds []string) error {
	deployed := os.Getenv(envSelfServiceUpgradeAppServiceVersion)
	if deployed == "" {
		return nil
	}
	deployedRelease := strings.SplitN(deployed, "-", 2)[0]
	for _, id := range versionIds {
		if compareAppServiceVersionIds(strings.SplitN(id, "-", 2)[0], deployedRelease) < 0 {
			return fmt.Errorf("available version %s is older than the deployed version %s", id, deployed)
		}
	}
	return nil
}

// skipWithoutMaintenanceAppService skips a test that needs an App Service when neither the maintenance
// fixture nor the shared App Service is set, as when ACC_SKIP_APP_SERVICE skips the shared one.
func skipWithoutMaintenanceAppService(t *testing.T) {
	t.Helper()
	if maintenanceFixture().AppServiceId == "" {
		t.Skip("no App Service: set the ACC_MAINTENANCE_* fixture variables or TF_VAR_app_service_id")
	}
}

// retryableAPIError reports whether a poll should try again: a transport error, a 429 or a 5xx.
// Any other 4xx, such as a 403 or a 404, will not change by waiting.
func retryableAPIError(err error) bool {
	var apiErr *api.Error
	if !errors.As(err, &apiErr) {
		return true
	}
	return apiErr.HttpStatusCode == http.StatusTooManyRequests || apiErr.HttpStatusCode >= http.StatusInternalServerError
}

// availableSelfServiceUpgradeVersionsOrSkip lists the versions the self-service upgrade fixture can
// upgrade to. On the shared App Service a 403 or 404 means the organization or environment does
// not offer self-service upgrades, which only the internal setup of the dedicated fixtures turns on,
// so the test skips. On the dedicated fixtures any error fails the test, because setup enabled them.
func availableSelfServiceUpgradeVersionsOrSkip(t *testing.T) []appservice_self_service_upgrade.AvailableVersion {
	t.Helper()
	fx := ssuFixture()
	versions, err := listAvailableSelfServiceUpgradeVersions(context.Background())
	if err == nil {
		return versions
	}
	var apiErr *api.Error
	if !fx.Dedicated && errors.As(err, &apiErr) &&
		(apiErr.HttpStatusCode == http.StatusForbidden || apiErr.HttpStatusCode == http.StatusNotFound) {
		t.Skipf("self-service upgrades are not available for the shared app service %s (HTTP %d); "+
			"set the ACC_SSU_* fixture variables to run this test", fx.AppServiceId, apiErr.HttpStatusCode)
	}
	t.Fatalf("could not list the available versions of app service %s: %v", fx.AppServiceId, err)
	return nil
}
