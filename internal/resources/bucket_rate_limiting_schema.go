package resources

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var bucketRateLimitingBuilder = capellaschema.NewSchemaBuilder("bucketRateLimiting")

func BucketRateLimitingSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", bucketRateLimitingBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", bucketRateLimitingBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", bucketRateLimitingBuilder, requiredUUIDStringAttribute())

	// Matches PUT, which sets an omitted throttleEnabled to false.
	throttleEnabled := boolDefaultAttribute(false, optional, computed)
	throttleEnabled.MarkdownDescription = "Turns bucket rate limiting on for every bucket in the cluster. Defaults to false."
	capellaschema.AddAttr(attrs, "throttle_enabled", bucketRateLimitingBuilder, throttleEnabled)

	// Not computed: null means no limit.
	nodeCapacity := int64Attribute(optional)
	nodeCapacity.MarkdownDescription = "The units per second that all buckets on a Data Service node can consume together. Must be at least 1, and not less than the total `throttle_reserved` across all buckets. Omit for no limit."
	nodeCapacity.Validators = []validator.Int64{int64validator.AtLeast(1)}
	capellaschema.AddAttr(attrs, "node_capacity", bucketRateLimitingBuilder, nodeCapacity)

	return schema.Schema{
		MarkdownDescription: "This resource allows you to manage the bucket rate limiting settings that apply to every bucket on an operational cluster. " +
			"Requires Couchbase Server 8.5 or later. Destroying this resource returns the cluster to the defaults: rate limiting off and no node capacity.",
		Attributes: attrs,
	}
}
