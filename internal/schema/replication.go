package schema

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	replicationapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/replication"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
)

// ReplicationTargetTypeCapella and ReplicationTargetTypeExternal are the values of target.type.
const (
	ReplicationTargetTypeCapella  = "capella"
	ReplicationTargetTypeExternal = "external"
)

// ReplicationDirectionOneWay and ReplicationDirectionTwoWay are the values of direction.
const (
	ReplicationDirectionOneWay = "oneWay"
	ReplicationDirectionTwoWay = "twoWay"
)

// ReplicationPriorityLow, ReplicationPriorityMedium and ReplicationPriorityHigh are the values of priority.
const (
	ReplicationPriorityLow    = "low"
	ReplicationPriorityMedium = "medium"
	ReplicationPriorityHigh   = "high"
)

// ReplicationMobileSyncModeOff and ReplicationMobileSyncModeActive are the values of mobile_sync_mode.
const (
	ReplicationMobileSyncModeOff    = "off"
	ReplicationMobileSyncModeActive = "active"
)

// ReplicationNetworkUsageLimitMax is the largest network_usage_limit, in MiB per second, that
// Couchbase Server accepts.
const ReplicationNetworkUsageLimitMax = 1000000

// The ranges of dcp_flow_control_throttle and component_events_chan_length that Couchbase Server accepts.
const (
	ReplicationDCPFlowControlThrottleMin    = 5
	ReplicationDCPFlowControlThrottleMax    = 100
	ReplicationComponentEventsChanLengthMin = 1000
	ReplicationComponentEventsChanLengthMax = 10000
)

// ReplicationResourceDescription describes the replication resource.
const ReplicationResourceDescription = "This resource allows you to manage an XDCR replication from a bucket in an " +
	"operational cluster to a bucket in another cluster.\n\n" +
	"**Some changes replace the replication.** A change to `source_bucket`, `target` (including `target.type`) " +
	"or `direction` cannot be applied in place, so Terraform deletes the replication and creates a new one.\n\n" +
	"**Turning off a cluster removes its replications.** When the source or target cluster is turned off, Capella " +
	"deletes the replication on both clusters. The next `terraform plan` then shows the replication as a new " +
	"resource to create.\n\n" +
	"**Two-way replications and App Services.** To create an App Service on either cluster of a `twoWay` " +
	"replication, `mobile_sync_mode` must be `active`. Otherwise, Capella does not allow the App Service to be created.\n\n" +
	"**Pausing on conflicts.** `conflict_logging.pause_threshold` and `conflict_logging.monitor_duration_in_seconds` " +
	"pause the replication when conflicts arrive too fast. Set them together. A value that is not set keeps its " +
	"current value. Set both to 0 to stop pausing. Removing `conflict_logging` also resets both to 0. A paused " +
	"replication shows `status = \"paused\"` and stays paused until it is resumed, for example with " +
	"`couchbase-capella_replication_activation_status`."

