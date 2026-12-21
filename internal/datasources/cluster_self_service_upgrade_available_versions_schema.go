package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterSelfServiceUpgradeAvailableVersionsBuilder = capellaschema.NewSchemaBuilder("clusterSelfServiceUpgradeAvailableVersions", "AvailableUpgradeVersion")

// ClusterSelfServiceUpgradeAvailableVersionsSchema returns the schema for the ClusterSelfServiceUpgradeAvailableVersions data source.
func ClusterSelfServiceUpgradeAvailableVersionsSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", clusterSelfServiceUpgradeAvailableVersionsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", clusterSelfServiceUpgradeAvailableVersionsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "cluster_id", clusterSelfServiceUpgradeAvailableVersionsBuilder, requiredUUIDString())

	// The published OpenAPI spec does not carry the self-service upgrade schemas yet, so these attributes
	// supply a fallback description; AddAttr prefers the spec as soon as it has one.
	dataAttrs := make(map[string]schema.Attribute)
	for name, description := range map[string]string{
		"id":          capellaschema.ClusterAvailableVersionIdDescription,
		"title":       capellaschema.AvailableVersionTitleDescription,
		"description": capellaschema.AvailableVersionDescriptionDescription,
		"priority":    capellaschema.AvailableVersionPriorityDescription,
	} {
		attr := computedString()
		attr.MarkdownDescription = description
		capellaschema.AddAttr(dataAttrs, name, clusterSelfServiceUpgradeAvailableVersionsBuilder, attr)
	}
	releaseNotes := computedStringList()
	releaseNotes.MarkdownDescription = capellaschema.AvailableVersionReleaseNotesDescription
	capellaschema.AddAttr(dataAttrs, "release_notes", clusterSelfServiceUpgradeAvailableVersionsBuilder, releaseNotes)

	capellaschema.AddAttr(attrs, "data", clusterSelfServiceUpgradeAvailableVersionsBuilder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: dataAttrs,
		},
	})

	return schema.Schema{
		MarkdownDescription: "The data source lists the Couchbase Server versions a cluster can be upgraded to through a self-service upgrade. " +
			"The list is empty when no self-service upgrade is available. " +
			"Use a version's `id` as the `version_id` of the `couchbase-capella_cluster_self_service_upgrade` resource.",
		Attributes: attrs,
	}
}
