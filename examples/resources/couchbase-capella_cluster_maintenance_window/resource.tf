resource "couchbase-capella_cluster_maintenance_window" "new_cluster_maintenance_window" {
  organization_id  = "ffffffff-aaaa-1414-eeee-000000000000"
  project_id       = "ffffffff-aaaa-1414-eeee-000000000000"
  cluster_id       = "ffffffff-aaaa-1414-eeee-000000000000"
  preferred_day    = "sunday"
  preferred_hour   = 2
  preferred_minute = 30
}
