package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var outboundPrivateEndpointBuilder = capellaschema.NewSchemaBuilder("outboundPrivateEndpoint", "OutboundPrivateEndpoint")

// OutboundPrivateEndpointSchema returns the schema for the outbound_private_endpoint data source.
func OutboundPrivateEndpointSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "organization_id", outboundPrivateEndpointBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", outboundPrivateEndpointBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "cluster_id", outboundPrivateEndpointBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "id", outboundPrivateEndpointBuilder, requiredUUIDString())
	addOutboundPrivateEndpointAttrs(attrs, outboundPrivateEndpointBuilder)

	return schema.Schema{
		MarkdownDescription: "The data source to retrieve one outbound private endpoint on a cluster. " +
			"Capella reads the status of a linked or rejected endpoint from the cloud first, so it shows a connection you have since accepted or removed. " +
			"If the cloud can't be read within 30 seconds, the last saved status is returned. status_checked_at is when the status was read. " +
			"A failed status with the failure reason endpointRemoved means the endpoint was linked or rejected and is now gone from the cloud.",
		Attributes: attrs,
	}
}

// addOutboundPrivateEndpointAttrs adds the computed attributes the outbound_private_endpoint and
// outbound_private_endpoints data sources share: everything but the IDs.
func addOutboundPrivateEndpointAttrs(attrs map[string]schema.Attribute, builder *capellaschema.SchemaBuilder) {
	capellaschema.AddAttr(attrs, "name", builder, computedString())
	capellaschema.AddAttr(attrs, "endpoint_type", builder, computedString())
	capellaschema.AddAttr(attrs, "service_name", builder, computedString())
	capellaschema.AddAttr(attrs, "hostname", builder, computedString())

	cloudProviderAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(cloudProviderAttrs, "type", builder, computedString(), "OutboundPrivateEndpointCloudProvider")
	capellaschema.AddAttr(cloudProviderAttrs, "region", builder, computedString(), "OutboundPrivateEndpointCloudProvider")
	capellaschema.AddAttr(attrs, "cloud_provider", builder, &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: cloudProviderAttrs,
	})

	capellaschema.AddAttr(attrs, "provider_endpoint_id", builder, computedString())
	capellaschema.AddAttr(attrs, "status", builder, computedString())
	capellaschema.AddAttr(attrs, "failure_reason", builder, computedString())
	capellaschema.AddAttr(attrs, "provider_status", builder, computedString())
	capellaschema.AddAttr(attrs, "status_checked_at", builder, computedRFC3339())
	capellaschema.AddAttr(attrs, "is_custom_hostname", builder, computedBool())
	capellaschema.AddAttr(attrs, "ip_addresses", builder, computedStringList())

	awsIpAddressAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(awsIpAddressAttrs, "ip_address", builder, computedString(), "AWSOutboundPrivateEndpointIpAddress")
	capellaschema.AddAttr(awsIpAddressAttrs, "availability_zone", builder, computedString(), "AWSOutboundPrivateEndpointIpAddress")

	awsAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(awsAttrs, "regional_dns_name", builder, computedString(), "AWSOutboundPrivateEndpoint")
	capellaschema.AddAttr(awsAttrs, "ip_addresses", builder, &schema.ListNestedAttribute{
		Computed: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: awsIpAddressAttrs,
		},
	}, "AWSOutboundPrivateEndpoint")
	capellaschema.AddAttr(awsAttrs, "availability_zones", builder, computedStringList(), "AWSOutboundPrivateEndpoint")

	providerConfigAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(providerConfigAttrs, "aws", builder, &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: awsAttrs,
	})
	capellaschema.AddAttr(attrs, "provider_config", builder, &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: providerConfigAttrs,
	})

	capellaschema.AddAttr(attrs, "audit", builder, computedAudit())
}
