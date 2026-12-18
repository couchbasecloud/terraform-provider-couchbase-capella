package acceptance_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	bucketapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/bucket"
)

// Node capacities high enough not to throttle other tests on the shared cluster.
const (
	testNodeCapacity        = 1000000
	testUpdatedNodeCapacity = 2000000
)

// The settings are a per-cluster singleton, so these subtests run sequentially on the global cluster.
func TestAccBucketRateLimiting(t *testing.T) {
	// Parallel with other top-level tests; subtests stay sequential.
	t.Parallel()
	requireBucketRateLimitingServerVersion(t)

	t.Run("Settings lifecycle", func(t *testing.T) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
			CheckDestroy:             testAccCheckBucketRateLimitingReset(t),
			Steps:                    bucketRateLimitingLifecycleSteps(t),
		})
	})

	t.Run("Settings defaults", func(t *testing.T) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
			CheckDestroy:             testAccCheckBucketRateLimitingReset(t),
			Steps:                    bucketRateLimitingDefaultsSteps(t),
		})
	})

	t.Run("Settings datasource", func(t *testing.T) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
			CheckDestroy:             testAccCheckBucketRateLimitingReset(t),
			Steps:                    bucketRateLimitingDatasourceSteps(),
		})
	})

	t.Run("Bucket throttle fields", func(t *testing.T) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
			CheckDestroy:             testAccCheckBucketRateLimitingReset(t),
			Steps:                    bucketThrottleFieldsSteps(t),
		})
	})

	t.Run("Bucket hard limit below reservation", func(t *testing.T) {
		resource.Test(t, resource.TestCase{
			ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
			CheckDestroy:             testAccCheckBucketRateLimitingReset(t),
			Steps:                    bucketThrottleHardLimitBelowReservedSteps(),
		})
	})
}

// bucketRateLimitingLifecycleSteps covers create, import, update and removing node_capacity.
func bucketRateLimitingLifecycleSteps(t *testing.T) []resource.TestStep {
	resourceName := randomStringWithPrefix("tf_acc_bucket_rate_limiting_")
	resourceReference := "couchbase-capella_bucket_rate_limiting." + resourceName

	return []resource.TestStep{
		{
			Config: testAccBucketRateLimitingResourceConfig(resourceName, "true", strconv.Itoa(testNodeCapacity)),
			Check: resource.ComposeAggregateTestCheckFunc(
				testAccCheckBucketRateLimitingOnServer(t, true, testNodeCapacity),
				resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
				resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
				resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
				resource.TestCheckResourceAttr(resourceReference, "throttle_enabled", "true"),
				resource.TestCheckResourceAttr(resourceReference, "node_capacity", strconv.Itoa(testNodeCapacity)),
			),
		},
		{
			ResourceName:                         resourceReference,
			ImportState:                          true,
			ImportStateVerify:                    true,
			ImportStateIdFunc:                    generateBucketRateLimitingImportIdForResource(resourceReference),
			ImportStateVerifyIdentifierAttribute: "cluster_id",
		},
		{
			Config: testAccBucketRateLimitingResourceConfig(resourceName, "false", strconv.Itoa(testUpdatedNodeCapacity)),
			Check: resource.ComposeAggregateTestCheckFunc(
				testAccCheckBucketRateLimitingOnServer(t, false, testUpdatedNodeCapacity),
				resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
				resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
				resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
				resource.TestCheckResourceAttr(resourceReference, "throttle_enabled", "false"),
				resource.TestCheckResourceAttr(resourceReference, "node_capacity", strconv.Itoa(testUpdatedNodeCapacity)),
			),
		},
		{
			// Removing node_capacity removes the limit.
			Config: testAccBucketRateLimitingResourceConfig(resourceName, "true", ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				testAccCheckBucketRateLimitingOnServer(t, true, 0),
				resource.TestCheckResourceAttr(resourceReference, "organization_id", globalOrgId),
				resource.TestCheckResourceAttr(resourceReference, "project_id", globalProjectId),
				resource.TestCheckResourceAttr(resourceReference, "cluster_id", globalClusterId),
				resource.TestCheckResourceAttr(resourceReference, "throttle_enabled", "true"),
				resource.TestCheckNoResourceAttr(resourceReference, "node_capacity"),
			),
		},
	}
}

