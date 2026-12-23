package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterMaintenancesBuilder = capellaschema.NewSchemaBuilder("clusterMaintenances", "Maintenance")

// ClusterMaintenancesSchema returns the schema for the ClusterMaintenances data source.
func ClusterMaintenancesSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", clusterMaintenancesBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", clusterMaintenancesBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "cluster_id", clusterMaintenancesBuilder, requiredUUIDString())

	dataAttrs := make(map[string]schema.Attribute)
	for name, description := range map[string]string{
		"id":         capellaschema.ClusterMaintenanceIdDescription,
		"version_id": capellaschema.ClusterMaintenanceVersionIdDescription,
	} {
		attr := computedString()
		attr.MarkdownDescription = description
		capellaschema.AddAttr(dataAttrs, name, clusterMaintenancesBuilder, attr)
	}
	queueAt := computedRFC3339()
	queueAt.MarkdownDescription = capellaschema.ClusterMaintenanceQueueAtDescription
	capellaschema.AddAttr(dataAttrs, "queue_at", clusterMaintenancesBuilder, queueAt)
	addClusterMaintenanceDetailsAttributes(dataAttrs, clusterMaintenancesBuilder)

	capellaschema.AddAttr(attrs, "data", clusterMaintenancesBuilder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: dataAttrs,
		},
	})

	return schema.Schema{
		MarkdownDescription: "The data source lists the maintenance records of a cluster, whether Couchbase or the customer started them.",
		Attributes:          attrs,
	}
}

// addClusterMaintenanceDetailsAttributes adds the read-only attributes of a cluster maintenance
// record, the fields of providerschema.ClusterMaintenanceDetails. The published OpenAPI spec does
// not carry the maintenance schemas yet, so each attribute supplies a fallback description; AddAttr
// prefers the spec as soon as it has one.
func addClusterMaintenanceDetailsAttributes(attrs map[string]schema.Attribute, builder *capellaschema.SchemaBuilder) {
	for name, description := range map[string]string{
		"title":         capellaschema.ClusterMaintenanceTitleDescription,
		"description":   capellaschema.ClusterMaintenanceDescriptionDescription,
		"priority":      capellaschema.ClusterMaintenancePriorityDescription,
		"initiated_by":  capellaschema.ClusterMaintenanceInitiatedByDescription,
		"current_state": capellaschema.ClusterMaintenanceCurrentStateDescription,
	} {
		attr := computedString()
		attr.MarkdownDescription = description
		capellaschema.AddAttr(attrs, name, builder, attr)
	}
	for name, description := range map[string]string{
		"self_service_end_date": capellaschema.ClusterMaintenanceSelfServiceEndDateDescription,
		"completed_at":          capellaschema.ClusterMaintenanceCompletedAtDescription,
	} {
		attr := computedRFC3339()
		attr.MarkdownDescription = description
		capellaschema.AddAttr(attrs, name, builder, attr)
	}

	releaseNotes := computedStringList()
	releaseNotes.MarkdownDescription = capellaschema.ClusterMaintenanceReleaseNotesDescription
	capellaschema.AddAttr(attrs, "release_notes", builder, releaseNotes)

	windowAttrs := make(map[string]schema.Attribute)
	windowStart := computedRFC3339()
	windowStart.MarkdownDescription = capellaschema.ClusterMaintenanceWindowStartDateDescription
	capellaschema.AddAttr(windowAttrs, "start_date", builder, windowStart)
	windowEnd := computedRFC3339()
	windowEnd.MarkdownDescription = capellaschema.ClusterMaintenanceWindowEndDateDescription
	capellaschema.AddAttr(windowAttrs, "end_date", builder, windowEnd)
	window := &schema.SingleNestedAttribute{Computed: true, Attributes: windowAttrs}
	window.MarkdownDescription = capellaschema.ClusterMaintenanceWindowDescription
	capellaschema.AddAttr(attrs, "window", builder, window)

	progressAttrs := make(map[string]schema.Attribute)
	progressStart := computedRFC3339()
	progressStart.MarkdownDescription = capellaschema.ClusterMaintenanceProgressStartTimeDescription
	capellaschema.AddAttr(progressAttrs, "start_time", builder, progressStart)
	progressPercentage := computedInt64()
	progressPercentage.MarkdownDescription = capellaschema.ClusterMaintenanceProgressPercentageDescription
	capellaschema.AddAttr(progressAttrs, "completion_percentage", builder, progressPercentage)
	progressStep := computedString()
	progressStep.MarkdownDescription = capellaschema.ClusterMaintenanceProgressCurrentStepDescription
	capellaschema.AddAttr(progressAttrs, "current_step", builder, progressStep)
	progress := &schema.SingleNestedAttribute{Computed: true, Attributes: progressAttrs}
	progress.MarkdownDescription = capellaschema.ClusterMaintenanceProgressDescription
	capellaschema.AddAttr(attrs, "progress", builder, progress)

	capellaschema.AddAttr(attrs, "audit", builder, computedAudit())
}
