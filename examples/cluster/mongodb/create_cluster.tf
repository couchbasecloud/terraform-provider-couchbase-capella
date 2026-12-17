output "new_cluster" {
  value = couchbase-capella_cluster.new_cluster
}

output "mongodb_connection_string" {
  value = couchbase-capella_cluster.new_cluster.connection_string
}

resource "couchbase-capella_cluster" "new_cluster" {
  organization_id    = var.organization_id
  project_id         = var.project_id
  name               = var.cluster.name
  description        = "MongoDB compatible cluster."
  compatibility_type = "mongo"
  cloud_provider = {
    type   = "aws"
    region = var.cloud_provider.region
    cidr   = var.cluster.cidr
  }
  couchbase_server = {
    version = var.cluster.server_version
  }
  service_groups = [
    {
      node = {
        compute = {
          cpu = var.compute.cpu
          ram = var.compute.ram
        }
        disk = {
          storage = var.disk.size
          type    = var.disk.type
          iops    = var.disk.iops
        }
      }
      num_of_nodes = var.cluster.node_count
      services     = ["data", "index", "query"]
    }
  ]
  availability = {
    "type" : var.cluster.availability_zone
  }
  support = {
    plan     = var.support.plan
    timezone = var.support.timezone
  }
}
