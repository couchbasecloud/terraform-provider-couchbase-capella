package resources

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	clusterapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster"
	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var clusterBuilder = capellaschema.NewSchemaBuilder("cluster")

func ClusterSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)

	capellaschema.AddAttr(attrs, "id", clusterBuilder, stringAttribute([]string{computed, useStateForUnknown}))
	capellaschema.AddAttr(attrs, "organization_id", clusterBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", clusterBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "name", clusterBuilder, stringAttribute([]string{required}), "CreateClusterRequest")
	capellaschema.AddAttr(attrs, "description", clusterBuilder, stringAttribute([]string{optional, computed}))
	zones := stringSetAttribute(optional, computed, useStateForUnknown, requiresReplaceIfConfigured)
	capellaschema.AddAttr(attrs, "zones", clusterBuilder, zones)
	// Set after AddAttr: the published OpenAPI description still says only single AZ is supported.
	zones.MarkdownDescription = "The AWS availability zone IDs (for example `use1-az1`) to deploy the cluster in. " +
		"Only supported for AWS clusters: at most 1 zone for a single AZ cluster, and exactly 3 unique zones in the cluster's region for a multi AZ cluster. " +
		"If omitted, Capella chooses the zones and they are read back into state; an empty list also lets Capella choose, but keeps zones empty in state. " +
		"Changing this forces a new cluster to be created."
	capellaschema.AddAttr(attrs, "enable_private_dns_resolution", clusterBuilder, boolDefaultAttribute(false, optional, computed, requiresReplace))
	capellaschema.AddAttr(attrs, "deletion_protection", clusterBuilder, boolAttribute(computed))

	cloudProviderAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(cloudProviderAttrs, "type", clusterBuilder, stringAttribute([]string{required}), "CloudProvider")
	capellaschema.AddAttr(cloudProviderAttrs, "region", clusterBuilder, stringAttribute([]string{required}), "CloudProvider")
	capellaschema.AddAttr(cloudProviderAttrs, "cidr", clusterBuilder, stringAttribute([]string{required}), "CloudProvider")

	capellaschema.AddAttr(attrs, "cloud_provider", clusterBuilder, &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: cloudProviderAttrs,
		PlanModifiers: []planmodifier.Object{
			objectplanmodifier.RequiresReplace(),
		},
	})

	capellaschema.AddAttr(attrs, "configuration_type", clusterBuilder, stringAttribute([]string{optional, computed, deprecated}))

	couchbaseServerAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(couchbaseServerAttrs, "version", clusterBuilder, stringAttribute([]string{optional, computed}))

	capellaschema.AddAttr(attrs, "couchbase_server", clusterBuilder, &schema.SingleNestedAttribute{
		Optional:   true,
		Computed:   true,
		Attributes: couchbaseServerAttrs,
		PlanModifiers: []planmodifier.Object{
			objectplanmodifier.RequiresReplace(),
			objectplanmodifier.UseStateForUnknown(),
		},
	})

	computeAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(computeAttrs, "cpu", clusterBuilder, int64Attribute(required))
	capellaschema.AddAttr(computeAttrs, "ram", clusterBuilder, int64Attribute(required))

	diskAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(diskAttrs, "type", clusterBuilder, stringAttribute([]string{required}, stringvalidator.OneOf("gp3", "io2", "P6", "P10", "P15", "P20", "P30", "P40", "P50", "P60", "Ultra", "pd-ssd")))
	// useStateForUnknown: service_groups is a set, and Terraform correlates set elements by
	// value, so changing anything inside an element (node count, cpu/ram, services) leaves it
	// with no prior element to correlate against and its Optional+Computed attributes plan as
	// unknown. The update path reads these straight into the request body, where an unknown
	// unwraps to 0, so an ordinary scale-up of a cluster whose config omits them would send
	// "storage": 0. Resolving back to prior state keeps the values the cluster already has.
	capellaschema.AddAttr(diskAttrs, "storage", clusterBuilder, int64Attribute(optional, computed, useStateForUnknown))
	capellaschema.AddAttr(diskAttrs, "iops", clusterBuilder, int64Attribute(optional, computed, useStateForUnknown))
	capellaschema.AddAttr(diskAttrs, "autoexpansion", clusterBuilder, boolAttribute(optional, computed))

	nodeAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(nodeAttrs, "compute", clusterBuilder, &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: computeAttrs,
	})
	capellaschema.AddAttr(nodeAttrs, "disk", clusterBuilder, &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: diskAttrs,
	})

	serviceGroupAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(serviceGroupAttrs, "node", clusterBuilder, &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: nodeAttrs,
	})
	capellaschema.AddAttr(serviceGroupAttrs, "num_of_nodes", clusterBuilder, int64Attribute(required))
	capellaschema.AddAttr(serviceGroupAttrs, "services", clusterBuilder, &schema.SetAttribute{
		Required:    true,
		ElementType: types.StringType,
		Validators: []validator.Set{
			setvalidator.SizeAtLeast(1),
		},
	})

	capellaschema.AddAttr(attrs, "service_groups", clusterBuilder, &schema.SetNestedAttribute{
		Required: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: serviceGroupAttrs,
		},
	}, "CreateClusterRequest")

	availabilityAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(availabilityAttrs, "type", clusterBuilder, stringAttribute([]string{required}), "Availability")

	capellaschema.AddAttr(attrs, "availability", clusterBuilder, &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: availabilityAttrs,
		PlanModifiers: []planmodifier.Object{
			objectplanmodifier.RequiresReplace(),
		},
	})

	supportAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(supportAttrs, "plan", clusterBuilder, stringAttribute([]string{required}), "Support")
	capellaschema.AddAttr(supportAttrs, "timezone", clusterBuilder, stringAttribute([]string{computed, optional}), "Support")

	capellaschema.AddAttr(attrs, "support", clusterBuilder, &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: supportAttrs,
	})

	capellaschema.AddAttr(attrs, "current_state", clusterBuilder, stringAttribute([]string{computed}))
	connectionString := stringAttribute([]string{computed})
	capellaschema.AddAttr(attrs, "connection_string", clusterBuilder, connectionString)
	connectionString.MarkdownDescription += capellaschema.MongoConnectionStringDescription

	compatibilityType := stringAttribute(
		[]string{optional, computed, useStateForUnknown, requiresReplaceIfConfigured},
		stringvalidator.OneOf(string(clusterapi.CompatibilityTypeCouchbase), string(clusterapi.CompatibilityTypeMongo)),
	)
	capellaschema.AddAttr(attrs, "compatibility_type", clusterBuilder, compatibilityType, "CreateClusterRequest")
	// Set after AddAttr because the field is not in the published OpenAPI spec yet.
	compatibilityType.MarkdownDescription = "The client API the cluster is reachable through, either `couchbase` or `mongo`. Defaults to `couchbase`. " +
		"A `mongo` cluster is MongoDB compatible: it must be on AWS, run Couchbase Server 8.0.4 or later, and run only the data, index and query services, all three of which are required. " +
		"Only available to organizations that have MongoDB compatibility enabled. Changing this forces a new cluster to be created."
	capellaschema.AddAttr(attrs, "app_service_id", clusterBuilder, stringAttribute([]string{computed}))
	capellaschema.AddAttr(attrs, "audit", clusterBuilder, computedAuditAttribute())
	capellaschema.AddAttr(attrs, "if_match", clusterBuilder, stringAttribute([]string{optional}))
	capellaschema.AddAttr(attrs, "etag", clusterBuilder, stringAttribute([]string{computed}))

	return schema.Schema{
		MarkdownDescription: "Manages the operational cluster resource.",
		Attributes:          attrs,
	}
}