// bucketRateLimitingDefaultsSteps checks the defaults: rate limiting off, no node capacity.
func bucketRateLimitingDefaultsSteps(t *testing.T) []resource.TestStep {
	resourceName := randomStringWithPrefix("tf_acc_bucket_rate_limiting_defaults_")
	resourceReference := "couchbase-capella_bucket_rate_limiting." + resourceName

	return []resource.TestStep{
		{
			Config: testAccBucketRateLimitingResourceConfig(resourceName, "", ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				testAccCheckBucketRateLimitingOnServer(t, false, 0),
				resource.TestCheckResourceAttr(resourceReference, "throttle_enabled", "false"),
				resource.TestCheckNoResourceAttr(resourceReference, "node_capacity"),
			),
		},
	}
}

func bucketRateLimitingDatasourceSteps() []resource.TestStep {
	resourceName := randomStringWithPrefix("tf_acc_bucket_rate_limiting_ds_")
	dataSourceReference := "data.couchbase-capella_bucket_rate_limiting." + resourceName

	return []resource.TestStep{
		{
			Config: testAccBucketRateLimitingResourceConfig(resourceName, "true", strconv.Itoa(testNodeCapacity)) +
				testAccBucketRateLimitingDatasourceConfig(resourceName),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(dataSourceReference, "organization_id", globalOrgId),
				resource.TestCheckResourceAttr(dataSourceReference, "project_id", globalProjectId),
				resource.TestCheckResourceAttr(dataSourceReference, "cluster_id", globalClusterId),
				resource.TestCheckResourceAttr(dataSourceReference, "throttle_enabled", "true"),
				resource.TestCheckResourceAttr(dataSourceReference, "node_capacity", strconv.Itoa(testNodeCapacity)),
			),
		},
	}
}

