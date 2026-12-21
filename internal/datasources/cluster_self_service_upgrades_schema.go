package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterSelfServiceUpgradesBuilder = capellaschema.NewSchemaBuilder("clusterSelfServiceUpgrades", "Maintenance")

// ClusterSelfServiceUpgradesSchema returns the schema for the ClusterSelfServiceUpgrades data source.
func ClusterSelfServiceUpgradesSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", clusterSelfServiceUpgradesBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", clusterSelfServiceUpgradesBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "cluster_id", clusterSelfServiceUpgradesBuilder, requiredUUIDString())

	// Self-service upgrades are cluster maintenance records, so the items share their attributes.
	dataAttrs := make(map[string]schema.Attribute)
	for name, description := range map[string]string{
		"id":         capellaschema.ClusterSelfServiceUpgradeIdDescription,
		"version_id": capellaschema.ClusterMaintenanceVersionIdDescription,
	} {
		attr := computedString()
		attr.MarkdownDescription = description
		capellaschema.AddAttr(dataAttrs, name, clusterSelfServiceUpgradesBuilder, attr)
	}
	queueAt := computedRFC3339()
	queueAt.MarkdownDescription = capellaschema.ClusterMaintenanceQueueAtDescription
	capellaschema.AddAttr(dataAttrs, "queue_at", clusterSelfServiceUpgradesBuilder, queueAt)
	addClusterMaintenanceDetailsAttributes(dataAttrs, clusterSelfServiceUpgradesBuilder)

	capellaschema.AddAttr(attrs, "data", clusterSelfServiceUpgradesBuilder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: dataAttrs,
		},
	})

	return schema.Schema{
		MarkdownDescription: "The data source lists the self-service upgrades of a cluster: its maintenance records with `initiated_by` set to `selfService`. " +
			"Every maintenance record, including the ones Couchbase started, is listed by the `couchbase-capella_cluster_maintenances` data source.",
		Attributes: attrs,
	}
}
