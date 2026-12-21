output "existing_cluster_maintenance_window" {
  value = data.couchbase-capella_cluster_maintenance_window.existing_cluster_maintenance_window
}

data "couchbase-capella_cluster_maintenance_window" "existing_cluster_maintenance_window" {
  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
}
