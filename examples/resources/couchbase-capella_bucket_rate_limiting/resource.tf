resource "couchbase-capella_bucket_rate_limiting" "new_bucket_rate_limiting" {
  organization_id  = "<organization_id>"
  project_id       = "<project_id>"
  cluster_id       = "<cluster_id>"
  throttle_enabled = true
  node_capacity    = 25000
}
