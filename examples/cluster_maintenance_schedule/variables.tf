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

variable "maintenance_id" {
  description = "ID of a pending or queued cluster maintenance, from the reschedulable_maintenance_ids output"
}

variable "queue_at" {
  description = "RFC3339 time to queue the maintenance at. It cannot be in the past or after the maintenance window ends."
}
