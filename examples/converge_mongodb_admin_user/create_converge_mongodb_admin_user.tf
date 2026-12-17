output "new_admin_user" {
  value     = couchbase-capella_converge_mongodb_admin_user.new_admin_user
  sensitive = true
}

resource "couchbase-capella_converge_mongodb_admin_user" "new_admin_user" {
  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  reset           = var.reset
}