// Descriptions for attributes that the published OpenAPI spec does not describe, describes for a
// different object, or describes for API callers rather than Terraform users.
const (
	ReplicationTargetBucketDescription = "\n - The target bucket identifier. For Capella buckets, use bucket ID. " +
		"For external clusters, use bucket name."

	ReplicationSourceScopeDescription      = "\n - The name of the scope in the source bucket."
	ReplicationTargetScopeDescription      = "\n - The name of the scope in the target bucket."
	ReplicationCollectionsDescription      = "\n - The collections to replicate from the source scope. When omitted, all collections in the scope are replicated."
	ReplicationSourceCollectionDescription = "\n - The name of the collection in the source scope."
	ReplicationTargetCollectionDescription = "\n - The name of the collection in the target scope."

	ReplicationDocumentExcludeOptionsDescription = "\n - The kinds of document change that are not replicated."
	ReplicationExpressionsDescription            = "\n - The filter expression. Only documents that match it are replicated."

	ReplicationExcludeDeletionDescription = "\n - When true, deletions are filtered out. If `expressions.apply_to_deletions` is also true, " +
		"deletions whose document key matches `expressions.reg_ex` are still replicated.\n - **Default**: `false`"
	ReplicationExcludeExpirationDescription = "\n - When true, expirations are filtered out. If `expressions.apply_to_expirations` is also true, " +
		"expirations whose document key matches `expressions.reg_ex` are still replicated.\n - **Default**: `false`"

	ReplicationApplyToDeletionsDescription = "\n - When true, `reg_ex` also applies to deletions, so a deletion is replicated only when " +
		"its document key matches `reg_ex`. Changing only this attribute does not restart the replication. It applies to new deletions only. " +
		"It needs `document_exclude_options.deletion` set to true" + replicationApplyToRequirements
	ReplicationApplyToExpirationsDescription = "\n - When true, `reg_ex` also applies to expirations, so an expiration is replicated only when " +
		"its document key matches `reg_ex`. Changing only this attribute does not restart the replication. It applies to new expirations only. " +
		"It needs `document_exclude_options.expiration` set to true" + replicationApplyToRequirements
	replicationApplyToRequirements = " and a `reg_ex` that uses only the document key: `META().id` comparisons (=, <, <=, >, >=), " +
		"`REGEXP_CONTAINS(META().id, \"pattern\")`, their NOT forms, and AND and OR, without parentheses. It needs Couchbase Server " +
		"7.6.10 or a later 7.6 release, or 8.0.1 or later, on the source cluster, and on the target cluster of a `twoWay` " +
		"replication. On an older cluster, true fails with a 412 error at apply. It defaults to false."

	ReplicationSourceDetailsDescription = "\n - Details of the source of the replication, as returned by the API."
	ReplicationTargetDetailsDescription = "\n - Details of the target of the replication, as returned by the API."

	ReplicationDCPFlowControlThrottleDescription = "\n - The percentage of the DCP connection buffer, and of the channel that buffers incoming items " +
		"from the data service, that the replication uses. It must be between 5 and 100. Lower values use less memory, at the " +
		"cost of throughput. When it is not set, Terraform leaves the current value as it is. " +
		"It needs Couchbase Server 8.5 or later on the source cluster, and on the target cluster of a `twoWay` replication; " +
		"on older clusters the apply fails with a 412 error."
	ReplicationComponentEventsChanLengthDescription = "\n - The length of the channels that event listeners use to buffer internal " +
		"events. It must be between 1000 and 10000. Lower values use less memory, at the cost of throughput. When it is not set, " +
		"Terraform leaves the current value as it is. It needs Couchbase Server 8.5 or later on the source cluster, and on the " +
		"target cluster of a `twoWay` replication; on older clusters the apply fails with a 412 error."
	ReplicationMobileSyncModeDescription = "\n - Set to `active` so that App Services can run on both the source and the target. " +
		"`active` needs cross cluster versioning on both buckets. A create with `active` turns on cross cluster versioning, " +
		"which cannot be turned off. An update does not."
	ReplicationForwardLocalOnlyDescription = "\n - Set to true so that the replication sends only the changes made on the source bucket, " +
		"not the changes that reached it by replication from another bucket. **Warning:** use it only in a full-mesh, " +
		"active-active topology where every replication in the mesh has the same filter settings. In any other topology, " +
		"or with different filters, it can cause data loss, because some changes do not reach every bucket. Turning it " +
		"off again does not send the changes it skipped. " +
		"It needs Couchbase Server 8.0.3 or later on the source cluster, and on the target cluster of a `twoWay` " +
		"replication, and cross cluster versioning on both the source and the target bucket, which Capella does not turn " +
		"on for it. On an older cluster, turning it on fails with a 412 error at apply. It cannot be used " +
		"with `mobile_sync_mode = \"active\"`. On a `twoWay` replication it applies to both directions. It defaults to " +
		"false, so removing it from the configuration turns it off."
	ReplicationConflictLoggingDescription = "\n - Conflict logging. It needs Couchbase Server 8.0 or later and cross cluster versioning " +
		"on both buckets. Removing it clears the configuration."
	ReplicationConflictLoggingDisabledDescription   = "\n - Set to true to keep the configuration without logging conflicts."
	ReplicationConflictLoggingBucketDescription     = "\n - The ID of the log bucket. It can be empty only when `disabled` is true."
	ReplicationConflictLoggingCollectionDescription = "\n - The default log collection, as `scope.collection`. It can be empty only when `disabled` is true."
	ReplicationLoggingRulesDescription              = "\n - Log targets for a source scope or `scope.collection`. A rule with `bucket` and `collection` " +
		"logs there, `{}` logs to the default, and `null` does not log."
	ReplicationPauseThresholdDescription = "\n - The number of conflicts that one source cluster node can see within " +
		"`monitor_duration_in_seconds` before the replication is paused. 0 turns the check off. The maximum is 2147483647. It takes effect only while conflict " +
		"logging is enabled. A paused replication stays paused until it is resumed, for example with " +
		"`couchbase-capella_replication_activation_status`. If the applications causing the conflicts keep writing while it " +
		"is paused, the documents diverge. Set it with `monitor_duration_in_seconds`. A value above 0 needs " +
		"Couchbase Server 8.0.3 or later on the source cluster, and on the target cluster of a `twoWay` replication."
	ReplicationMonitorDurationDescription = "\n - The window, in seconds, over which conflicts are counted against `pause_threshold`. " +
		"0 turns the check off. The maximum is 2592000. It takes effect only while conflict logging is enabled. Set it with `pause_threshold`."
	ReplicationLoggingRuleBucketDescription     = "\n - The ID of the log bucket for this rule. Set it with `collection`."
	ReplicationLoggingRuleCollectionDescription = "\n - The log collection for this rule, as `scope.collection`. Set it with `bucket`."

	ReplicationDetailsIdDescription                     = "\n - The ID."
	ReplicationDetailsNameDescription                   = "\n - The name."
	ReplicationDetailsConflictResolutionTypeDescription = "\n - The conflict resolution type of the bucket."
)

