output "new_bucket_rate_limiting" {
  value = couchbase-capella_bucket_rate_limiting.new_bucket_rate_limiting
}

resource "couchbase-capella_bucket_rate_limiting" "new_bucket_rate_limiting" {
  organization_id  = var.organization_id
  project_id       = var.project_id
  cluster_id       = var.cluster_id
  throttle_enabled = var.bucket_rate_limiting.throttle_enabled
  node_capacity    = var.bucket_rate_limiting.node_capacity
}
