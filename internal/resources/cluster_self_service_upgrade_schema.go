package resources

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterSelfServiceUpgradeBuilder = capellaschema.NewSchemaBuilder("clusterSelfServiceUpgrade", "Maintenance")

// ClusterSelfServiceUpgradeSchema returns the schema for the ClusterSelfServiceUpgrade resource.
func ClusterSelfServiceUpgradeSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", clusterSelfServiceUpgradeBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", clusterSelfServiceUpgradeBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", clusterSelfServiceUpgradeBuilder, requiredUUIDStringAttribute())

	// The spec's Maintenance schema describes a maintenance record rather than the upgrade to request,
	// and AddAttr overwrites the description with the spec's, so these three are set after it.
	id := stringAttribute([]string{computed, useStateForUnknown})
	capellaschema.AddAttr(attrs, "id", clusterSelfServiceUpgradeBuilder, id)
	id.MarkdownDescription = capellaschema.ClusterSelfServiceUpgradeIdDescription

	// PUT changes the version and queue time of a pending or queued upgrade in place. Once the upgrade
	// has finished the API refuses the PUT, so a change to either replaces the resource instead.
	versionId := requiredStringAttributeNoReplace()
	versionId.PlanModifiers = append(versionId.PlanModifiers, requiresReplaceOnceFinished())
	capellaschema.AddAttr(attrs, "version_id", clusterSelfServiceUpgradeBuilder, versionId)
	versionId.MarkdownDescription = capellaschema.ClusterSelfServiceUpgradeVersionIdDescription

	queueAt := rfc3339Attribute(optional, computed, useStateForUnknown)
	queueAt.PlanModifiers = append(queueAt.PlanModifiers, requiresReplaceWhenMovedOnceFinished())
	capellaschema.AddAttr(attrs, "queue_at", clusterSelfServiceUpgradeBuilder, queueAt)
	queueAt.MarkdownDescription = capellaschema.ClusterSelfServiceUpgradeQueueAtDescription

	// The published OpenAPI spec does not carry the maintenance schemas yet, so the attributes below
	// supply a fallback description; AddAttr prefers the spec as soon as it has one.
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

// requiresReplaceWhenMovedOnceFinished is requiresReplaceOnceFinished for a time. Writing the same
// instant in another format is not a change, so it must not replace a finished upgrade: the
// replacement would start a new one.
func requiresReplaceWhenMovedOnceFinished() planmodifier.String {
	const description = "Replaces the resource when the time moves after the upgrade has completed, failed or been cancelled."

	return stringplanmodifier.RequiresReplaceIf(
		func(ctx context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if isSameRFC3339Instant(req.StateValue, req.PlanValue) {
				return
			}
			var currentState types.String
			resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("current_state"), &currentState)...)
			if resp.Diagnostics.HasError() {
				return
			}
			resp.RequiresReplace = isTerminalSelfServiceUpgradeState(currentState.ValueString())
		},
		description,
		description,
	)
}

// isSameRFC3339Instant reports whether both values are valid RFC3339 times of the same instant.
func isSameRFC3339Instant(a, b types.String) bool {
	timeA, errA := time.Parse(time.RFC3339, a.ValueString())
	timeB, errB := time.Parse(time.RFC3339, b.ValueString())
	return errA == nil && errB == nil && timeA.Equal(timeB)
}
