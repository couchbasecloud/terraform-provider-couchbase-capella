package datasources

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var appServicePrivateEndpointsBuilder = capellaschema.NewSchemaBuilder("appServicePrivateEndpoints", "PrivateEndpoint")

// appServicePrivateEndpointStatuses are the accepted values for the status filter.
var appServicePrivateEndpointStatuses = []string{"pending", "pendingAcceptance", "linked", "rejected", "failed", "unrecognized"}

// AppServicePrivateEndpointsSchema returns the schema for the app_service_private_endpoints data source.
func AppServicePrivateEndpointsSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", appServicePrivateEndpointsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", appServicePrivateEndpointsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "cluster_id", appServicePrivateEndpointsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "app_service_id", appServicePrivateEndpointsBuilder, requiredUUIDString())

	// status filters the list in the provider, as the list endpoint has no status query parameter.
	// When omitted, private endpoints in every state are returned.
	// The OpenAPI spec describes status as the status of one endpoint, so the description is built here from
	// the filter's own values rather than edited from the spec's wording.
	status := &schema.SetAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Validators: []validator.Set{
			setvalidator.SizeAtLeast(1),
			setvalidator.ValueStringsAre(stringvalidator.OneOf(appServicePrivateEndpointStatuses...)),
		},
	}
	capellaschema.AddAttr(attrs, "status", appServicePrivateEndpointsBuilder, status)
	status.MarkdownDescription = appServicePrivateEndpointsStatusDescription()

	dataAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(dataAttrs, "id", appServicePrivateEndpointsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "service_name", appServicePrivateEndpointsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "status", appServicePrivateEndpointsBuilder, computedString())

	capellaschema.AddAttr(attrs, "data", appServicePrivateEndpointsBuilder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: dataAttrs,
		},
	})

	return schema.Schema{
		MarkdownDescription: "The data source to retrieve the private endpoints for an App Service, optionally filtered by status.",
		Attributes:          attrs,
	}
}

func appServicePrivateEndpointsStatusDescription() string {
	values := make([]string, len(appServicePrivateEndpointStatuses))
	for i, v := range appServicePrivateEndpointStatuses {
		values[i] = "`" + v + "`"
	}
	return "\n - The statuses to filter the private endpoints by. When omitted, private endpoints in every status are returned." +
		"\n - **Valid Values**: " + strings.Join(values, ", ")
}