// Replication maps the schema for the XDCR replication resource.
type Replication struct {
	Id             types.String `tfsdk:"id"`
	OrganizationId types.String `tfsdk:"organization_id"`
	ProjectId      types.String `tfsdk:"project_id"`
	ClusterId      types.String `tfsdk:"cluster_id"`

	// SourceBucket is the source bucket ID.
	SourceBucket types.String       `tfsdk:"source_bucket"`
	Target       *ReplicationTarget `tfsdk:"target"`

	Direction         types.String `tfsdk:"direction"`
	Priority          types.String `tfsdk:"priority"`
	NetworkUsageLimit types.Int64  `tfsdk:"network_usage_limit"`

	// Mappings is a set of ReplicationScopeMapping. GET returns mappings in a random order.
	Mappings types.Set          `tfsdk:"mappings"`
	Filter   *ReplicationFilter `tfsdk:"filter"`

	MobileSyncMode   types.String                `tfsdk:"mobile_sync_mode"`
	ForwardLocalOnly types.Bool                  `tfsdk:"forward_local_only"`
	ConflictLogging  *ReplicationConflictLogging `tfsdk:"conflict_logging"`

	// DcpFlowControlThrottle and ComponentEventsChanLength are null when the source cluster is older
	// than Couchbase Server 8.5, since the API does not return them.
	DcpFlowControlThrottle    types.Int64 `tfsdk:"dcp_flow_control_throttle"`
	ComponentEventsChanLength types.Int64 `tfsdk:"component_events_chan_length"`

	// ReverseReplicationId is only returned by the create job, so it is kept from prior state.
	ReverseReplicationId types.String `tfsdk:"reverse_replication_id"`

	Status        types.String `tfsdk:"status"`
	ChangesLeft   types.Int64  `tfsdk:"changes_left"`
	Error         types.String `tfsdk:"error"`
	SourceDetails types.Object `tfsdk:"source_details"`
	TargetDetails types.Object `tfsdk:"target_details"`
	Audit         types.Object `tfsdk:"audit"`
}

