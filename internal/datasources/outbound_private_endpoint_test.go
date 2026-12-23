package datasources

import (
	"fmt"
	"net/http"
	"regexp"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const (
	opeEndpointID = "3f2e1d0c-9b8a-4765-8432-10fedcba9876"
	opeDataSource = "data.couchbase-capella_outbound_private_endpoint.test"
)

func outboundPrivateEndpointConfig(endpointID string) string {
	return fmt.Sprintf(`
data "couchbase-capella_outbound_private_endpoint" "test" {
  organization_id = %q
  project_id      = %q
  cluster_id      = %q
  id              = %q
}
`, opesOrgID, opesProjectID, opesClusterID, endpointID)
}

func TestOutboundPrivateEndpoint(t *testing.T) {
	const body = `{
		"id": "3f2e1d0c-9b8a-4765-8432-10fedcba9876",
		"name": "cng-prod",
		"cloudProvider": {"type": "aws", "region": "us-east-1"},
		"endpointType": "interface",
		"serviceName": "com.amazonaws.vpce.us-east-1.vpce-svc-0123456789abcdef0",
		"providerEndpointId": "vpce-0a1b2c3d4e5f67890",
		%s
		"hostname": "cng.acme.example.com",
		"isCustomHostname": true,
		"ipAddresses": ["10.0.4.21"],
		"providerConfig": {"aws": {
			"regionalDnsName": "vpce-0a1b2c3d4e5f67890-abcd1234.vpce-svc-0123456789abcdef0.us-east-1.vpce.amazonaws.com",
			"ipAddresses": [{"ipAddress": "10.0.4.21", "availabilityZone": "us-east-1a"}],
			"availabilityZones": ["us-east-1a"]
		}},
		"audit": {"createdBy": "u1", "createdAt": "2026-09-30T10:00:00Z", "modifiedBy": "u2", "modifiedAt": "2026-09-30T11:20:05Z", "version": 4}
	}`

	tests := []struct {
		name   string
		status string
		check  tfresource.TestCheckFunc
	}{
		{
			name:   "linked",
			status: `"status": "linked", "providerStatus": "available", "statusCheckedAt": "2026-12-20T09:15:00Z",`,
			check: tfresource.ComposeAggregateTestCheckFunc(
				tfresource.TestCheckResourceAttr(opeDataSource, "organization_id", opesOrgID),
				tfresource.TestCheckResourceAttr(opeDataSource, "project_id", opesProjectID),
				tfresource.TestCheckResourceAttr(opeDataSource, "cluster_id", opesClusterID),
				tfresource.TestCheckResourceAttr(opeDataSource, "id", opeEndpointID),
				tfresource.TestCheckResourceAttr(opeDataSource, "name", "cng-prod"),
				tfresource.TestCheckResourceAttr(opeDataSource, "endpoint_type", "interface"),
				tfresource.TestCheckResourceAttr(opeDataSource, "service_name", "com.amazonaws.vpce.us-east-1.vpce-svc-0123456789abcdef0"),
				tfresource.TestCheckResourceAttr(opeDataSource, "hostname", "cng.acme.example.com"),
				tfresource.TestCheckResourceAttr(opeDataSource, "cloud_provider.type", "aws"),
				tfresource.TestCheckResourceAttr(opeDataSource, "cloud_provider.region", "us-east-1"),
				tfresource.TestCheckResourceAttr(opeDataSource, "provider_endpoint_id", "vpce-0a1b2c3d4e5f67890"),
				tfresource.TestCheckResourceAttr(opeDataSource, "status", "linked"),
				tfresource.TestCheckNoResourceAttr(opeDataSource, "failure_reason"),
				tfresource.TestCheckResourceAttr(opeDataSource, "provider_status", "available"),
				tfresource.TestCheckResourceAttr(opeDataSource, "status_checked_at", "2026-12-20T09:15:00Z"),
				tfresource.TestCheckResourceAttr(opeDataSource, "is_custom_hostname", "true"),
				tfresource.TestCheckResourceAttr(opeDataSource, "ip_addresses.0", "10.0.4.21"),
				tfresource.TestCheckResourceAttr(opeDataSource, "provider_config.aws.availability_zones.0", "us-east-1a"),
				tfresource.TestCheckResourceAttr(opeDataSource, "audit.version", "4"),
			),
		},
		{
			name:   "removed from the cloud",
			status: `"status": "failed", "failureReason": "endpointRemoved", "statusCheckedAt": "2026-12-20T09:15:00Z",`,
			check: tfresource.ComposeAggregateTestCheckFunc(
				tfresource.TestCheckResourceAttr(opeDataSource, "status", "failed"),
				tfresource.TestCheckResourceAttr(opeDataSource, "failure_reason", "endpointRemoved"),
				tfresource.TestCheckResourceAttr(opeDataSource, "status_checked_at", "2026-12-20T09:15:00Z"),
			),
		},
		{
			name:   "never read from the cloud",
			status: `"status": "pending",`,
			check: tfresource.ComposeAggregateTestCheckFunc(
				tfresource.TestCheckResourceAttr(opeDataSource, "status", "pending"),
				tfresource.TestCheckNoResourceAttr(opeDataSource, "status_checked_at"),
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tfresource.UnitTest(t, tfresource.TestCase{
				ProtoV6ProviderFactories: outboundPrivateEndpointsFactories(t, "/"+opeEndpointID, http.StatusOK, fmt.Sprintf(body, tt.status)),
				Steps:                    []tfresource.TestStep{{Config: outboundPrivateEndpointConfig(opeEndpointID), Check: tt.check}},
			})
		})
	}
}

func TestOutboundPrivateEndpoint_errors(t *testing.T) {
	tests := []struct {
		name        string
		endpointID  string
		code        int
		body        string
		expectError *regexp.Regexp
	}{
		{
			name:        "no such endpoint",
			endpointID:  opeEndpointID,
			code:        http.StatusNotFound,
			body:        `{"code": 16001, "hint": "Check the endpoint ID.", "httpStatusCode": 404, "message": "Endpoint not found."}`,
			expectError: regexp.MustCompile(`(?s)Error Reading Outbound Private Endpoint.*Could not read the outbound private endpoint\s+` + opeEndpointID),
		},
		{
			name:        "malformed body",
			endpointID:  opeEndpointID,
			code:        http.StatusOK,
			body:        `{"id": 123}`,
			expectError: regexp.MustCompile(`(?s)Error Reading Outbound Private Endpoint.*Could not unmarshal the outbound private\s+endpoint\s+` + opeEndpointID),
		},
		{
			name:        "id is not a uuid",
			endpointID:  "cng-prod",
			expectError: regexp.MustCompile(`must be a valid UUID`),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tfresource.UnitTest(t, tfresource.TestCase{
				ProtoV6ProviderFactories: outboundPrivateEndpointsFactories(t, "/"+opeEndpointID, tt.code, tt.body),
				Steps:                    []tfresource.TestStep{{Config: outboundPrivateEndpointConfig(tt.endpointID), ExpectError: tt.expectError}},
			})
		})
	}
}
