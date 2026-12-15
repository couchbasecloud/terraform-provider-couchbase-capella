package resources

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var otelMetricsExportBuilder = capellaschema.NewSchemaBuilder("otelMetricsExport", "CreateOtelExportMetricsRequest")

// OtelMetricsExportSchema returns the schema for the OpenTelemetry metrics export resource.
func OtelMetricsExportSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "organization_id", otelMetricsExportBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", otelMetricsExportBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "id", otelMetricsExportBuilder, stringAttribute([]string{computed, useStateForUnknown}), "GetOtelExportIntegrationResponse")

	capellaschema.AddAttr(attrs, "name", otelMetricsExportBuilder, stringAttribute([]string{required}, stringvalidator.LengthAtLeast(1)))
	capellaschema.AddAttr(attrs, "kind", otelMetricsExportBuilder, stringAttribute([]string{required, requiresReplace},
		stringvalidator.OneOf("datadog", "dynatrace", "customEndpoint")))
	capellaschema.AddAttr(attrs, "destination", otelMetricsExportBuilder, otelExportDestinationAttribute(otelMetricsExportBuilder))
	capellaschema.AddAttr(attrs, "targets", otelMetricsExportBuilder, otelMetricsExportTargetsAttribute())
	capellaschema.AddAttr(attrs, "metrics", otelMetricsExportBuilder, otelMetricsExportMetricsAttribute())
	capellaschema.AddAttr(attrs, "tags", otelMetricsExportBuilder, &schema.MapAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Validators:  []validator.Map{mapvalidator.SizeBetween(1, 5)},
	})
	capellaschema.AddAttr(attrs, "enabled", otelMetricsExportBuilder, boolDefaultAttribute(true, optional, computed), "UpdateOtelExportRequest")

	capellaschema.AddAttr(attrs, "metrics_as_of", otelMetricsExportBuilder, stringAttribute([]string{computed}), "GetOtelExportIntegrationResponse")
	capellaschema.AddAttr(attrs, "connection_status", otelMetricsExportBuilder, stringAttribute([]string{computed}), "GetOtelExportIntegrationResponse")
	capellaschema.AddAttr(attrs, "connection_failure", otelMetricsExportBuilder, stringAttribute([]string{computed}), "GetOtelExportIntegrationResponse")
	capellaschema.AddAttr(attrs, "audit", otelMetricsExportBuilder, computedAuditAttribute(), "GetOtelExportIntegrationResponse")

	return schema.Schema{
		MarkdownDescription: "The OpenTelemetry metrics export resource sends metrics from clusters in a project to an OpenTelemetry (OTLP) endpoint, such as Datadog, Dynatrace or your own collector. Capella checks the destination accepts the credential before it saves a create or an update. The credential's secret is never returned by the API, so it is kept from your configuration.",
		Attributes:          attrs,
	}
}

// otelExportDestinationAttribute is the destination of a metrics or logs export. builder looks up
// the descriptions for the resource it is part of.
func otelExportDestinationAttribute(builder *capellaschema.SchemaBuilder) *schema.SingleNestedAttribute {
	credentialAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(credentialAttrs, "header_name", builder, &schema.StringAttribute{
		Optional:      true,
		Computed:      true,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}, "CreateOtelExportCredentialRequest")
	capellaschema.AddAttr(credentialAttrs, "secret", builder,
		stringAttribute([]string{required, sensitive}, stringvalidator.LengthAtLeast(1)), "CreateOtelExportCredentialRequest")
	capellaschema.AddAttr(credentialAttrs, "secret_last4", builder, stringAttribute([]string{computed}), "DestinationResponse")

	destinationAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(destinationAttrs, "endpoint", builder,
		stringAttribute([]string{required}, stringvalidator.LengthAtLeast(1)), "CreateOtelExportDestinationRequest")
	capellaschema.AddAttr(destinationAttrs, "headers", builder, &schema.MapAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Validators:  []validator.Map{mapvalidator.SizeAtLeast(1)},
	}, "CreateOtelExportDestinationRequest")
	capellaschema.AddAttr(destinationAttrs, "credential", builder, &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: credentialAttrs,
	}, "CreateOtelExportDestinationRequest")

	return &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: destinationAttrs,
	}
}

func otelMetricsExportTargetsAttribute() *schema.ListNestedAttribute {
	targetAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(targetAttrs, "cluster_id", otelMetricsExportBuilder, stringAttribute([]string{required}, stringvalidator.RegexMatches(uuidRegex, "must be a valid UUID")), "OtelExportMetricsTarget")
	capellaschema.AddAttr(targetAttrs, "services", otelMetricsExportBuilder, nonEmptyStringSet(true), "OtelExportMetricsTarget")

	return &schema.ListNestedAttribute{
		Required:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: targetAttrs},
		Validators:   []validator.List{listvalidator.SizeAtLeast(1)},
	}
}

func otelMetricsExportMetricsAttribute() *schema.ListNestedAttribute {
	metricAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(metricAttrs, "service", otelMetricsExportBuilder, stringAttribute([]string{required}), "OtelExportMetricSelection")
	capellaschema.AddAttr(metricAttrs, "all", otelMetricsExportBuilder, boolDefaultAttribute(false, optional, computed), "OtelExportMetricSelection")
	capellaschema.AddAttr(metricAttrs, "metric_names", otelMetricsExportBuilder, nonEmptyStringSet(false), "OtelExportMetricSelection")

	return &schema.ListNestedAttribute{
		Required:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: metricAttrs},
		Validators:   []validator.List{listvalidator.SizeAtLeast(1)},
	}
}

// nonEmptyStringSet refuses an empty set. The API drops an empty list from its response, so an
// empty set would read back as null and fail the apply with an inconsistent result.
func nonEmptyStringSet(isRequired bool) *schema.SetAttribute {
	return &schema.SetAttribute{
		Required:    isRequired,
		Optional:    !isRequired,
		ElementType: types.StringType,
		Validators:  []validator.Set{setvalidator.SizeAtLeast(1)},
	}
}
