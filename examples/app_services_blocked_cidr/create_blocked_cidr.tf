output "new_blocked_cidr" {
  value = couchbase-capella_app_services_blocked_cidr.new_blocked_cidr
}

output "blocked_cidr_id" {
  value = couchbase-capella_app_services_blocked_cidr.new_blocked_cidr.id
}

resource "couchbase-capella_app_services_blocked_cidr" "new_blocked_cidr" {
  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  app_service_id  = var.app_service_id
  cidr            = var.app_services_blocked_cidr.cidr
  comment         = var.app_services_blocked_cidr.comment
  expires_at      = var.app_services_blocked_cidr.expires_at
}
