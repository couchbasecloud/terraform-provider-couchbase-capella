package resources

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var appEndpointAuditLoggingBuilder = capellaschema.NewSchemaBuilder("appEndpointAuditLogging", "GetAppEndpointAuditLogResponse")

// AppEndpointAuditLoggingSchema returns the schema for the App Endpoint audit logging resource.
func AppEndpointAuditLoggingSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", appEndpointAuditLoggingBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", appEndpointAuditLoggingBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", appEndpointAuditLoggingBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "app_service_id", appEndpointAuditLoggingBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "app_endpoint_name", appEndpointAuditLoggingBuilder, stringAttribute([]string{required, requiresReplace}, validator.String(stringvalidator.LengthAtLeast(1))))

	capellaschema.AddAttr(attrs, "audit_enabled", appEndpointAuditLoggingBuilder, boolAttribute(computed, optional))
	// The OpenAPI spec has no description for enabled_event_ids.
	enabledEventIds := &schema.SetAttribute{
		Computed:    true,
		Optional:    true,
		ElementType: types.Int64Type,
	}
	enabledEventIds.MarkdownDescription = "The IDs of the audit events to log for the App Endpoint. Use the `couchbase-capella_app_endpoint_audit_log_event_ids` data source to find the valid IDs."
	capellaschema.AddAttr(attrs, "enabled_event_ids", appEndpointAuditLoggingBuilder, enabledEventIds)
	capellaschema.AddAttr(attrs, "disabled_users", appEndpointAuditLoggingBuilder, disabledUserRoleSetAttribute())
	capellaschema.AddAttr(attrs, "disabled_roles", appEndpointAuditLoggingBuilder, disabledUserRoleSetAttribute())

	return schema.Schema{
		MarkdownDescription: "Manages the audit logging configuration of an App Endpoint. Creating this resource replaces the audit logging configuration of the App Endpoint, and an attribute that is not in the config gets its default value. Destroying this resource disables audit logging on the App Endpoint. After the create, an attribute that is removed from the config keeps its value in Capella. To clear a set, give it an empty value.",
		Attributes:          attrs,
	}
}

func disabledUserRoleSetAttribute() *schema.SetNestedAttribute {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "domain", appEndpointAuditLoggingBuilder, stringAttribute([]string{required}, stringvalidator.LengthAtLeast(1)), "DisabledUserRole")
	capellaschema.AddAttr(attrs, "name", appEndpointAuditLoggingBuilder, stringAttribute([]string{required}, stringvalidator.LengthBetween(1, 256)), "DisabledUserRole")

	return &schema.SetNestedAttribute{
		Computed:     true,
		Optional:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: attrs},
	}
}
