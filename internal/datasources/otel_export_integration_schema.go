package datasources

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var otelExportIntegrationBuilder = capellaschema.NewSchemaBuilder("otelExportIntegration", "GetOtelExportIntegrationResponse")

// OtelExportIntegrationSchema returns the schema for the OpenTelemetry export integration data source.
func OtelExportIntegrationSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "organization_id", otelExportIntegrationBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", otelExportIntegrationBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "id", otelExportIntegrationBuilder, requiredUUIDString())
	addOtelExportIntegrationAttrs(attrs)

	return schema.Schema{
		MarkdownDescription: "The OpenTelemetry export integration data source reads one integration in a project: where its metrics or logs are sent and which clusters they are collected from. The credential's secret is never returned, only its header name and last four characters.",
		Attributes:          attrs,
	}
}

// OtelExportIntegrationsSchema returns the schema for the OpenTelemetry export integrations data source.
func OtelExportIntegrationsSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "organization_id", otelExportIntegrationBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "project_id", otelExportIntegrationBuilder, requiredUUIDString())
	capellaschema.AddAttr(attrs, "signal", otelExportIntegrationBuilder, &schema.StringAttribute{
		Optional:   true,
		Validators: []validator.String{stringvalidator.OneOf("metrics", "logs")},
	})

	dataAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(dataAttrs, "id", otelExportIntegrationBuilder, computedString())
	addOtelExportIntegrationAttrs(dataAttrs)
	capellaschema.AddAttr(attrs, "data", otelExportIntegrationBuilder, &schema.ListNestedAttribute{
		Computed:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: dataAttrs},
	}, "GetOtelExportIntegrationsResponse")

	return schema.Schema{
		MarkdownDescription: "The OpenTelemetry export integrations data source lists the integrations in a project, optionally only those carrying metrics or only those carrying logs. A listed integration does not include its credential.",
		Attributes:          attrs,
	}
}

// addOtelExportIntegrationAttrs adds the computed attributes both data sources return for an integration.
func addOtelExportIntegrationAttrs(attrs map[string]schema.Attribute) {
	capellaschema.AddAttr(attrs, "name", otelExportIntegrationBuilder, computedString())
	capellaschema.AddAttr(attrs, "kind", otelExportIntegrationBuilder, computedString())
	capellaschema.AddAttr(attrs, "signal", otelExportIntegrationBuilder, computedString())
	capellaschema.AddAttr(attrs, "destination", otelExportIntegrationBuilder, computedOtelExportDestination())
	capellaschema.AddAttr(attrs, "targets", otelExportIntegrationBuilder, computedOtelExportTargets())
	capellaschema.AddAttr(attrs, "tags", otelExportIntegrationBuilder, computedStringMap())
	capellaschema.AddAttr(attrs, "metrics", otelExportIntegrationBuilder, computedOtelExportMetrics())
	capellaschema.AddAttr(attrs, "redaction", otelExportIntegrationBuilder, computedOtelExportRedaction())
	capellaschema.AddAttr(attrs, "metrics_as_of", otelExportIntegrationBuilder, computedString())
	capellaschema.AddAttr(attrs, "enabled", otelExportIntegrationBuilder, computedBool())
	capellaschema.AddAttr(attrs, "connection_status", otelExportIntegrationBuilder, computedString())
	capellaschema.AddAttr(attrs, "connection_failure", otelExportIntegrationBuilder, computedString())
	capellaschema.AddAttr(attrs, "audit", otelExportIntegrationBuilder, computedAudit())
}

func computedOtelExportDestination() *schema.SingleNestedAttribute {
	credentialAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(credentialAttrs, "header_name", otelExportIntegrationBuilder, computedString(), "DestinationResponse")
	capellaschema.AddAttr(credentialAttrs, "secret_last4", otelExportIntegrationBuilder, computedString(), "DestinationResponse")

	destinationAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(destinationAttrs, "endpoint", otelExportIntegrationBuilder, computedString(), "DestinationResponse")
	capellaschema.AddAttr(destinationAttrs, "headers", otelExportIntegrationBuilder, computedStringMap(), "DestinationResponse")
	capellaschema.AddAttr(destinationAttrs, "credential", otelExportIntegrationBuilder, &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: credentialAttrs,
	}, "DestinationResponse")

	return &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: destinationAttrs,
	}
}

func computedOtelExportTargets() *schema.ListNestedAttribute {
	targetAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(targetAttrs, "cluster_id", otelExportIntegrationBuilder, computedString(), "ExportTarget")
	capellaschema.AddAttr(targetAttrs, "services", otelExportIntegrationBuilder, computedStringList(), "ExportTarget")
	capellaschema.AddAttr(targetAttrs, "log_sources", otelExportIntegrationBuilder, computedStringList(), "ExportTarget")

	return &schema.ListNestedAttribute{
		Computed:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: targetAttrs},
	}
}

func computedOtelExportMetrics() *schema.ListNestedAttribute {
	metricAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(metricAttrs, "service", otelExportIntegrationBuilder, computedString(), "MetricSelection")
	capellaschema.AddAttr(metricAttrs, "all", otelExportIntegrationBuilder, computedBool(), "MetricSelection")
	capellaschema.AddAttr(metricAttrs, "metric_names", otelExportIntegrationBuilder, computedStringList(), "MetricSelection")

	return &schema.ListNestedAttribute{
		Computed:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: metricAttrs},
	}
}

func computedOtelExportRedaction() *schema.SingleNestedAttribute {
	policyAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(policyAttrs, "redact_query_text", otelExportIntegrationBuilder, computedBool(), "RedactionPolicy")
	capellaschema.AddAttr(policyAttrs, "redact_document_keys", otelExportIntegrationBuilder, computedBool(), "RedactionPolicy")
	capellaschema.AddAttr(policyAttrs, "redact_user_names", otelExportIntegrationBuilder, computedBool(), "RedactionPolicy")

	redactionAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(redactionAttrs, "policy", otelExportIntegrationBuilder, &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: policyAttrs,
	}, "Redaction")

	return &schema.SingleNestedAttribute{
		Computed:   true,
		Attributes: redactionAttrs,
	}
}

func computedStringMap() *schema.MapAttribute {
	return &schema.MapAttribute{
		Computed:    true,
		ElementType: types.StringType,
	}
}
