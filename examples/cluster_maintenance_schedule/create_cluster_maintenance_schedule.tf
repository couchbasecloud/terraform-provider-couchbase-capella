output "new_cluster_maintenance_schedule" {
  value = couchbase-capella_cluster_maintenance_schedule.new_cluster_maintenance_schedule
}

resource "couchbase-capella_cluster_maintenance_schedule" "new_cluster_maintenance_schedule" {
  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  maintenance_id  = var.maintenance_id
  queue_at        = var.queue_at
}
