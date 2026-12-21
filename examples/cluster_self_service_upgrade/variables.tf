variable "auth_token" {
  description = "Authentication API Key"
  sensitive   = true
}

variable "organization_id" {
  description = "Capella Organization ID"
}

variable "project_id" {
  description = "Capella Project ID"
}

variable "cluster_id" {
  description = "Capella Cluster ID"
}

variable "version_id" {
  description = "Couchbase Server version to upgrade to, from the available_version_ids output"
}

variable "queue_at" {
  description = "RFC3339 time to queue the upgrade at, no more than 7 days ahead. Leave it null to upgrade now."
  default     = null
}
