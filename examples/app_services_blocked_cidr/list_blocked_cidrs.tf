output "blocked_cidrs_list" {
  value = data.couchbase-capella_app_services_blocked_cidrs.existing_blocked_cidrs
}

data "couchbase-capella_app_services_blocked_cidrs" "existing_blocked_cidrs" {
  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  app_service_id  = var.app_service_id
}