// ReplicationTarget is the configured target of a replication.
type ReplicationTarget struct {
	Cluster types.String `tfsdk:"cluster"`
	Bucket  types.String `tfsdk:"bucket"`
	Type    types.String `tfsdk:"type"`
}

// ReplicationScopeMapping is one element of Replication.Mappings.
type ReplicationScopeMapping struct {
	SourceScope types.String `tfsdk:"source_scope"`
	TargetScope types.String `tfsdk:"target_scope"`

	// Collections is a set of ReplicationCollectionMapping.
	Collections types.Set `tfsdk:"collections"`
}

func (m ReplicationScopeMapping) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"source_scope": types.StringType,
		"target_scope": types.StringType,
		"collections":  types.SetType{ElemType: types.ObjectType{AttrTypes: ReplicationCollectionMapping{}.AttributeTypes()}},
	}
}

// ReplicationCollectionMapping is one element of ReplicationScopeMapping.Collections.
type ReplicationCollectionMapping struct {
	SourceCollection types.String `tfsdk:"source_collection"`
	TargetCollection types.String `tfsdk:"target_collection"`
}

func (c ReplicationCollectionMapping) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"source_collection": types.StringType,
		"target_collection": types.StringType,
	}
}

// ReplicationFilter is the configured document filter of a replication.
type ReplicationFilter struct {
	DocumentExcludeOptions *ReplicationDocumentExcludeOptions `tfsdk:"document_exclude_options"`
	Expressions            *ReplicationFilterExpressions      `tfsdk:"expressions"`
}

// ReplicationDocumentExcludeOptions is the configured filter.document_exclude_options.
type ReplicationDocumentExcludeOptions struct {
	Deletion   types.Bool `tfsdk:"deletion"`
	Expiration types.Bool `tfsdk:"expiration"`
	TTL        types.Bool `tfsdk:"ttl"`
	Binary     types.Bool `tfsdk:"binary"`
}

// ReplicationFilterExpressions is the configured filter.expressions.
type ReplicationFilterExpressions struct {
	RegEx              types.String `tfsdk:"reg_ex"`
	SkipRestream       types.Bool   `tfsdk:"skip_restream"`
	ApplyToDeletions   types.Bool   `tfsdk:"apply_to_deletions"`
	ApplyToExpirations types.Bool   `tfsdk:"apply_to_expirations"`
}

// ReplicationConflictLogging is the configured conflict logging of a replication.
type ReplicationConflictLogging struct {
	Disabled   types.Bool   `tfsdk:"disabled"`
	Bucket     types.String `tfsdk:"bucket"`
	Collection types.String `tfsdk:"collection"`

	// LoggingRules is a map of ReplicationLoggingRule. A null element means "do not log", and an
	// element with both fields null means "log to the default".
	LoggingRules types.Map `tfsdk:"logging_rules"`

	// PauseThreshold and MonitorDurationInSeconds are null when the API does not return them.
	PauseThreshold           types.Int64 `tfsdk:"pause_threshold"`
	MonitorDurationInSeconds types.Int64 `tfsdk:"monitor_duration_in_seconds"`
}

// ReplicationLoggingRule is one element of ReplicationConflictLogging.LoggingRules.
type ReplicationLoggingRule struct {
	Bucket     types.String `tfsdk:"bucket"`
	Collection types.String `tfsdk:"collection"`
}

func (r ReplicationLoggingRule) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"bucket":     types.StringType,
		"collection": types.StringType,
	}
}

