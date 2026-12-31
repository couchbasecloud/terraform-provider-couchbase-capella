package cluster_maintenance

import (
	"time"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
)

// GetMaintenanceResponse is a maintenance record of a cluster, whether Couchbase or the customer
// started it, as returned by the Capella V4 Public API list and get maintenance endpoints.
type GetMaintenanceResponse struct {
	// QueueAt is when, in UTC, the maintenance is queued to run.
	QueueAt *time.Time `json:"queueAt"`

	// SelfServiceEndDate is the latest time a self-service upgrade can be scheduled for; nil unless
	// the cluster has self-service upgrades available.
	SelfServiceEndDate *time.Time `json:"selfServiceEndDate"`

	// CompletedAt is when the maintenance completed; nil until then.
	CompletedAt *time.Time `json:"completedAt"`

	// VersionId is the Couchbase Server version the cluster is upgraded to; nil when the target
	// version is not known.
	VersionId *string `json:"versionId"`

	// Progress is the progress of the maintenance; nil unless it is running.
	Progress *MaintenanceProgress `json:"progress"`

	// Id is the maintenance ID, used in the get and reschedule paths.
	Id string `json:"id"`

	// Title is the name of the maintenance.
	Title string `json:"title"`

	// Description is a longer description of the maintenance. It may be empty.
	Description string `json:"description"`

	// Priority is a free-text label set by Couchbase, for example "Critical" or "Patch".
	Priority string `json:"priority"`

	// InitiatedBy is who started the maintenance: "couchbase" or "selfService".
	InitiatedBy string `json:"initiatedBy"`

	// CurrentState is the state of the maintenance: "pending", "queued", "completed", "failed" or "cancelled".
	CurrentState string `json:"currentState"`

	// ReleaseNotes are notices about the maintenance, such as fixes in the new version.
	ReleaseNotes []string `json:"releaseNotes"`

	// Window is the range of times the maintenance can be rescheduled within.
	Window RescheduleWindow `json:"window"`

	Audit api.CouchbaseAuditData `json:"audit"`
}

// RescheduleWindow is the range of times, in UTC, a maintenance can be rescheduled within.
type RescheduleWindow struct {
	StartDate time.Time `json:"startDate"`
	EndDate   time.Time `json:"endDate"`
}

// MaintenanceProgress is the progress of a running maintenance.
type MaintenanceProgress struct {
	// StartTime is when, in UTC, the maintenance started running.
	StartTime time.Time `json:"startTime"`

	// CurrentStep is the step the maintenance is running.
	CurrentStep string `json:"currentStep"`

	// CompletionPercentage is how much of the maintenance is done, from 0 to 100.
	CompletionPercentage int64 `json:"completionPercentage"`
}

// RescheduleMaintenanceRequest moves a pending or queued maintenance to a new queue time.
type RescheduleMaintenanceRequest struct {
	QueueAt time.Time `json:"queueAt"`
}
