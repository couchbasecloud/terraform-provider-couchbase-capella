output "existing_bucket_rate_limiting" {
  value = data.couchbase-capella_bucket_rate_limiting.existing_bucket_rate_limiting
}

data "couchbase-capella_bucket_rate_limiting" "existing_bucket_rate_limiting" {
  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
}
