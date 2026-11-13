auth_token      = "<v4-api-key-secret>"
organization_id = "<organization_id>"
project_id      = "<project_id>"

cloud_provider = {
  region = "us-east-1"
}

cluster = {
  name              = "New Terraform MongoDB Compatible Cluster"
  cidr              = "192.168.0.0/20"
  node_count        = 3
  availability_zone = "multi"
  # MongoDB compatible clusters need Couchbase Server 8.0.4 or later.
  server_version = "8.0"
}

compute = {
  cpu = 4
  ram = 16
}

disk = {
  size = 50
  type = "gp3"
  iops = 3000
}

support = {
  plan     = "developer pro"
  timezone = "PT"
}
