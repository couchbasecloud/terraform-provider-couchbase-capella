package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var bucketsBuilder = capellaschema.NewSchemaBuilder("buckets")

// BucketsSchema returns the schema for the Buckets data source.
func BucketsSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", bucketsBuilder, requiredString())
	capellaschema.AddAttr(attrs, "project_id", bucketsBuilder, requiredString())
	capellaschema.AddAttr(attrs, "cluster_id", bucketsBuilder, requiredString())

	dataAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(dataAttrs, "id", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "name", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "organization_id", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "project_id", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "cluster_id", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "type", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "storage_backend", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "memory_allocation_in_mb", bucketsBuilder, computedInt64())
	capellaschema.AddAttr(dataAttrs, "bucket_conflict_resolution", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "durability_level", bucketsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "replicas", bucketsBuilder, computedInt64())
	capellaschema.AddAttr(dataAttrs, "vbuckets", bucketsBuilder, computedInt64())
	capellaschema.AddAttr(dataAttrs, "flush", bucketsBuilder, computedBool())
	capellaschema.AddAttr(dataAttrs, "time_to_live_in_seconds", bucketsBuilder, computedInt64())
	capellaschema.AddAttr(dataAttrs, "eviction_policy", bucketsBuilder, computedString())
	throttleReserved := computedInt64()
	throttleReserved.MarkdownDescription = "The units per second guaranteed to the bucket. 0 means no reservation."
	capellaschema.AddAttr(dataAttrs, "throttle_reserved", bucketsBuilder, throttleReserved)
	throttleHardLimit := computedInt64()
	throttleHardLimit.MarkdownDescription = "The most units per second the bucket can consume. Null means no limit."
	capellaschema.AddAttr(dataAttrs, "throttle_hard_limit", bucketsBuilder, throttleHardLimit)

	statsAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(statsAttrs, "item_count", bucketsBuilder, computedInt64())
	capellaschema.AddAttr(statsAttrs, "ops_per_second", bucketsBuilder, computedInt64())
	capellaschema.AddAttr(statsAttrs, "disk_used_in_mib", bucketsBuilder, computedInt64())
	capellaschema.AddAttr(statsAttrs, "memory_used_in_mib", bucketsBuilder, computedInt64())

	capellaschema.AddAttr(dataAttrs, "stats", bucketsBuilder, &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: statsAttrs,
	})

	capellaschema.AddAttr(attrs, "data", bucketsBuilder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: dataAttrs,
		},
	})

	return schema.Schema{
		MarkdownDescription: "The data source to retrieve buckets for a cluster.",
		Attributes:          attrs,
	}
}