// bucketThrottleFieldsSteps covers defaults, set, import, update and removal of the bucket throttle fields.
func bucketThrottleFieldsSteps(t *testing.T) []resource.TestStep {
	settingsName := randomStringWithPrefix("tf_acc_bucket_rate_limiting_bkt_")
	bucketResourceName := randomStringWithPrefix("tf_acc_bucket_throttle_")
	bucketName := randomStringWithPrefix("tfaccthrottle")
	bucketReference := "couchbase-capella_bucket." + bucketResourceName

	config := func(reserved, hardLimit string) string {
		return testAccBucketRateLimitingResourceConfig(settingsName, "true", strconv.Itoa(testNodeCapacity)) +
			testAccBucketThrottleConfig(bucketResourceName, bucketName, settingsName, reserved, hardLimit)
	}

	return []resource.TestStep{
		{
			// Unset: no reservation, no hard limit.
			Config: config("", ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				testAccCheckBucketThrottleOnServer(t, bucketReference, 0, 0),
				resource.TestCheckResourceAttr(bucketReference, "name", bucketName),
				resource.TestCheckResourceAttr(bucketReference, "memory_allocation_in_mb", "100"),
				resource.TestCheckResourceAttr(bucketReference, "throttle_reserved", "0"),
				resource.TestCheckNoResourceAttr(bucketReference, "throttle_hard_limit"),
			),
		},
		{
			Config: config("1000", "5000"),
			Check: resource.ComposeAggregateTestCheckFunc(
				testAccCheckBucketThrottleOnServer(t, bucketReference, 1000, 5000),
				resource.TestCheckResourceAttr(bucketReference, "name", bucketName),
				resource.TestCheckResourceAttr(bucketReference, "memory_allocation_in_mb", "100"),
				resource.TestCheckResourceAttr(bucketReference, "throttle_reserved", "1000"),
				resource.TestCheckResourceAttr(bucketReference, "throttle_hard_limit", "5000"),
			),
		},
		{
			ResourceName:            bucketReference,
			ImportState:             true,
			ImportStateVerify:       true,
			ImportStateIdFunc:       generateBucketImportIdForResource(bucketReference),
			ImportStateVerifyIgnore: []string{"stats"},
		},
		{
			Config: config("2000", "8000"),
			Check: resource.ComposeAggregateTestCheckFunc(
				testAccCheckBucketThrottleOnServer(t, bucketReference, 2000, 8000),
				resource.TestCheckResourceAttr(bucketReference, "name", bucketName),
				resource.TestCheckResourceAttr(bucketReference, "memory_allocation_in_mb", "100"),
				resource.TestCheckResourceAttr(bucketReference, "throttle_reserved", "2000"),
				resource.TestCheckResourceAttr(bucketReference, "throttle_hard_limit", "8000"),
			),
		},
		{
			// Removing both must clear them on the server.
			Config: config("", ""),
			Check: resource.ComposeAggregateTestCheckFunc(
				testAccCheckBucketThrottleOnServer(t, bucketReference, 0, 0),
				resource.TestCheckResourceAttr(bucketReference, "name", bucketName),
				resource.TestCheckResourceAttr(bucketReference, "memory_allocation_in_mb", "100"),
				resource.TestCheckResourceAttr(bucketReference, "throttle_reserved", "0"),
				resource.TestCheckNoResourceAttr(bucketReference, "throttle_hard_limit"),
			),
		},
	}
}

// bucketThrottleHardLimitBelowReservedSteps expects error 6037: reservation above the hard limit.
func bucketThrottleHardLimitBelowReservedSteps() []resource.TestStep {
	settingsName := randomStringWithPrefix("tf_acc_bucket_rate_limiting_bad_")
	bucketResourceName := randomStringWithPrefix("tf_acc_bucket_throttle_bad_")
	bucketName := randomStringWithPrefix("tfaccthrottlebad")

	return []resource.TestStep{
		{
			Config: testAccBucketRateLimitingResourceConfig(settingsName, "true", strconv.Itoa(testNodeCapacity)) +
				testAccBucketThrottleConfig(bucketResourceName, bucketName, settingsName, "5000", "1000"),
			ExpectError: regexp.MustCompile(`"code":6037`),
		},
	}
}

// TestAccBucketThrottleUnsupportedServerVersion expects error 6035 on clusters older than 8.5.
func TestAccBucketThrottleUnsupportedServerVersion(t *testing.T) {
	if bucketRateLimitingSupported() {
		t.Skipf("needs a cluster older than Couchbase Server 8.5, and TF_VAR_server_version is %q", globalServerVersion)
	}
	bucketResourceName := randomStringWithPrefix("tf_acc_bucket_throttle_old_")
	bucketName := randomStringWithPrefix("tfaccthrottleold")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      globalProviderBlock + testAccBucketThrottleConfig(bucketResourceName, bucketName, "", "1000", ""),
				ExpectError: regexp.MustCompile(`"code":6035`),
			},
		},
	})
}

func TestAccBucketThrottleHardLimitZero(t *testing.T) {
	bucketResourceName := randomStringWithPrefix("tf_acc_bucket_throttle_zero_")
	bucketName := randomStringWithPrefix("tfaccthrottlezero")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      globalProviderBlock + testAccBucketThrottleConfig(bucketResourceName, bucketName, "", "", "0"),
				ExpectError: regexp.MustCompile(`(?s)throttle_hard_limit.*value must be at least 1`),
			},
		},
	})
}

