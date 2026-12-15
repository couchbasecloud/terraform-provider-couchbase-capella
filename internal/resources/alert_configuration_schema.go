package resources

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	alertsapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/alerts"
	capellaschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	alertConfigurationResourceBuilder = capellaschema.NewSchemaBuilder("alertConfiguration", "UpdateAlertConfigurationRequest")
	alertConfigurationSettingBuilder  = capellaschema.NewSchemaBuilder("alertConfigurationSetting", "AlertConfigurationEntry")
	alertMuteSettingBuilder           = capellaschema.NewSchemaBuilder("alertMuteSetting", "AlertMuteAction")
)

// The OpenAPI loader does not read a description written next to a $ref inside allOf, which is how
// the spec documents configs, and the spec names the mutes "alerts" in requests. These carry a
// fallback in the loader's bullet format; AddAttr prefers the spec as soon as it can read one.
const (
	alertConfigsDescription     = "\n - The alert configs to set at this level, keyed by alert identifier, for example `cpu_usage_high`. Terraform manages only the alerts listed here, and only the fields set on each."
	alertMutedAlertsDescription = "\n - The mute overrides at this level, keyed by alert identifier. When this attribute is set, Terraform manages every mute at this level, including ones added in the Capella UI. Leave it out to leave all mutes alone."
)

// alertConfigurationOwnershipDescription is shared by the resource descriptions of all levels.
const alertConfigurationOwnershipDescription = `

Manage each level with only one resource, so that two resources do not overwrite each other's changes.

Each attribute follows its own rule about what Terraform owns:

- ` + "`configs`" + `: only the alerts listed, and only the fields set on each. Alerts configured outside Terraform, for example in the Capella UI, are left alone.
- ` + "`muted_alerts`" + `: every mute at this level, once the attribute is set. A mute added outside Terraform shows up in the next plan, and ` + "`terraform apply`" + ` clears it. Leave the attribute out to leave all mutes alone.
- ` + "`recipients`" + `: the whole list, if set. Removing the attribute leaves the list as it is.

Capella cannot remove a threshold or frequency override once it is set. Removing an alert from ` + "`configs`" + `, or a field from an alert, leaves the value Terraform last set in place and stops Terraform from managing it; ` + "`terraform apply`" + ` warns when this happens. To change a value, set the value you want instead.

On destroy, Terraform clears the mutes and recipients it manages, so the level goes back to inheriting them. Thresholds and frequencies stay with the values Terraform last set, and ` + "`terraform destroy`" + ` warns which ones.

Mute keys must be the alert identifier used in ` + "`configs`" + `, such as ` + "`cpu_usage_high`" + `, not a severity-specific name such as ` + "`CPUUsageHighWarning`" + `; ` + "`terraform plan`" + ` rejects any other name. A mute whose ` + "`muted_until`" + ` has passed stays at this level and in state until it is changed or removed; set a later ` + "`muted_until`" + ` before changing anything else on it.`

// OrganizationAlertConfigurationSchema returns the schema for the organization alert configuration resource.
func OrganizationAlertConfigurationSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "organization_id", alertConfigurationResourceBuilder, requiredUUIDStringAttribute())
	addAlertConfigurationSettingsAttrs(attrs)

	return schema.Schema{
		MarkdownDescription: "Manages the alert configuration that an organization sets for itself: threshold and frequency overrides, email recipients and mutes. Its projects and clusters inherit it unless they override it. What the organization inherits from the Capella defaults is shown by the `couchbase-capella_organization_alert_configuration` data source." +
			alertConfigurationOwnershipDescription,
		Attributes: attrs,
	}
}

// ProjectAlertConfigurationSchema returns the schema for the project alert configuration resource.
func ProjectAlertConfigurationSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "organization_id", alertConfigurationResourceBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", alertConfigurationResourceBuilder, requiredUUIDStringAttribute())
	addAlertConfigurationSettingsAttrs(attrs)

	return schema.Schema{
		MarkdownDescription: "Manages the alert configuration that a project sets for itself: threshold and frequency overrides, email recipients and mutes. Its clusters inherit it unless they override it. What the project inherits from its organization and the Capella defaults is shown by the `couchbase-capella_project_alert_configuration` data source." +
			alertConfigurationOwnershipDescription,
		Attributes: attrs,
	}
}

// ClusterAlertConfigurationSchema returns the schema for the cluster alert configuration resource.
func ClusterAlertConfigurationSchema() schema.Schema {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "organization_id", alertConfigurationResourceBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "project_id", alertConfigurationResourceBuilder, requiredUUIDStringAttribute())
	capellaschema.AddAttr(attrs, "cluster_id", alertConfigurationResourceBuilder, requiredUUIDStringAttribute())
	addAlertConfigurationSettingsAttrs(attrs)

	return schema.Schema{
		MarkdownDescription: "Manages the alert configuration that a cluster sets for itself: threshold and frequency overrides, email recipients and mutes. What the cluster inherits from its project, its organization and the Capella defaults is shown by the `couchbase-capella_cluster_alert_configuration` data source." +
			alertConfigurationOwnershipDescription,
		Attributes: attrs,
	}
}

