package schema

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
)

// Fallback descriptions for the cluster maintenance fields, used only until the published OpenAPI
// spec carries them. The leading "\n - " matches the bullet format buildEnhancedDescription emits,
// so the generated docs do not change once the spec takes over.
const (
	ClusterMaintenanceIdDescription                  = "\n - The ID of the cluster maintenance record."
	ClusterMaintenanceTitleDescription               = "\n - The name of the maintenance."
	ClusterMaintenanceDescriptionDescription         = "\n - A longer description of the maintenance. May be empty."
	ClusterMaintenancePriorityDescription            = "\n - A free-text label, set by Couchbase, for how important the maintenance is, for example `Critical` or `Patch`. It is not a fixed set of values."
	ClusterMaintenanceReleaseNotesDescription        = "\n - Notices about the maintenance, such as fixes in the new version. Null when there are none."
	ClusterMaintenanceInitiatedByDescription         = "\n - Who started the maintenance: `couchbase` or `selfService`."
	ClusterMaintenanceVersionIdDescription           = "\n - The Couchbase Server version the cluster is upgraded to. Null when the target version is not known."
	ClusterMaintenanceCurrentStateDescription        = "\n - The current state of the maintenance: `pending`, `queued`, `completed`, `failed` or `cancelled`. Only `pending` or `queued` maintenance can be rescheduled."
	ClusterMaintenanceQueueAtDescription             = "\n - The RFC3339 time, in UTC, at which the maintenance is queued to run."
	ClusterMaintenanceWindowDescription              = "\n - The range of times the maintenance can be rescheduled within."
	ClusterMaintenanceWindowStartDateDescription     = "\n - The RFC3339 start of the range, in UTC."
	ClusterMaintenanceWindowEndDateDescription       = "\n - The RFC3339 end of the range, in UTC."
	ClusterMaintenanceSelfServiceEndDateDescription  = "\n - The latest RFC3339 time, in UTC, a self-service upgrade can be scheduled for. Null unless the cluster has self-service upgrades available."
	ClusterMaintenanceProgressDescription            = "\n - The progress of the maintenance. Null unless it is running."
	ClusterMaintenanceProgressStartTimeDescription   = "\n - The RFC3339 time, in UTC, the maintenance started running."
	ClusterMaintenanceProgressPercentageDescription  = "\n - How much of the maintenance is done, from 0 to 100."
	ClusterMaintenanceProgressCurrentStepDescription = "\n - The step the maintenance is running."
	ClusterMaintenanceCompletedAtDescription         = "\n - The RFC3339 time, in UTC, at which the maintenance completed. Null until it completes."
)

// ClusterMaintenances is the list of maintenance records of a cluster.
type ClusterMaintenances struct {
	OrganizationId types.String             `tfsdk:"organization_id"`
	ProjectId      types.String             `tfsdk:"project_id"`
	ClusterId      types.String             `tfsdk:"cluster_id"`
	Data           []ClusterMaintenanceData `tfsdk:"data"`
}

// ClusterMaintenanceData is a single cluster maintenance record.
type ClusterMaintenanceData struct {
	Id        types.String      `tfsdk:"id"`
	VersionId types.String      `tfsdk:"version_id"`
	QueueAt   timetypes.RFC3339 `tfsdk:"queue_at"`
	ClusterMaintenanceDetails
}

// ClusterMaintenanceDetails holds the read-only fields of a cluster maintenance record. It is
// embedded so the models that read a maintenance record expose the same attributes.
type ClusterMaintenanceDetails struct {
	Title              types.String      `tfsdk:"title"`
	Description        types.String      `tfsdk:"description"`
	Priority           types.String      `tfsdk:"priority"`
	ReleaseNotes       types.List        `tfsdk:"release_notes"`
	InitiatedBy        types.String      `tfsdk:"initiated_by"`
	CurrentState       types.String      `tfsdk:"current_state"`
	Window             types.Object      `tfsdk:"window"`
	SelfServiceEndDate timetypes.RFC3339 `tfsdk:"self_service_end_date"`
	Progress           types.Object      `tfsdk:"progress"`
	CompletedAt        timetypes.RFC3339 `tfsdk:"completed_at"`
	Audit              types.Object      `tfsdk:"audit"`
}

