package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var bucketRateLimitingBuilder = capellaschema.NewSchemaBuilder("bucketRateLimiting")

// BucketRateLimitingSchema returns the schema for the BucketRateLimiting data source.
func BucketRateLimitingSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", bucketRateLimitingBuilder, requiredString())
	capellaschema.AddAttr(attrs, "project_id", bucketRateLimitingBuilder, requiredString())
	capellaschema.AddAttr(attrs, "cluster_id", bucketRateLimitingBuilder, requiredString())

	throttleEnabled := computedBool()
	throttleEnabled.MarkdownDescription = "Whether bucket rate limiting is on for every bucket in the cluster."
	capellaschema.AddAttr(attrs, "throttle_enabled", bucketRateLimitingBuilder, throttleEnabled)

	nodeCapacity := computedInt64()
	nodeCapacity.MarkdownDescription = "The units per second that all buckets on a Data Service node can consume together. Null means no limit."
	capellaschema.AddAttr(attrs, "node_capacity", bucketRateLimitingBuilder, nodeCapacity)

	return schema.Schema{
		MarkdownDescription: "The data source to retrieve the bucket rate limiting settings of an operational cluster. Requires Couchbase Server 8.5 or later.",
		Attributes:          attrs,
	}
}
