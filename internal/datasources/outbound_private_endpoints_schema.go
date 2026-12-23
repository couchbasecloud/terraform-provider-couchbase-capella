package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var outboundPrivateEndpointsBuilder = capellaschema.NewSchemaBuilder("outboundPrivateEndpoints", "OutboundPrivateEndpoint")

// OutboundPrivateEndpointsSchema returns the schema for the outbound_private_endpoints data source.
// Each item has the couchbase-capella_outbound_private_endpoint resource's attributes and
// status_checked_at.
func OutboundPrivateEndpointsSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", outboundPrivateEndpointsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", outboundPrivateEndpointsBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "cluster_id", outboundPrivateEndpointsBuilder, requiredUUIDString())

	dataAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(dataAttrs, "id", outboundPrivateEndpointsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "organization_id", outboundPrivateEndpointsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "project_id", outboundPrivateEndpointsBuilder, computedString())
	capellaschema.AddAttr(dataAttrs, "cluster_id", outboundPrivateEndpointsBuilder, computedString())
	addOutboundPrivateEndpointAttrs(dataAttrs, outboundPrivateEndpointsBuilder)

	capellaschema.AddAttr(attrs, "data", outboundPrivateEndpointsBuilder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: dataAttrs,
		},
	}, "ListOutboundPrivateEndpointsResponse")

	return schema.Schema{
		MarkdownDescription: "The data source to retrieve every outbound private endpoint on a cluster, newest first. " +
			"Pending, failed and deleting endpoints are included. " +
			"Each status is the last one Capella saved, read from the cloud at status_checked_at. " +
			"To read the current status of a linked or rejected endpoint, use the couchbase-capella_outbound_private_endpoint data source.",
		Attributes: attrs,
	}
}