// addAlertConfigurationSettingsAttrs adds the attributes shared by the alert configuration resources of every level.
func addAlertConfigurationSettingsAttrs(attrs map[string]schema.Attribute) {
	configs := &schema.MapNestedAttribute{
		Optional: true,
		NestedObject: schema.NestedAttributeObject{
			Attributes: alertConfigurationSettingAttrs(),
			Validators: []validator.Object{alertConfigurationSettingNotEmpty{}},
		},
	}
	configs.MarkdownDescription = alertConfigsDescription
	capellaschema.AddAttr(attrs, "configs", alertConfigurationResourceBuilder, configs)

	recipients := stringSetAttribute(optional)
	recipients.Validators = append(recipients.Validators, recipientsUniqueIgnoringCase{})
	capellaschema.AddAttr(attrs, "recipients", alertConfigurationResourceBuilder, recipients)

	mutedAlerts := &schema.MapNestedAttribute{
		Optional:     true,
		NestedObject: schema.NestedAttributeObject{Attributes: alertMuteSettingAttrs()},
		Validators:   []validator.Map{mapvalidator.KeysAre(configurableAlertIdentifier{})},
	}
	mutedAlerts.MarkdownDescription = alertMutedAlertsDescription
	capellaschema.AddAttr(attrs, "muted_alerts", alertConfigurationResourceBuilder, mutedAlerts)
}

func alertConfigurationSettingAttrs() map[string]schema.Attribute {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "frequency_hours", alertConfigurationSettingBuilder, int64Attribute(optional))
	for _, name := range []string{"threshold", "warning_threshold", "critical_threshold"} {
		threshold := int64Attribute(optional)
		threshold.Validators = append(threshold.Validators, int64validator.NoneOf(0))
		capellaschema.AddAttr(attrs, name, alertConfigurationSettingBuilder, threshold)
	}
	return attrs
}

func alertMuteSettingAttrs() map[string]schema.Attribute {
	attrs := make(map[string]schema.Attribute)
	capellaschema.AddAttr(attrs, "action", alertMuteSettingBuilder, stringAttribute(
		[]string{required},
		stringvalidator.OneOf(alertsapi.AlertMuteActionMute, alertsapi.AlertMuteActionUnmute),
	), "AlertMuteState")
	capellaschema.AddAttr(attrs, "muted_from", alertMuteSettingBuilder, rfc3339Attribute(optional))
	capellaschema.AddAttr(attrs, "muted_until", alertMuteSettingBuilder, rfc3339Attribute(optional))
	return attrs
}

// alertConfigurationSettingNotEmpty rejects an alert in configs that sets no field.
type alertConfigurationSettingNotEmpty struct{}

func (v alertConfigurationSettingNotEmpty) Description(_ context.Context) string {
	return "at least one of frequency_hours, threshold, warning_threshold or critical_threshold must be set"
}

func (v alertConfigurationSettingNotEmpty) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v alertConfigurationSettingNotEmpty) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for _, value := range req.ConfigValue.Attributes() {
		if !value.IsNull() {
			return
		}
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Empty Alert Configuration", "The alert sets no field, so there is nothing to configure: "+v.Description(ctx)+".")
}

// configurableAlertIdentifiers are the alerts a customer can mute. Capella stores a mute sent
// under any other name it recognises under one of these, so state would not match the config
// and the apply would fail with an inconsistent result (AV-156021). A new Capella alert needs
// adding here before it can be muted.
var configurableAlertIdentifiers = []string{
	"cpu_usage_high",
	"disk_usage_high",
	"disk_iops_usage",
	"cb_high_disk_throughput_usage",
	"cb_high_disk_write_queue",
	"indexer_low_resident_percentage",
	"NumDivergingReplicaIndexes",
	"CBHardOutOfMemoryErrors",
	"DataEncryptionDEKGenerationFailures",
	"DataEncryptionKeyRotationFailures",
	"syncgateway_cpu_usage_high",
	"syncgateway_mem_usage",
	"SGWAccessErrorWarning",
	"SGWDataSyncErrorWarning",
	"SGWImportErrorWarning",
}

// alertAliases are names that Capella has been seen to store a mute under a different
// identifier, so the error can name the one to use.
var alertAliases = map[string]string{
	"CPUUsageHighWarning": "cpu_usage_high",
	"CBHighDiskUsage":     "disk_usage_high",
}

// configurableAlertIdentifier rejects a muted_alerts key that is not a configurable alert identifier.
type configurableAlertIdentifier struct{}

func (v configurableAlertIdentifier) Description(_ context.Context) string {
	return "must be a configurable alert identifier: " + strings.Join(configurableAlertIdentifiers, ", ")
}

func (v configurableAlertIdentifier) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v configurableAlertIdentifier) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	name := req.ConfigValue.ValueString()
	if slices.Contains(configurableAlertIdentifiers, name) {
		return
	}

	detail := fmt.Sprintf("%q is not a configurable alert identifier. ", name)
	if identifier, ok := alertAliases[name]; ok {
		detail += fmt.Sprintf("Capella stores a mute of %s under %s, so use %s.", name, identifier, identifier)
	} else {
		detail += "Use one of: " + strings.Join(configurableAlertIdentifiers, ", ") + "."
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid Alert Identifier", detail)
}

// recipientsUniqueIgnoringCase rejects addresses that differ only by case. Capella lowercases and
// deduplicates recipients, so it would store one address where the plan has two, and the apply
// would fail with an inconsistent result.
type recipientsUniqueIgnoringCase struct{}

func (v recipientsUniqueIgnoringCase) Description(_ context.Context) string {
	return "each address must be unique, ignoring case"
}

func (v recipientsUniqueIgnoringCase) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v recipientsUniqueIgnoringCase) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	seen := make(map[string]string)
	for _, element := range req.ConfigValue.Elements() {
		address, ok := element.(types.String)
		if !ok || address.IsNull() || address.IsUnknown() {
			continue
		}
		key := strings.ToLower(address.ValueString())
		if first, ok := seen[key]; ok {
			resp.Diagnostics.AddAttributeError(req.Path, "Duplicate Recipient",
				fmt.Sprintf("%q and %q are the same address. Capella stores addresses in lowercase, so list each address once.", first, address.ValueString()))
			return
		}
		seen[key] = address.ValueString()
	}
}