func TestAccBucketThrottleReservedNegative(t *testing.T) {
	bucketResourceName := randomStringWithPrefix("tf_acc_bucket_throttle_neg_")
	bucketName := randomStringWithPrefix("tfaccthrottleneg")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      globalProviderBlock + testAccBucketThrottleConfig(bucketResourceName, bucketName, "", "-1", ""),
				ExpectError: regexp.MustCompile(`(?s)throttle_reserved.*value must be at least 0`),
			},
		},
	})
}

func TestAccBucketRateLimitingNodeCapacityZero(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_bucket_rate_limiting_zero_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      testAccBucketRateLimitingResourceConfig(resourceName, "true", "0"),
				ExpectError: regexp.MustCompile(`(?s)node_capacity.*value must be at least 1`),
			},
		},
	})
}

// bucketRateLimitingSupported reports whether the test clusters run Couchbase Server 8.5 or later.
func bucketRateLimitingSupported() bool {
	majorText, minorText, _ := strings.Cut(globalServerVersion, ".")
	major, err := strconv.Atoi(majorText)
	if err != nil {
		return false
	}
	minor, _ := strconv.Atoi(minorText)
	return major > 8 || (major == 8 && minor >= 5)
}

func requireBucketRateLimitingServerVersion(t *testing.T) {
	t.Helper()
	if !bucketRateLimitingSupported() {
		t.Skipf("bucket rate limiting needs Couchbase Server 8.5 or later, and TF_VAR_server_version is %q", globalServerVersion)
	}
}

// testAccBucketRateLimitingResourceConfig builds the settings resource; empty values are omitted.
func testAccBucketRateLimitingResourceConfig(resourceName, throttleEnabled, nodeCapacity string) string {
	return fmt.Sprintf(`
%[1]s

resource "couchbase-capella_bucket_rate_limiting" "%[2]s" {
  organization_id = "%[3]s"
  project_id      = "%[4]s"
  cluster_id      = "%[5]s"
%[6]s%[7]s}
`, globalProviderBlock, resourceName, globalOrgId, globalProjectId, globalClusterId,
		optionalHCLAttribute("throttle_enabled", throttleEnabled),
		optionalHCLAttribute("node_capacity", nodeCapacity))
}

func testAccBucketRateLimitingDatasourceConfig(resourceName string) string {
	return fmt.Sprintf(`
data "couchbase-capella_bucket_rate_limiting" "%[1]s" {
  organization_id = "%[2]s"
  project_id      = "%[3]s"
  cluster_id      = "%[4]s"

  depends_on = [couchbase-capella_bucket_rate_limiting.%[1]s]
}
`, resourceName, globalOrgId, globalProjectId, globalClusterId)
}

// testAccBucketThrottleConfig builds a bucket without the provider block; empty values are omitted.
// A settingsName makes the bucket depend on that settings resource.
func testAccBucketThrottleConfig(resourceName, bucketName, settingsName, reserved, hardLimit string) string {
	dependsOn := ""
	if settingsName != "" {
		dependsOn = fmt.Sprintf("\n  depends_on = [couchbase-capella_bucket_rate_limiting.%s]\n", settingsName)
	}
	return fmt.Sprintf(`
resource "couchbase-capella_bucket" "%[1]s" {
  organization_id         = "%[2]s"
  project_id              = "%[3]s"
  cluster_id              = "%[4]s"
  name                    = "%[5]s"
  memory_allocation_in_mb = 100
%[6]s%[7]s%[8]s}
`, resourceName, globalOrgId, globalProjectId, globalClusterId, bucketName,
		optionalHCLAttribute("throttle_reserved", reserved),
		optionalHCLAttribute("throttle_hard_limit", hardLimit),
		dependsOn)
}

// optionalHCLAttribute returns an HCL attribute line, or nothing when value is empty.
func optionalHCLAttribute(name, value string) string {
	if value == "" {
		return ""
	}
	return fmt.Sprintf("  %s = %s\n", name, value)
}

