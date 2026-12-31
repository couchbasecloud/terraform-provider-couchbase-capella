package cluster_self_service_upgrade

import "time"

// There is no get or list self-service upgrade endpoint for clusters. An upgrade is read through the
// cluster maintenance endpoints, whose record ID is the upgrade ID, so it decodes into
// cluster_maintenance.GetMaintenanceResponse.

// CreateRequest upgrades a cluster now, or schedules the upgrade at QueueAt.
type CreateRequest struct {
	// QueueAt is when the upgrade is queued. Nil omits the field, which upgrades the cluster now.
	QueueAt *time.Time `json:"queueAt,omitempty"`

	// VersionId is the ID of an available version to upgrade to.
	VersionId string `json:"versionId"`
}

// CreateResponse is returned with 201 Created. The upgrade record can take a short time to appear.
type CreateResponse struct {
	// Id is the upgrade ID, used in the update and cancel paths and as the maintenance ID.
	Id string `json:"id"`
}

// UpdateRequest changes a pending or queued upgrade. Only the fields sent are changed, and at least
// one must be set.
type UpdateRequest struct {
	QueueAt   *time.Time `json:"queueAt,omitempty"`
	VersionId string     `json:"versionId,omitempty"`
}

// AvailableVersion is a Couchbase Server version the cluster can be upgraded to.
type AvailableVersion struct {
	// Id is the version ID to pass as versionId.
	Id string `json:"id"`

	Title       string `json:"title"`
	Description string `json:"description"`

	// Priority is a free-form string, for example "critical".
	Priority string `json:"priority"`

	ReleaseNotes []string `json:"releaseNotes"`
}

// ListAvailableVersionsResponse is the available versions list. It is not paginated.
type ListAvailableVersionsResponse struct {
	Data []AvailableVersion `json:"data"`
}
