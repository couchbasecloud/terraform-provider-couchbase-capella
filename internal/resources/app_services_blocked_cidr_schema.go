package resources

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var appServicesBlockedCidrBuilder = capellaschema.NewSchemaBuilder("appServicesBlockedCidr", "AppServiceBlockedCidr")

// AppServicesBlockedCidrSchema returns the schema for the App Service blocked CIDR resource.
func AppServicesBlockedCidrSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "id", appServicesBlockedCidrBuilder, &schema.StringAttribute{
		Computed: true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
		},
	})
	capellaschema.AddAttr(attrs, "organization_id", appServicesBlockedCidrBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", appServicesBlockedCidrBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", appServicesBlockedCidrBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "app_service_id", appServicesBlockedCidrBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cidr", appServicesBlockedCidrBuilder, stringAttribute([]string{required, requiresReplace}))
	capellaschema.AddAttr(attrs, "comment", appServicesBlockedCidrBuilder, stringAttribute([]string{optional, requiresReplace}))
	capellaschema.AddAttr(attrs, "expires_at", appServicesBlockedCidrBuilder, stringAttribute([]string{optional, requiresReplace}))
	capellaschema.AddAttr(attrs, "audit", appServicesBlockedCidrBuilder, computedAuditAttribute())

	return schema.Schema{
		MarkdownDescription: "Manages the CIDRs blocked from the public API of an App Service in Couchbase Capella.",
		Attributes:          attrs,
	}
}
