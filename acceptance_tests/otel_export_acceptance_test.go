package acceptance_tests

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
)

// otelDatadogKey returns the Datadog API key the OpenTelemetry export tests send metrics with.
// Capella checks the destination accepts the credential before it saves an integration, so
// these tests need a real key and are skipped without one.
func otelDatadogKey(t *testing.T) string {
	t.Helper()

	key := os.Getenv("ACC_OTEL_DATADOG_API_KEY")
	if key == "" {
		t.Skip("ACC_OTEL_DATADOG_API_KEY is not set; the OpenTelemetry export tests need a Datadog API key")
	}
	if len(key) < 4 {
		t.Skip("ACC_OTEL_DATADOG_API_KEY is too short to be a Datadog API key")
	}

	return key
}

// TestAccOtelMetricsExportResource creates a metrics export, reads it through both data
// sources, updates it, imports it and deletes it.
func TestAccOtelMetricsExportResource(t *testing.T) {
	key := otelDatadogKey(t)
	last4 := key[len(key)-4:]

	name := randomStringWithPrefix("tf_acc_otel_metrics_")
	res := "couchbase-capella_otel_metrics_export." + name
	single := "data.couchbase-capella_otel_export_integration." + name
	list := "data.couchbase-capella_otel_export_integrations." + name

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckOtelMetricsExportDestroy(t),
		Steps: []resource.TestStep{
			{
				Config: testAccOtelMetricsExportConfig(name, name, key, "enabled = false\n  tags = { env = \"acc\" }"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(res, "id"),
					resource.TestCheckResourceAttr(res, "name", name),
					resource.TestCheckResourceAttr(res, "kind", "datadog"),
					resource.TestCheckResourceAttr(res, "enabled", "false"),
					resource.TestCheckResourceAttrSet(res, "destination.credential.header_name"),
					resource.TestCheckResourceAttr(res, "destination.credential.secret_last4", last4),
					resource.TestCheckResourceAttr(res, "targets.0.cluster_id", globalClusterId),
					resource.TestCheckResourceAttr(res, "metrics.0.all", "true"),
					resource.TestCheckResourceAttr(res, "metrics.1.metric_names.#", "1"),
					resource.TestCheckResourceAttr(res, "tags.env", "acc"),
					resource.TestCheckResourceAttrSet(res, "connection_status"),
					resource.TestCheckResourceAttrSet(res, "audit.created_by"),

					resource.TestCheckResourceAttrPair(single, "name", res, "name"),
					resource.TestCheckResourceAttr(single, "signal", "metrics"),
					resource.TestCheckResourceAttr(single, "destination.credential.secret_last4", last4),
					resource.TestCheckTypeSetElemAttrPair(list, "data.*.id", res, "id"),
				),
			},
			{
				Config: testAccOtelMetricsExportConfig(name, name+"_renamed", key, "enabled = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(res, "name", name+"_renamed"),
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckNoResourceAttr(res, "tags"),
				),
			},
			{
				ResourceName:      res,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					rs, ok := s.RootModule().Resources[res]
					if !ok {
						return "", fmt.Errorf("resource %s not found in state", res)
					}

					return fmt.Sprintf("id=%s,organization_id=%s,project_id=%s",
						rs.Primary.Attributes["id"], globalOrgId, globalProjectId), nil
				},
				// The API never returns the secret.
				ImportStateVerifyIgnore: []string{"destination.credential.secret"},
			},
		},
	})
}

// TestAccOtelMetricsExportResourceDefaults creates an export with only the required
// attributes and checks the defaults and computed values Capella fills in.
func TestAccOtelMetricsExportResourceDefaults(t *testing.T) {
	key := otelDatadogKey(t)

	name := randomStringWithPrefix("tf_acc_otel_metrics_defaults_")
	res := "couchbase-capella_otel_metrics_export." + name

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckOtelMetricsExportDestroy(t),
		Steps: []resource.TestStep{
			{
				Config: testAccOtelMetricsExportConfig(name, name, key, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(res, "id"),
					resource.TestCheckResourceAttr(res, "enabled", "true"),
					resource.TestCheckNoResourceAttr(res, "tags"),
					resource.TestCheckResourceAttrSet(res, "destination.credential.header_name"),
					resource.TestCheckResourceAttrSet(res, "destination.credential.secret_last4"),
					resource.TestCheckResourceAttrSet(res, "connection_status"),
					resource.TestCheckResourceAttrSet(res, "audit.created_by"),
					resource.TestCheckResourceAttrSet(res, "audit.created_at"),
				),
			},
		},
	})
}

// testAccCheckOtelMetricsExportDestroy checks that every export in the state is gone from
// Capella. Only a not-found response counts as deleted; any other error fails the check.
func testAccCheckOtelMetricsExportDestroy(t *testing.T) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		data := newTestClient(t)

		for _, rs := range s.RootModule().Resources {
			if rs.Type != "couchbase-capella_otel_metrics_export" {
				continue
			}

			url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/otelExportIntegrations/%s",
				data.HostURL, globalOrgId, globalProjectId, rs.Primary.ID)
			cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}

			_, err := data.ClientV1.ExecuteWithRetry(context.Background(), cfg, nil, data.Token, nil)
			if err == nil {
				return fmt.Errorf("OpenTelemetry metrics export %s still exists after destroy", rs.Primary.ID)
			}
			if notFound, _ := api.CheckResourceNotFoundError(err); !notFound {
				return fmt.Errorf("failed to check OpenTelemetry metrics export %s was deleted: %w", rs.Primary.ID, err)
			}
		}

		return nil
	}
}

func testAccOtelMetricsExportConfig(label, name, key, extra string) string {
	return fmt.Sprintf(`
%[1]s

resource "couchbase-capella_otel_metrics_export" "%[2]s" {
  organization_id = %[4]q
  project_id      = %[5]q
  name            = %[3]q
  kind            = "datadog"

  destination = {
    endpoint   = "https://otlp.datadoghq.com/v1/metrics"
    credential = { secret = %[7]q }
  }

  targets = [{ cluster_id = %[6]q, services = ["data", "query"] }]

  metrics = [
    { service = "data", all = true },
    { service = "query", metric_names = ["n1ql_requests"] },
  ]
  %[8]s
}

data "couchbase-capella_otel_export_integration" "%[2]s" {
  organization_id = %[4]q
  project_id      = %[5]q
  id              = couchbase-capella_otel_metrics_export.%[2]s.id
}

data "couchbase-capella_otel_export_integrations" "%[2]s" {
  organization_id = %[4]q
  project_id      = %[5]q
  signal          = "metrics"

  depends_on = [couchbase-capella_otel_metrics_export.%[2]s]
}
`, globalProviderBlock, label, name, globalOrgId, globalProjectId, globalClusterId, key, extra)
}
