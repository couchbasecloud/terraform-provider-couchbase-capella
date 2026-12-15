package schema

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	otelexportapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/otelexport"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
)

// OtelLogsExport is the Terraform resource model for an OpenTelemetry logs export integration.
type OtelLogsExport struct {
	OrganizationId    types.String            `tfsdk:"organization_id"`
	ProjectId         types.String            `tfsdk:"project_id"`
	Id                types.String            `tfsdk:"id"`
	Name              types.String            `tfsdk:"name"`
	Kind              types.String            `tfsdk:"kind"`
	Destination       *OtelExportDestination  `tfsdk:"destination"`
	Targets           []OtelLogsExportTarget  `tfsdk:"targets"`
	Redaction         *OtelExportRedaction    `tfsdk:"redaction"`
	Tags              map[string]types.String `tfsdk:"tags"`
	Enabled           types.Bool              `tfsdk:"enabled"`
	ConnectionStatus  types.String            `tfsdk:"connection_status"`
	ConnectionFailure types.String            `tfsdk:"connection_failure"`
	Audit             types.Object            `tfsdk:"audit"`
}

// OtelLogsExportTarget is one cluster a logs integration collects from.
type OtelLogsExportTarget struct {
	ClusterId  types.String   `tfsdk:"cluster_id"`
	LogSources []types.String `tfsdk:"log_sources"`
}

// OtelExportRedaction is what a logs integration strips from record content before export.
type OtelExportRedaction struct {
	Policy *OtelExportRedactionPolicy `tfsdk:"policy"`
}

// OtelExportRedactionPolicy is the set of redactions applied to every log source.
type OtelExportRedactionPolicy struct {
	RedactQueryText    types.Bool `tfsdk:"redact_query_text"`
	RedactDocumentKeys types.Bool `tfsdk:"redact_document_keys"`
	RedactUserNames    types.Bool `tfsdk:"redact_user_names"`
}

// Validate checks the IDs in state, including an import string.
func (o *OtelLogsExport) Validate() (map[Attr]string, error) {
	state := map[Attr]basetypes.StringValue{
		OrganizationId: o.OrganizationId,
		ProjectId:      o.ProjectId,
		Id:             o.Id,
	}

	IDs, err := validateSchemaState(state)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrValidatingResource, err)
	}

	return IDs, nil
}

// NewOtelExportRedaction converts a redaction policy from the API. It returns nil when the
// integration has none, which only a metrics integration does.
func NewOtelExportRedaction(r *otelexportapi.Redaction) *OtelExportRedaction {
	if r == nil {
		return nil
	}

	return &OtelExportRedaction{Policy: &OtelExportRedactionPolicy{
		RedactQueryText:    types.BoolValue(r.Policy.RedactQueryText),
		RedactDocumentKeys: types.BoolValue(r.Policy.RedactDocumentKeys),
		RedactUserNames:    types.BoolValue(r.Policy.RedactUserNames),
	}}
}

// NewOtelLogsExport converts an integration from the API into the resource model. secret is the
// configured secret, which the API does not return.
func NewOtelLogsExport(
	ctx context.Context,
	integration otelexportapi.GetOtelExportIntegrationResponse,
	organizationId, projectId string,
	secret types.String,
) (*OtelLogsExport, error) {
	audit, diags := types.ObjectValueFrom(ctx, CouchbaseAuditData{}.AttributeTypes(), NewCouchbaseAuditDataRFC3339(integration.Audit))
	if diags.HasError() {
		return nil, fmt.Errorf("%w: %v", errors.ErrUnableToConvertAuditData, diags.Errors())
	}

	credential := &OtelExportCredential{
		HeaderName:  types.StringNull(),
		Secret:      secret,
		SecretLast4: types.StringNull(),
	}
	if c := integration.Destination.Credential; c != nil {
		credential.HeaderName = types.StringValue(c.HeaderName)
		credential.SecretLast4 = types.StringValue(c.SecretLast4)
	}

	targets := make([]OtelLogsExportTarget, 0, len(integration.Targets))
	for _, t := range integration.Targets {
		targets = append(targets, OtelLogsExportTarget{
			ClusterId:  types.StringValue(t.ClusterId),
			LogSources: stringValues(t.LogSources),
		})
	}

	return &OtelLogsExport{
		OrganizationId: types.StringValue(organizationId),
		ProjectId:      types.StringValue(projectId),
		Id:             types.StringValue(integration.Id),
		Name:           types.StringValue(integration.Name),
		Kind:           types.StringValue(integration.Kind),
		Destination: &OtelExportDestination{
			Endpoint:   types.StringValue(integration.Destination.Endpoint),
			Headers:    stringMapValues(integration.Destination.Headers),
			Credential: credential,
		},
		Targets:           targets,
		Redaction:         NewOtelExportRedaction(integration.Redaction),
		Tags:              stringMapValues(integration.Tags),
		Enabled:           types.BoolValue(integration.Enabled),
		ConnectionStatus:  types.StringValue(integration.ConnectionStatus),
		ConnectionFailure: types.StringPointerValue(integration.ConnectionFailure),
		Audit:             audit,
	}, nil
}
