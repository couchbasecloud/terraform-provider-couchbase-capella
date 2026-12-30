locals {
  project_id = var.project_id != null ? var.project_id : couchbase-capella_project.benchmark[0].id

  cidr_newbits = var.cluster_prefix_length - tonumber(split("/", var.base_cidr)[1])

  # Capella rejects a cluster whose CIDR is not unique in the organization, so
  # every cluster gets its own block. cidrsubnet fails the plan if they run out.
  clusters = {
    for i in range(var.cluster_count) :
    format("c%03d", i + 1) => cidrsubnet(var.base_cidr, local.cidr_newbits, i + var.cidr_offset)
  }
}

resource "couchbase-capella_project" "benchmark" {
  count = var.project_id == null ? 1 : 0

  organization_id = var.organization_id
  name            = "tf-scale-${var.run_id}"
  description     = "Terraform scale benchmark. Safe to delete after the run."
}

resource "couchbase-capella_cluster" "benchmark" {
  for_each = local.clusters

  organization_id = var.organization_id
  project_id      = local.project_id
  name            = "tf-scale-${var.run_id}-${each.key}"
  description     = "Terraform scale benchmark"

  couchbase_server = var.server_version == null ? null : {
    version = var.server_version
  }

  cloud_provider = {
    type   = var.cloud_provider.type
    region = var.cloud_provider.region
    cidr   = each.value
  }

  service_groups = [
    {
      node = {
        compute = var.compute
        disk    = var.disk
      }
      num_of_nodes = var.node_count
      services     = var.services
    }
  ]

  availability = {
    type = var.availability_type
  }

  support = var.support
}
