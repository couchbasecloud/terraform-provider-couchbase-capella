output "new_cluster_maintenance_window" {
  value = couchbase-capella_cluster_maintenance_window.new_cluster_maintenance_window
}

resource "couchbase-capella_cluster_maintenance_window" "new_cluster_maintenance_window" {
  organization_id  = var.organization_id
  project_id       = var.project_id
  cluster_id       = var.cluster_id
  preferred_day    = var.maintenance_window.preferred_day
  preferred_hour   = var.maintenance_window.preferred_hour
  preferred_minute = var.maintenance_window.preferred_minute
}