// ClusterMaintenanceWindowRange is the range of times a cluster maintenance can be rescheduled within.
type ClusterMaintenanceWindowRange struct {
	StartDate timetypes.RFC3339 `tfsdk:"start_date"`
	EndDate   timetypes.RFC3339 `tfsdk:"end_date"`
}

// AttributeTypes returns the attribute types of the window object.
func (ClusterMaintenanceWindowRange) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"start_date": timetypes.RFC3339Type{},
		"end_date":   timetypes.RFC3339Type{},
	}
}

// ClusterMaintenanceProgress is the progress of a running cluster maintenance.
type ClusterMaintenanceProgress struct {
	StartTime            timetypes.RFC3339 `tfsdk:"start_time"`
	CompletionPercentage types.Int64       `tfsdk:"completion_percentage"`
	CurrentStep          types.String      `tfsdk:"current_step"`
}

// AttributeTypes returns the attribute types of the progress object.
func (ClusterMaintenanceProgress) AttributeTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"start_time":            timetypes.RFC3339Type{},
		"completion_percentage": types.Int64Type,
		"current_step":          types.StringType,
	}
}

// NewClusterMaintenanceData maps a cluster maintenance record from the V4 API to its Terraform model.
// Fields the API omits map to null.
func NewClusterMaintenanceData(ctx context.Context, resp *cluster_maintenance.GetMaintenanceResponse) (ClusterMaintenanceData, diag.Diagnostics) {
	details, diags := NewClusterMaintenanceDetails(ctx, resp)
	if diags.HasError() {
		return ClusterMaintenanceData{}, diags
	}

	return ClusterMaintenanceData{
		Id:                        types.StringValue(resp.Id),
		VersionId:                 types.StringPointerValue(resp.VersionId),
		QueueAt:                   timetypes.NewRFC3339TimePointerValue(resp.QueueAt),
		ClusterMaintenanceDetails: details,
	}, diags
}

// NewClusterMaintenanceDetails maps the read-only fields of a cluster maintenance record.
func NewClusterMaintenanceDetails(ctx context.Context, resp *cluster_maintenance.GetMaintenanceResponse) (ClusterMaintenanceDetails, diag.Diagnostics) {
	var diags diag.Diagnostics

	releaseNotes := types.ListNull(types.StringType)
	if resp.ReleaseNotes != nil {
		var d diag.Diagnostics
		releaseNotes, d = types.ListValueFrom(ctx, types.StringType, resp.ReleaseNotes)
		diags.Append(d...)
	}

	window, d := types.ObjectValueFrom(ctx, ClusterMaintenanceWindowRange{}.AttributeTypes(), ClusterMaintenanceWindowRange{
		StartDate: timetypes.NewRFC3339TimeValue(resp.Window.StartDate),
		EndDate:   timetypes.NewRFC3339TimeValue(resp.Window.EndDate),
	})
	diags.Append(d...)

	progress := types.ObjectNull(ClusterMaintenanceProgress{}.AttributeTypes())
	if resp.Progress != nil {
		progress, d = types.ObjectValueFrom(ctx, ClusterMaintenanceProgress{}.AttributeTypes(), ClusterMaintenanceProgress{
			StartTime:            timetypes.NewRFC3339TimeValue(resp.Progress.StartTime),
			CompletionPercentage: types.Int64Value(resp.Progress.CompletionPercentage),
			CurrentStep:          types.StringValue(resp.Progress.CurrentStep),
		})
		diags.Append(d...)
	}

	audit := NewCouchbaseAuditDataRFC3339(resp.Audit)
	auditObject, d := types.ObjectValueFrom(ctx, audit.AttributeTypes(), audit)
	diags.Append(d...)

	return ClusterMaintenanceDetails{
		Title:              types.StringValue(resp.Title),
		Description:        types.StringValue(resp.Description),
		Priority:           types.StringValue(resp.Priority),
		ReleaseNotes:       releaseNotes,
		InitiatedBy:        types.StringValue(resp.InitiatedBy),
		CurrentState:       types.StringValue(resp.CurrentState),
		Window:             window,
		SelfServiceEndDate: timetypes.NewRFC3339TimePointerValue(resp.SelfServiceEndDate),
		Progress:           progress,
		CompletedAt:        timetypes.NewRFC3339TimePointerValue(resp.CompletedAt),
		Audit:              auditObject,
	}, diags
}
