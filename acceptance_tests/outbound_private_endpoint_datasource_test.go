package acceptance_tests

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// TestAccOutboundPrivateEndpointDataSource creates an endpoint and reads it back on its own. See
// outboundPrivateEndpointTestEnv for the environment.
func TestAccOutboundPrivateEndpointDataSource(t *testing.T) {
	env := outboundPrivateEndpointTestEnv(t)

	name := randomStringWithPrefix("tf_acc_outbound_pe_")
	resourceReference := outboundPrivateEndpointType + "." + name
	dataReference := "data." + resourceReference

	checks := []resource.TestCheckFunc{
		resource.TestCheckResourceAttrSet(dataReference, "status"),
		resource.TestCheckResourceAttrSet(dataReference, "status_checked_at"),
		resource.TestCheckNoResourceAttr(resourceReference, "status_checked_at"),
	}
	// The service accepting the connection moves the other attributes between the two reads.
	for _, attr := range []string{
		"id", "organization_id", "project_id", "cluster_id", "name", "endpoint_type", "service_name",
		"provider_endpoint_id", "is_custom_hostname", "cloud_provider.type", "cloud_provider.region", "audit.created_at",
	} {
		checks = append(checks, resource.TestCheckResourceAttrPair(dataReference, attr, resourceReference, attr))
	}

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		CheckDestroy:             testAccCheckOutboundPrivateEndpointDestroy(t),
		Steps: []resource.TestStep{
			{
				Config: testAccOutboundPrivateEndpointResourceConfig(name, env, randomStringWithPrefix("tf-acc-outbound-pe-"), "") + fmt.Sprintf(`
data "couchbase-capella_outbound_private_endpoint" "%[1]s" {
  organization_id = %[2]q
  project_id      = %[3]q
  cluster_id      = %[4]q
  id              = couchbase-capella_outbound_private_endpoint.%[1]s.id
}
`, name, globalOrgId, env.projectId, env.clusterId),
				Check: resource.ComposeAggregateTestCheckFunc(checks...),
			},
		},
	})
}
