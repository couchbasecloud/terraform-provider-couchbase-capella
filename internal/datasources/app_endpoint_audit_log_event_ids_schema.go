package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var appEndpointAuditLogEventIDsBuilder = capellaschema.NewSchemaBuilder("appEndpointAuditLogEventIDs", "AuditLogEventsResponse")

// AppEndpointAuditLogEventIDsSchema returns the schema for the app_endpoint_audit_log_event_ids data source.
func AppEndpointAuditLogEventIDsSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", appEndpointAuditLogEventIDsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", appEndpointAuditLogEventIDsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "cluster_id", appEndpointAuditLogEventIDsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "app_service_id", appEndpointAuditLogEventIDsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "app_endpoint_name", appEndpointAuditLogEventIDsBuilder, requiredStringWithValidator())

	// The OpenAPI spec leaves the events map untyped, so it has no descriptions for these fields.
	id := computedInt64()
	id.MarkdownDescription = "The ID of the audit event. Use this ID in `enabled_event_ids` of the `couchbase-capella_app_endpoint_audit_logging` resource."
	enabled := computedBool()
	enabled.MarkdownDescription = "Whether the audit event is enabled for the App Endpoint."
	filterable := computedBool()
	filterable.MarkdownDescription = "Whether the audit event can be enabled or disabled. An event that is not filterable is always logged."

	dataAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(dataAttrs, "id", appEndpointAuditLogEventIDsBuilder, id)
	capellaschema.AddAttr(dataAttrs, "name", appEndpointAuditLogEventIDsBuilder, withDescription(computedString(), "The name of the audit event."))
	capellaschema.AddAttr(dataAttrs, "description", appEndpointAuditLogEventIDsBuilder, withDescription(computedString(), "The description of the audit event."))
	capellaschema.AddAttr(dataAttrs, "enabled", appEndpointAuditLogEventIDsBuilder, enabled)
	capellaschema.AddAttr(dataAttrs, "filterable", appEndpointAuditLogEventIDsBuilder, filterable)

	capellaschema.AddAttr(attrs, "data", appEndpointAuditLogEventIDsBuilder, &schema.SetNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: dataAttrs,
		},
	})

	return schema.Schema{
		MarkdownDescription: "The data source to retrieve the audit log event IDs of an App Endpoint. Use these event IDs to configure App Endpoint audit logging.",
		Attributes:          attrs,
	}
}
