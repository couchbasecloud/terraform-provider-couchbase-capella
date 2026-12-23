output "existing_outbound_private_endpoint" {
  value = data.couchbase-capella_outbound_private_endpoint.existing_outbound_private_endpoint
}

data "couchbase-capella_outbound_private_endpoint" "existing_outbound_private_endpoint" {
  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  id              = couchbase-capella_outbound_private_endpoint.new_outbound_private_endpoint.id
}