// ReplicationAudit is the audit data of a replication. The API returns only these two fields.
type ReplicationAudit struct {
	CreatedBy types.String `tfsdk:"created_by"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func (a ReplicationAudit) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"created_by": types.StringType,
		"created_at": types.StringType,
	}
}

func replicationReferenceAttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":   types.StringType,
		"name": types.StringType,
	}
}

func replicationBucketReferenceAttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"id":                       types.StringType,
		"name":                     types.StringType,
		"conflict_resolution_type": types.StringType,
	}
}

// ReplicationSourceDetailsAttributeTypes is the object type of Replication.SourceDetails.
func ReplicationSourceDetailsAttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"project": types.ObjectType{AttrTypes: replicationReferenceAttributeTypes()},
		"cluster": types.ObjectType{AttrTypes: replicationReferenceAttributeTypes()},
		"bucket":  types.ObjectType{AttrTypes: replicationBucketReferenceAttributeTypes()},
	}
}

// ReplicationTargetDetailsAttributeTypes is the object type of Replication.TargetDetails.
func ReplicationTargetDetailsAttributeTypes() map[string]attr.Type {
	attrTypes := ReplicationSourceDetailsAttributeTypes()
	attrTypes["type"] = types.StringType
	return attrTypes
}

// Validate is used to verify that IDs have been properly imported.
func (r Replication) Validate() (map[Attr]string, error) {
	state := map[Attr]basetypes.StringValue{
		OrganizationId: r.OrganizationId,
		ProjectId:      r.ProjectId,
		ClusterId:      r.ClusterId,
		Id:             r.Id,
	}

	IDs, err := validateSchemaState(state)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrValidatingResource, err)
	}
	return IDs, nil
}

// NewReplication builds a fresh replication state from a GET response.
//
// prior is the plan (after create or update) or the prior state (on refresh). It is nil-safe.
// Only the values the API does not return, or returns in a different shape from the config, are
// taken from prior. The prior state is never patched in place.
func NewReplication(
	ctx context.Context,
	resp *replicationapi.GetReplicationResponse,
	organizationId, projectId, clusterId string,
	prior *Replication,
) (*Replication, error) {
	if prior == nil {
		prior = &Replication{}
	}

	mappings, err := newMappingsSet(ctx, resp.Mappings)
	if err != nil {
		return nil, err
	}

	sourceDetails, err := newSourceDetails(resp.Source)
	if err != nil {
		return nil, err
	}

	targetDetails, err := newTargetDetails(resp.Target)
	if err != nil {
		return nil, err
	}

	conflictLogging, err := newReplicationConflictLogging(resp.ConflictLogging)
	if err != nil {
		return nil, err
	}

	audit, err := newReplicationAudit(ctx, resp.Audit)
	if err != nil {
		return nil, err
	}

	sourceBucket := types.StringValue(resp.Source.Bucket.Id)
	if resp.Source.Bucket.Id == "" {
		sourceBucket = prior.SourceBucket
	}

	reverseReplicationId := prior.ReverseReplicationId
	if reverseReplicationId.IsUnknown() {
		reverseReplicationId = types.StringNull()
	}

	mobileSyncMode := resp.MobileSyncMode
	if mobileSyncMode == "" {
		mobileSyncMode = ReplicationMobileSyncModeOff
	}

	replicationError := types.StringNull()
	if resp.Error != "" {
		replicationError = types.StringValue(resp.Error)
	}

	return &Replication{
		Id:                        types.StringValue(resp.Id),
		OrganizationId:            types.StringValue(organizationId),
		ProjectId:                 types.StringValue(projectId),
		ClusterId:                 types.StringValue(clusterId),
		SourceBucket:              sourceBucket,
		Target:                    newReplicationTarget(resp.Target, prior.Target),
		Direction:                 types.StringValue(resp.Direction),
		Priority:                  types.StringValue(resp.Priority),
		NetworkUsageLimit:         types.Int64Value(resp.NetworkUsageLimit),
		Mappings:                  mappings,
		Filter:                    newReplicationFilter(resp.Filter, prior.Filter),
		MobileSyncMode:            types.StringValue(mobileSyncMode),
		ForwardLocalOnly:          types.BoolValue(resp.ForwardLocalOnly),
		ConflictLogging:           conflictLogging,
		DcpFlowControlThrottle:    types.Int64PointerValue(resp.DcpFlowControlThrottle),
		ComponentEventsChanLength: types.Int64PointerValue(resp.ComponentEventsChanLength),
		ReverseReplicationId:      reverseReplicationId,
		Status:                    types.StringValue(string(resp.Status)),
		ChangesLeft:               types.Int64Value(resp.ChangesLeft),
		Error:                     replicationError,
		SourceDetails:             sourceDetails,
		TargetDetails:             targetDetails,
		Audit:                     audit,
	}, nil
}

func newReplicationAudit(ctx context.Context, audit replicationapi.ReplicationAuditData) (types.Object, error) {
	auditObject, diags := types.ObjectValueFrom(ctx, ReplicationAudit{}.AttributeTypes(), ReplicationAudit{
		CreatedBy: types.StringValue(audit.CreatedBy),
		CreatedAt: types.StringValue(audit.CreatedAt.String()),
	})
	if diags.HasError() {
		return types.ObjectNull(ReplicationAudit{}.AttributeTypes()),
			fmt.Errorf("%w: %s", errors.ErrUnableToConvertAuditData, diags.Errors())
	}
	return auditObject, nil
}

// newReplicationTarget maps the GET target back to the configured shape: IDs for a Capella
// target, the reference name and bucket name for an external target.
func newReplicationTarget(target replicationapi.TargetDetails, prior *ReplicationTarget) *ReplicationTarget {
	switch target.Type {
	case ReplicationTargetTypeCapella:
		return &ReplicationTarget{
			Cluster: types.StringValue(target.Cluster.Id),
			Bucket:  types.StringValue(target.Bucket.Id),
			Type:    types.StringValue(ReplicationTargetTypeCapella),
		}
	case ReplicationTargetTypeExternal:
		return &ReplicationTarget{
			Cluster: types.StringValue(target.Cluster.Name),
			Bucket:  types.StringValue(target.Bucket.Name),
			Type:    types.StringValue(ReplicationTargetTypeExternal),
		}
	default:
		return prior
	}
}

// newReplicationFilter builds the filter state. GET drops each part of the filter that has only
// default values, drops the whole filter when both parts are gone, and never returns skipRestream.
// A key filter flag that GET does not return is false.
func newReplicationFilter(filter *replicationapi.Filter, prior *ReplicationFilter) *ReplicationFilter {
	var (
		apiExcludeOptions   *replicationapi.DocumentExcludeOptions
		apiExpressions      *replicationapi.FilterExpressions
		priorExcludeOptions *ReplicationDocumentExcludeOptions
		priorExpressions    *ReplicationFilterExpressions
	)
	if filter != nil {
		apiExcludeOptions, apiExpressions = filter.DocumentExcludeOptions, filter.Expressions
	}
	if prior != nil {
		priorExcludeOptions, priorExpressions = prior.DocumentExcludeOptions, prior.Expressions
	}

	excludeOptions := newDocumentExcludeOptions(apiExcludeOptions, priorExcludeOptions)
	expressions := newFilterExpressions(apiExpressions, priorExpressions)

	if excludeOptions == nil && expressions == nil && prior == nil {
		return nil
	}

	return &ReplicationFilter{
		DocumentExcludeOptions: excludeOptions,
		Expressions:            expressions,
	}
}

func newDocumentExcludeOptions(
	options *replicationapi.DocumentExcludeOptions,
	prior *ReplicationDocumentExcludeOptions,
) *ReplicationDocumentExcludeOptions {
	if options != nil {
		return &ReplicationDocumentExcludeOptions{
			Deletion:   types.BoolValue(options.Deletion),
			Expiration: types.BoolValue(options.Expiration),
			TTL:        types.BoolValue(options.TTL),
			Binary:     types.BoolValue(options.Binary),
		}
	}
	if prior != nil && prior.allFalse() {
		return &ReplicationDocumentExcludeOptions{
			Deletion:   types.BoolValue(false),
			Expiration: types.BoolValue(false),
			TTL:        types.BoolValue(false),
			Binary:     types.BoolValue(false),
		}
	}
	return nil
}

// newFilterExpressions builds the expressions state. A key filter flag that GET does not return is false.
// That happens only on a Couchbase Server that does not have the flags, and the API refuses to set them
// there with a 412, so a flag that was sent as true always reads back.
func newFilterExpressions(
	expressions *replicationapi.FilterExpressions,
	prior *ReplicationFilterExpressions,
) *ReplicationFilterExpressions {
	if expressions == nil {
		return nil
	}

	skipRestream := types.BoolValue(false)
	if prior != nil && !prior.SkipRestream.IsNull() && !prior.SkipRestream.IsUnknown() {
		skipRestream = prior.SkipRestream
	}

	return &ReplicationFilterExpressions{
		RegEx:              types.StringValue(expressions.RegEx),
		SkipRestream:       skipRestream,
		ApplyToDeletions:   types.BoolValue(expressions.ApplyToDeletions != nil && *expressions.ApplyToDeletions),
		ApplyToExpirations: types.BoolValue(expressions.ApplyToExpirations != nil && *expressions.ApplyToExpirations),
	}
}

func (o *ReplicationDocumentExcludeOptions) allFalse() bool {
	return !o.Deletion.ValueBool() && !o.Expiration.ValueBool() && !o.TTL.ValueBool() && !o.Binary.ValueBool()
}

// newReplicationConflictLogging builds the conflict logging state. GET omits conflictLogging when
// it was never set or was cleared, and drops an empty loggingRules map.
func newReplicationConflictLogging(conflictLogging *replicationapi.GetConflictLogging) (*ReplicationConflictLogging, error) {
	if conflictLogging == nil {
		return nil, nil
	}

	rules, err := newReplicationLoggingRules(conflictLogging.LoggingRules)
	if err != nil {
		return nil, err
	}

	return &ReplicationConflictLogging{
		Disabled:                 types.BoolValue(conflictLogging.Disabled),
		Bucket:                   types.StringValue(conflictLogging.Bucket),
		Collection:               types.StringValue(conflictLogging.Collection),
		LoggingRules:             rules,
		PauseThreshold:           types.Int64PointerValue(conflictLogging.PauseThreshold),
		MonitorDurationInSeconds: types.Int64PointerValue(conflictLogging.MonitorDurationInSeconds),
	}, nil
}

// newReplicationLoggingRules converts the API logging rules to a map. A nil rule becomes a null
// element. No rules is a null map.
func newReplicationLoggingRules(rules map[string]*replicationapi.ConflictLoggingRule) (types.Map, error) {
	ruleType := types.ObjectType{AttrTypes: ReplicationLoggingRule{}.AttributeTypes()}
	if len(rules) == 0 {
		return types.MapNull(ruleType), nil
	}

	elements := make(map[string]attr.Value, len(rules))
	for namespace, rule := range rules {
		if rule == nil {
			elements[namespace] = types.ObjectNull(ruleType.AttrTypes)
			continue
		}

		element, diags := types.ObjectValue(ruleType.AttrTypes, map[string]attr.Value{
			"bucket":     types.StringPointerValue(rule.Bucket),
			"collection": types.StringPointerValue(rule.Collection),
		})
		if diags.HasError() {
			return types.MapNull(ruleType), fmt.Errorf("%w: %s", errors.ErrConvertingReplicationConflictLogging, diags.Errors())
		}
		elements[namespace] = element
	}

	rulesMap, diags := types.MapValue(ruleType, elements)
	if diags.HasError() {
		return types.MapNull(ruleType), fmt.Errorf("%w: %s", errors.ErrConvertingReplicationConflictLogging, diags.Errors())
	}
	return rulesMap, nil
}

// newMappingsSet converts the GET mappings to a set. No mappings means all scopes, which is null.
func newMappingsSet(ctx context.Context, mappings []replicationapi.ScopeMapping) (types.Set, error) {
	scopeType := types.ObjectType{AttrTypes: ReplicationScopeMapping{}.AttributeTypes()}
	collectionType := types.ObjectType{AttrTypes: ReplicationCollectionMapping{}.AttributeTypes()}

	if len(mappings) == 0 {
		return types.SetNull(scopeType), nil
	}

	scopes := make([]ReplicationScopeMapping, 0, len(mappings))
	for _, mapping := range mappings {
		collections := types.SetNull(collectionType)
		if len(mapping.Collections) > 0 {
			elements := make([]ReplicationCollectionMapping, 0, len(mapping.Collections))
			for _, collection := range mapping.Collections {
				elements = append(elements, ReplicationCollectionMapping{
					SourceCollection: types.StringValue(collection.SourceCollection),
					TargetCollection: types.StringValue(collection.TargetCollection),
				})
			}
			var diags diag.Diagnostics
			collections, diags = types.SetValueFrom(ctx, collectionType, elements)
			if diags.HasError() {
				return types.SetNull(scopeType), fmt.Errorf("%w: %s", errors.ErrConvertingReplicationMappings, diags.Errors())
			}
		}
		scopes = append(scopes, ReplicationScopeMapping{
			SourceScope: types.StringValue(mapping.SourceScope),
			TargetScope: types.StringValue(mapping.TargetScope),
			Collections: collections,
		})
	}

	set, diags := types.SetValueFrom(ctx, scopeType, scopes)
	if diags.HasError() {
		return types.SetNull(scopeType), fmt.Errorf("%w: %s", errors.ErrConvertingReplicationMappings, diags.Errors())
	}
	return set, nil
}

func newReferenceObject(reference replicationapi.Reference) (types.Object, diag.Diagnostics) {
	return types.ObjectValue(replicationReferenceAttributeTypes(), map[string]attr.Value{
		"id":   types.StringValue(reference.Id),
		"name": types.StringValue(reference.Name),
	})
}

func newBucketReferenceObject(bucket replicationapi.BucketReference) (types.Object, diag.Diagnostics) {
	return types.ObjectValue(replicationBucketReferenceAttributeTypes(), map[string]attr.Value{
		"id":                       types.StringValue(bucket.Id),
		"name":                     types.StringValue(bucket.Name),
		"conflict_resolution_type": types.StringValue(bucket.ConflictResolutionType),
	})
}

// newDetailsAttributes builds the project, cluster and bucket objects shared by the source and target details.
func newDetailsAttributes(project, cluster replicationapi.Reference, bucket replicationapi.BucketReference) (map[string]attr.Value, diag.Diagnostics) {
	var diags diag.Diagnostics

	projectObj, d := newReferenceObject(project)
	diags.Append(d...)
	clusterObj, d := newReferenceObject(cluster)
	diags.Append(d...)
	bucketObj, d := newBucketReferenceObject(bucket)
	diags.Append(d...)

	return map[string]attr.Value{
		"project": projectObj,
		"cluster": clusterObj,
		"bucket":  bucketObj,
	}, diags
}

func newSourceDetails(source replicationapi.SourceDetails) (types.Object, error) {
	attrs, diags := newDetailsAttributes(source.Project, source.Cluster, source.Bucket)
	if diags.HasError() {
		return types.ObjectNull(ReplicationSourceDetailsAttributeTypes()), fmt.Errorf("%w: %s", errors.ErrConvertingReplicationDetails, diags.Errors())
	}

	obj, diags := types.ObjectValue(ReplicationSourceDetailsAttributeTypes(), attrs)
	if diags.HasError() {
		return types.ObjectNull(ReplicationSourceDetailsAttributeTypes()), fmt.Errorf("%w: %s", errors.ErrConvertingReplicationDetails, diags.Errors())
	}
	return obj, nil
}

func newTargetDetails(target replicationapi.TargetDetails) (types.Object, error) {
	attrs, diags := newDetailsAttributes(target.Project, target.Cluster, target.Bucket)
	if diags.HasError() {
		return types.ObjectNull(ReplicationTargetDetailsAttributeTypes()), fmt.Errorf("%w: %s", errors.ErrConvertingReplicationDetails, diags.Errors())
	}
	attrs["type"] = types.StringValue(target.Type)

	obj, diags := types.ObjectValue(ReplicationTargetDetailsAttributeTypes(), attrs)
	if diags.HasError() {
		return types.ObjectNull(ReplicationTargetDetailsAttributeTypes()), fmt.Errorf("%w: %s", errors.ErrConvertingReplicationDetails, diags.Errors())
	}
	return obj, nil
}
