package resources

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var otelLogsExportBuilder = capellaschema.NewSchemaBuilder("otelLogsExport", "CreateOtelExportLogsRequest")

// otelLogSources are the log sources a logs export can collect from a cluster.
var otelLogSources = []string{"data", "query", "index", "search", "analytics", "eventing", "xdcr", "http", "audit"}

// OtelLogsExportSchema returns the schema for the OpenTelemetry logs export resource.
func OtelLogsExportSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "organization_id", otelLogsExportBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", otelLogsExportBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "id", otelLogsExportBuilder, stringAttribute([]string{computed, useStateForUnknown}), "GetOtelExportIntegrationResponse")

	capellaschema.AddAttr(attrs, "name", otelLogsExportBuilder, stringAttribute([]string{required}, stringvalidator.LengthAtLeast(1)))
	capellaschema.AddAttr(attrs, "kind", otelLogsExportBuilder, stringAttribute([]string{required, requiresReplace},
		stringvalidator.OneOf("datadog", "dynatrace", "customEndpoint")))
	capellaschema.AddAttr(attrs, "destination", otelLogsExportBuilder, otelExportDestinationAttribute(otelLogsExportBuilder))
	capellaschema.AddAttr(attrs, "targets", otelLogsExportBuilder, otelLogsExportTargetsAttribute())
	capellaschema.AddAttr(attrs, "redaction", otelLogsExportBuilder, otelLogsExportRedactionAttribute())
	capellaschema.AddAttr(attrs, "tags", otelLogsExportBuilder, &schema.MapAttribute{
		Optional:    true,
		ElementType: types.StringType,
		Validators:  []validator.Map{mapvalidator.SizeBetween(1, 5)},
	})
	capellaschema.AddAttr(attrs, "enabled", otelLogsExportBuilder, boolDefaultAttribute(true, optional, computed), "UpdateOtelExportRequest")

	capellaschema.AddAttr(attrs, "connection_status", otelLogsExportBuilder, stringAttribute([]string{computed}), "GetOtelExportIntegrationResponse")
	capellaschema.AddAttr(attrs, "connection_failure", otelLogsExportBuilder, stringAttribute([]string{computed}), "GetOtelExportIntegrationResponse")
	capellaschema.AddAttr(attrs, "audit", otelLogsExportBuilder, computedAuditAttribute(), "GetOtelExportIntegrationResponse")

	return schema.Schema{
		MarkdownDescription: "The OpenTelemetry logs export resource sends logs from clusters in a project to an OpenTelemetry (OTLP) endpoint, such as Datadog, Dynatrace or your own collector. Every logs export needs a redaction policy, which sets what is hashed out of log records before they leave the cluster. Capella checks the destination accepts the credential before it saves a create or an update. The credential's secret is never returned by the API, so it is kept from your configuration.",
		Attributes:          attrs,
	}
}

func otelLogsExportTargetsAttribute() *schema.ListNestedAttribute {
	targetAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(targetAttrs, "cluster_id", otelLogsExportBuilder, stringAttribute([]string{required}, stringvalidator.RegexMatches(uuidRegex, "must be a valid UUID")), "ExportTarget")
	capellaschema.AddAttr(targetAttrs, "log_sources", otelLogsExportBuilder, &schema.SetAttribute{
		Required:    true,
		ElementType: types.StringType,
		Validators: []validator.Set{
			setvalidator.SizeAtLeast(1),
			setvalidator.ValueStringsAre(stringvalidator.OneOf(otelLogSources...)),
		},
	}, "ExportTarget")

	return &schema.ListNestedAttribute{
		Required:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: targetAttrs},
		Validators:   []validator.List{listvalidator.SizeAtLeast(1)},
	}
}

// otelLogsExportRedactionAttribute requires every flag. The API stores an omitted flag as false,
// so a flag left out of the configuration would silently turn that redaction off.
func otelLogsExportRedactionAttribute() *schema.SingleNestedAttribute {
	policyAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(policyAttrs, "redact_query_text", otelLogsExportBuilder, &schema.BoolAttribute{Required: true}, "RedactionPolicy")
	capellaschema.AddAttr(policyAttrs, "redact_document_keys", otelLogsExportBuilder, &schema.BoolAttribute{Required: true}, "RedactionPolicy")
	capellaschema.AddAttr(policyAttrs, "redact_user_names", otelLogsExportBuilder, &schema.BoolAttribute{Required: true}, "RedactionPolicy")

	redactionAttrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(redactionAttrs, "policy", otelLogsExportBuilder, &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: policyAttrs,
	}, "Redaction")

	return &schema.SingleNestedAttribute{
		Required:   true,
		Attributes: redactionAttrs,
	}
}
