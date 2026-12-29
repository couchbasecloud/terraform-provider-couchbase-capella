package resources

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterMaintenanceWindowBuilder = capellaschema.NewSchemaBuilder("clusterMaintenanceWindow", "MaintenanceWindow")

// ClusterMaintenanceWindowSchema returns the schema for the ClusterMaintenanceWindow resource.
func ClusterMaintenanceWindowSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", clusterMaintenanceWindowBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", clusterMaintenanceWindowBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", clusterMaintenanceWindowBuilder, requiredUUIDStringAttribute())

	preferredDay := stringAttribute([]string{required},
		validator.String(stringvalidator.OneOf("monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday")))
	preferredDay.MarkdownDescription = "The day of the week (UTC) the maintenance window starts on, in lowercase: `monday`, `tuesday`, `wednesday`, `thursday`, `friday`, `saturday` or `sunday`."
	capellaschema.AddAttr(attrs, "preferred_day", clusterMaintenanceWindowBuilder, preferredDay)

	preferredHour := int64Attribute(required)
	preferredHour.Validators = []validator.Int64{int64validator.Between(0, 23)}
	preferredHour.MarkdownDescription = "The hour of the day (UTC) the maintenance window starts at, from 0 to 23."
	capellaschema.AddAttr(attrs, "preferred_hour", clusterMaintenanceWindowBuilder, preferredHour)

	preferredMinute := int64Attribute(required)
	preferredMinute.Validators = []validator.Int64{int64validator.Between(0, 59)}
	preferredMinute.MarkdownDescription = "The minute of the hour (UTC) the maintenance window starts at, from 0 to 59."
	capellaschema.AddAttr(attrs, "preferred_minute", clusterMaintenanceWindowBuilder, preferredMinute)

	return schema.Schema{
		MarkdownDescription: "Manages the preferred weekly maintenance window for an operational cluster: the day and time, in UTC, at which Couchbase queues maintenance.\n\n" +
			"A cluster has at most one maintenance window. If a window is already set (for example through the Capella UI), " +
			"creating this resource fails instead of overwriting it; import the existing window with " +
			"`terraform import couchbase-capella_cluster_maintenance_window.<name> organization_id=<organization_id>,project_id=<project_id>,cluster_id=<cluster_id>` " +
			"and manage it from Terraform.",
		Attributes: attrs,
	}
}
