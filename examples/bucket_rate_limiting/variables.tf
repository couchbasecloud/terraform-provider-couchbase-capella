variable "organization_id" {
  description = "Capella Organization ID"
}

variable "project_id" {
  description = "Capella Project ID"
}

variable "cluster_id" {
  description = "Capella Cluster ID"
}

variable "auth_token" {
  description = "Authentication API Key"
  sensitive   = true
}

variable "bucket_rate_limiting" {
  description = "Bucket rate limiting settings for the cluster"

  type = object({
    throttle_enabled = optional(bool)
    node_capacity    = optional(number)
  })
}
