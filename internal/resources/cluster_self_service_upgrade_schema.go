package resources

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterSelfServiceUpgradeBuilder = capellaschema.NewSchemaBuilder("clusterSelfServiceUpgrade", "Maintenance")

// ClusterSelfServiceUpgradeSchema returns the schema for the ClusterSelfServiceUpgrade resource.
func ClusterSelfServiceUpgradeSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", clusterSelfServiceUpgradeBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", clusterSelfServiceUpgradeBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", clusterSelfServiceUpgradeBuilder, requiredUUIDStringAttribute())

	// The published OpenAPI spec does not carry the self-service upgrade schemas yet, so the attributes
	// below supply a fallback description; AddAttr prefers the spec as soon as it has one.
	id := stringAttribute([]string{computed, useStateForUnknown})
	id.MarkdownDescription = capellaschema.ClusterSelfServiceUpgradeIdDescription
	capellaschema.AddAttr(attrs, "id", clusterSelfServiceUpgradeBuilder, id)

	// PUT changes the version and queue time of a pending or queued upgrade in place. Once the upgrade
	// has finished the API refuses the PUT, so a change to either replaces the resource instead.
	versionId := requiredStringAttributeNoReplace()
	versionId.PlanModifiers = append(versionId.PlanModifiers, requiresReplaceOnceFinished())
	versionId.MarkdownDescription = capellaschema.ClusterSelfServiceUpgradeVersionIdDescription
	capellaschema.AddAttr(attrs, "version_id", clusterSelfServiceUpgradeBuilder, versionId)

	queueAt := rfc3339Attribute(optional, computed, useStateForUnknown)
	queueAt.PlanModifiers = append(queueAt.PlanModifiers, requiresReplaceOnceFinished())
	queueAt.MarkdownDescription = capellaschema.ClusterSelfServiceUpgradeQueueAtDescription
	capellaschema.AddAttr(attrs, "queue_at", clusterSelfServiceUpgradeBuilder, queueAt)

	currentState := stringAttribute([]string{computed})
	currentState.MarkdownDescription = capellaschema.ClusterMaintenanceCurrentStateDescription
	capellaschema.AddAttr(attrs, "current_state", clusterSelfServiceUpgradeBuilder, currentState)

	completedAt := rfc3339Attribute(computed)
	completedAt.MarkdownDescription = capellaschema.ClusterMaintenanceCompletedAtDescription
	capellaschema.AddAttr(attrs, "completed_at", clusterSelfServiceUpgradeBuilder, completedAt)

	capellaschema.AddAttr(attrs, "audit", clusterSelfServiceUpgradeBuilder, computedAuditAttribute())

	return schema.Schema{
		MarkdownDescription: "Manages a self-service upgrade of a cluster, either now or at `queue_at`. " +
			"Pick `version_id` from the `couchbase-capella_cluster_self_service_upgrade_available_versions` data source.\n\n" +
			"`version_id` and `queue_at` can be changed in place while the upgrade is `pending` or `queued`. " +
			"Changing `version_id` or `queue_at` after the upgrade has finished replaces the resource with a new upgrade. " +
			"Destroying this resource cancels a `pending` or `queued` upgrade; an upgrade that has finished (`completed`, `failed` or `cancelled`) is only removed from the Terraform state.\n\n" +
			"The upgrade is read through the cluster maintenance endpoints, which need the Organization Owner or Project Owner role.",
		Attributes: attrs,
	}
}