func generateBucketRateLimitingImportIdForResource(resourceReference string) resource.ImportStateIdFunc {
	return func(state *terraform.State) (string, error) {
		var rawState map[string]string
		for _, m := range state.Modules {
			if len(m.Resources) > 0 {
				if v, ok := m.Resources[resourceReference]; ok {
					rawState = v.Primary.Attributes
				}
			}
		}
		return fmt.Sprintf(
			"id=%s,project_id=%s,organization_id=%s",
			rawState["cluster_id"], rawState["project_id"], rawState["organization_id"],
		), nil
	}
}

func retrieveBucketRateLimitingFromServer(t *testing.T) (*bucketapi.BucketRateLimiting, error) {
	data := newTestClient(t)
	url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/bucketRateLimiting",
		data.HostURL, globalOrgId, globalProjectId, globalClusterId)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := data.ClientV1.ExecuteWithRetry(context.Background(), cfg, nil, data.Token, nil)
	if err != nil {
		return nil, err
	}
	settings := &bucketapi.BucketRateLimiting{}
	if err := json.Unmarshal(response.Body, settings); err != nil {
		return nil, err
	}
	return settings, nil
}

// testAccCheckBucketRateLimitingOnServer checks the API's settings; nodeCapacity 0 means none.
func testAccCheckBucketRateLimitingOnServer(t *testing.T, throttleEnabled bool, nodeCapacity uint64) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		settings, err := retrieveBucketRateLimitingFromServer(t)
		if err != nil {
			return err
		}
		if settings.ThrottleEnabled != throttleEnabled {
			return fmt.Errorf("expected throttleEnabled=%t on the server, got %t", throttleEnabled, settings.ThrottleEnabled)
		}
		return checkOptionalUint64("nodeCapacity", settings.NodeCapacity, nodeCapacity)
	}
}

// testAccCheckBucketRateLimitingReset checks the cluster is back to the defaults after destroy.
func testAccCheckBucketRateLimitingReset(t *testing.T) resource.TestCheckFunc {
	return testAccCheckBucketRateLimitingOnServer(t, false, 0)
}

// testAccCheckBucketThrottleOnServer checks the API's bucket throttle fields; hardLimit 0 means none.
func testAccCheckBucketThrottleOnServer(t *testing.T, bucketReference string, reserved, hardLimit uint64) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[bucketReference]
		if !ok {
			return fmt.Errorf("%s not found in state", bucketReference)
		}
		data := newTestClient(t)
		url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/buckets/%s",
			data.HostURL, globalOrgId, globalProjectId, globalClusterId, rs.Primary.ID)
		cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
		response, err := data.ClientV1.ExecuteWithRetry(context.Background(), cfg, nil, data.Token, nil)
		if err != nil {
			return err
		}
		bucket := bucketapi.GetBucketResponse{}
		if err := json.Unmarshal(response.Body, &bucket); err != nil {
			return err
		}
		if bucket.ThrottleReserved == nil || *bucket.ThrottleReserved != reserved {
			return fmt.Errorf("expected throttleReserved=%d on the server, got %v", reserved, describeUint64(bucket.ThrottleReserved))
		}
		return checkOptionalUint64("throttleHardLimit", bucket.ThrottleHardLimit, hardLimit)
	}
}

// checkOptionalUint64 compares a field the API omits for "no limit"; want 0 means absent.
func checkOptionalUint64(field string, got *uint64, want uint64) error {
	if want == 0 {
		if got != nil {
			return fmt.Errorf("expected no %s on the server, got %d", field, *got)
		}
		return nil
	}
	if got == nil || *got != want {
		return fmt.Errorf("expected %s=%d on the server, got %s", field, want, describeUint64(got))
	}
	return nil
}

func describeUint64(v *uint64) string {
	if v == nil {
		return "none"
	}
	return strconv.FormatUint(*v, 10)
}
