package datasources

import (
	"strings"
	"testing"
)

// TestAppServicePrivateEndpointsStatusDescription pins the status filter description, which is written here
// because the OpenAPI spec describes status as the status of one endpoint rather than as a filter.
func TestAppServicePrivateEndpointsStatusDescription(t *testing.T) {
	description := AppServicePrivateEndpointsSchema().Attributes["status"].GetMarkdownDescription()

	if !strings.Contains(description, "The statuses to filter the private endpoints by.") {
		t.Errorf("status description does not describe a filter: %q", description)
	}
	if strings.Contains(description, "The status of the private endpoint.") {
		t.Errorf("status description still has the OpenAPI wording for one endpoint: %q", description)
	}
	for _, status := range appServicePrivateEndpointStatuses {
		if !strings.Contains(description, "`"+status+"`") {
			t.Errorf("status description does not list %q as a valid value: %q", status, description)
		}
	}
}
