package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var appServicesBlockedCidrsBuilder = capellaschema.NewSchemaBuilder("appServicesBlockedCidrs", "appServiceBlockedCidr")

// AppServicesBlockedCidrsSchema returns the schema for the App Service blocked CIDRs data source.
func AppServicesBlockedCidrsSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", appServicesBlockedCidrsBuilder, requiredStringWithValidator())
	capellaschema.AddAttr(attrs, "project_id", appServicesBlockedCidrsBuilder, requiredStringWithValidator())
	capellaschema.AddAttr(attrs, "cluster_id", appServicesBlockedCidrsBuilder, requiredStringWithValidator())
	capellaschema.AddAttr(attrs, "app_service_id", appServicesBlockedCidrsBuilder, requiredStringWithValidator())

	dataAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(dataAttrs, "id", appServicesBlockedCidrsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "cidr", appServicesBlockedCidrsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "comment", appServicesBlockedCidrsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "expires_at", appServicesBlockedCidrsBuilder, computedString())

	auditAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(auditAttrs, "created_at", appServicesBlockedCidrsBuilder, computedString(), "CouchbaseAuditData")
	capellaschema.AddAttr(auditAttrs, "created_by", appServicesBlockedCidrsBuilder, computedString(), "CouchbaseAuditData")
	capellaschema.AddAttr(auditAttrs, "modified_at", appServicesBlockedCidrsBuilder, computedString(), "CouchbaseAuditData")
	capellaschema.AddAttr(auditAttrs, "modified_by", appServicesBlockedCidrsBuilder, computedString(), "CouchbaseAuditData")
	capellaschema.AddAttr(auditAttrs, "version", appServicesBlockedCidrsBuilder, computedInt64(), "CouchbaseAuditData")

	capellaschema.AddAttr(dataAttrs, "audit", appServicesBlockedCidrsBuilder, &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: auditAttrs,
	})

	capellaschema.AddAttr(attrs, "data", appServicesBlockedCidrsBuilder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: dataAttrs,
		},
	})

	return schema.Schema{
		MarkdownDescription: "Retrieves the blocked CIDR blocks for a Capella App Service.",
		Attributes:          attrs,
	}
}
