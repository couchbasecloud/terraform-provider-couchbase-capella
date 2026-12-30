output "project_id" {
  value = local.project_id
}

output "cluster_ids" {
  value = { for key, cluster in couchbase-capella_cluster.benchmark : key => cluster.id }
}
