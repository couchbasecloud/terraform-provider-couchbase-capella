package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterMaintenanceWindowBuilder = capellaschema.NewSchemaBuilder("clusterMaintenanceWindow", "MaintenanceWindow")

// ClusterMaintenanceWindowSchema returns the schema for the ClusterMaintenanceWindow data source.
func ClusterMaintenanceWindowSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", clusterMaintenanceWindowBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", clusterMaintenanceWindowBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "cluster_id", clusterMaintenanceWindowBuilder, requiredUUIDString())

	preferredDay := computedString()
	preferredDay.MarkdownDescription = "The day of the week (UTC) the maintenance window starts on, in lowercase. Null when no window is set."
	capellaschema.AddAttr(attrs, "preferred_day", clusterMaintenanceWindowBuilder, preferredDay)

	preferredHour := computedInt64()
	preferredHour.MarkdownDescription = "The hour of the day (0-23, UTC) the maintenance window starts at. Null when no window is set."
	capellaschema.AddAttr(attrs, "preferred_hour", clusterMaintenanceWindowBuilder, preferredHour)

	preferredMinute := computedInt64()
	preferredMinute.MarkdownDescription = "The minute of the hour (0-59, UTC) the maintenance window starts at. Null when no window is set."
	capellaschema.AddAttr(attrs, "preferred_minute", clusterMaintenanceWindowBuilder, preferredMinute)

	return schema.Schema{
		MarkdownDescription: "The cluster maintenance window data source retrieves the preferred weekly maintenance window for an operational cluster.",
		Attributes:          attrs,
	}
}
