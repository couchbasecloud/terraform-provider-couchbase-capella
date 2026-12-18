package bucket

// BucketRateLimiting is the body of GET/PUT .../clusters/{clusterId}/bucketRateLimiting (8.5+).
// PUT replaces both fields; an omitted nodeCapacity means no limit.
type BucketRateLimiting struct {
	// ThrottleEnabled turns bucket rate limiting on for every bucket in the cluster.
	ThrottleEnabled bool `json:"throttleEnabled"`

	// NodeCapacity is the units per second all buckets on a Data Service node can consume together.
	NodeCapacity *uint64 `json:"nodeCapacity,omitempty"`
}
