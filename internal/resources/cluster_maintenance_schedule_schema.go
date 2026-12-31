package resources

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterMaintenanceScheduleBuilder = capellaschema.NewSchemaBuilder("clusterMaintenanceSchedule", "Maintenance")

// ClusterMaintenanceScheduleSchema returns the schema for the ClusterMaintenanceSchedule resource.
func ClusterMaintenanceScheduleSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", clusterMaintenanceScheduleBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", clusterMaintenanceScheduleBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", clusterMaintenanceScheduleBuilder, requiredUUIDStringAttribute())

	// AddAttr overwrites the description with the spec's, which is wrong for these two inputs, so
	// theirs is set after it.
	maintenanceId := requiredUUIDStringAttribute()
	capellaschema.AddAttr(attrs, "maintenance_id", clusterMaintenanceScheduleBuilder, maintenanceId)
	maintenanceId.MarkdownDescription = capellaschema.ClusterMaintenanceScheduleIdDescription

	queueAt := rfc3339Attribute(required)
	capellaschema.AddAttr(attrs, "queue_at", clusterMaintenanceScheduleBuilder, queueAt)
	queueAt.MarkdownDescription = capellaschema.ClusterMaintenanceScheduleQueueAtDescription

	// The published OpenAPI spec does not carry the maintenance schemas yet, so the attributes below
	// supply a fallback description; AddAttr prefers the spec as soon as it has one.
	versionId := stringAttribute([]string{computed})
	versionId.MarkdownDescription = capellaschema.ClusterMaintenanceVersionIdDescription
	capellaschema.AddAttr(attrs, "version_id", clusterMaintenanceScheduleBuilder, versionId)

	addClusterMaintenanceDetailsResourceAttributes(attrs, clusterMaintenanceScheduleBuilder)

	return schema.Schema{
		MarkdownDescription: "Manages the queue time of an existing cluster maintenance. " +
			"This resource does not create a maintenance: it adopts one listed by the `couchbase-capella_cluster_maintenances` data source " +
			"and reschedules it to `queue_at`. Only `pending` or `queued` maintenance can be rescheduled, to a time that is not in the past or after `window.end_date`.\n\n" +
			"Destroying this resource only removes it from the Terraform state; the maintenance keeps its last queue time.",
		Attributes: attrs,
	}
}

// addClusterMaintenanceDetailsResourceAttributes adds the computed attributes of
// providerschema.ClusterMaintenanceDetails, matching the cluster maintenance data sources.
func addClusterMaintenanceDetailsResourceAttributes(attrs map[string]schema.Attribute, builder *capellaschema.SchemaBuilder) {
	for name, description := range map[string]string{
		"title":         capellaschema.ClusterMaintenanceTitleDescription,
		"description":   capellaschema.ClusterMaintenanceDescriptionDescription,
		"priority":      capellaschema.ClusterMaintenancePriorityDescription,
		"initiated_by":  capellaschema.ClusterMaintenanceInitiatedByDescription,
		"current_state": capellaschema.ClusterMaintenanceCurrentStateDescription,
	} {
		attr := stringAttribute([]string{computed})
		attr.MarkdownDescription = description
		capellaschema.AddAttr(attrs, name, builder, attr)
	}
	for name, description := range map[string]string{
		"self_service_end_date": capellaschema.ClusterMaintenanceSelfServiceEndDateDescription,
		"completed_at":          capellaschema.ClusterMaintenanceCompletedAtDescription,
	} {
		attr := rfc3339Attribute(computed)
		attr.MarkdownDescription = description
		capellaschema.AddAttr(attrs, name, builder, attr)
	}

	releaseNotes := &schema.ListAttribute{Computed: true, ElementType: types.StringType}
	releaseNotes.MarkdownDescription = capellaschema.ClusterMaintenanceReleaseNotesDescription
	capellaschema.AddAttr(attrs, "release_notes", builder, releaseNotes)

	windowAttrs := make(map[string]schema.Attribute)
	windowStart := rfc3339Attribute(computed)
	windowStart.MarkdownDescription = capellaschema.ClusterMaintenanceWindowStartDateDescription
	capellaschema.AddAttr(windowAttrs, "start_date", builder, windowStart)
	windowEnd := rfc3339Attribute(computed)
	windowEnd.MarkdownDescription = capellaschema.ClusterMaintenanceWindowEndDateDescription
	capellaschema.AddAttr(windowAttrs, "end_date", builder, windowEnd)
	window := &schema.SingleNestedAttribute{Computed: true, Attributes: windowAttrs}
	window.MarkdownDescription = capellaschema.ClusterMaintenanceWindowDescription
	capellaschema.AddAttr(attrs, "window", builder, window)

	progressAttrs := make(map[string]schema.Attribute)
	progressStart := rfc3339Attribute(computed)
	progressStart.MarkdownDescription = capellaschema.ClusterMaintenanceProgressStartTimeDescription
	capellaschema.AddAttr(progressAttrs, "start_time", builder, progressStart)
	progressPercentage := &schema.Int64Attribute{Computed: true}
	progressPercentage.MarkdownDescription = capellaschema.ClusterMaintenanceProgressPercentageDescription
	capellaschema.AddAttr(progressAttrs, "completion_percentage", builder, progressPercentage)
	progressStep := stringAttribute([]string{computed})
	progressStep.MarkdownDescription = capellaschema.ClusterMaintenanceProgressCurrentStepDescription
	capellaschema.AddAttr(progressAttrs, "current_step", builder, progressStep)
	progress := &schema.SingleNestedAttribute{Computed: true, Attributes: progressAttrs}
	progress.MarkdownDescription = capellaschema.ClusterMaintenanceProgressDescription
	capellaschema.AddAttr(attrs, "progress", builder, progress)

	capellaschema.AddAttr(attrs, "audit", builder, computedAuditAttribute())
}
