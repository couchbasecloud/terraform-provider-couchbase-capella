package cluster_self_service_upgrade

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
