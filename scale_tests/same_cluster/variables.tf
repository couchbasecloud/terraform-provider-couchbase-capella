variable "organization_id" {
  description = "Capella organization ID."
  type        = string
}

variable "project_id" {
  description = "Project that contains the cluster."
  type        = string
}

variable "cluster_id" {
  description = "Existing healthy cluster to load. Use one that nothing else depends on."
  type        = string
}

variable "app_service_id" {
  description = "Existing App Service on that cluster. Leave null to skip app endpoints."
  type        = string
  default     = null
}

variable "run_id" {
  description = "Short label added to bucket and endpoint names, so leftovers can be traced to a run."
  type        = string
  default     = "manual"
}

variable "updated" {
  description = "Set by stress.py for the update phase. Changes buckets, app endpoints, credentials and eventing functions in place."
  type        = bool
  default     = false
}

variable "bucket_count" {
  description = "Buckets to create. Each also gets one scope."
  type        = number
  default     = 20
}

variable "collections_per_bucket" {
  description = "Collections to create in each bucket."
  type        = number
  default     = 5
}

variable "endpoint_count" {
  description = "App endpoints to create, each on its own bucket."
  type        = number
  default     = 20

  validation {
    condition     = var.endpoint_count >= 0
    error_message = "endpoint_count cannot be negative."
  }
}

variable "index_count" {
  description = "Secondary indexes to create, spread over the collections."
  type        = number
  default     = 20
}

variable "credential_count" {
  description = "Database credentials to create, each limited to one test bucket."
  type        = number
  default     = 20
}

variable "function_count" {
  description = "Eventing functions to create, each on its own bucket. Needs two collections per bucket."
  type        = number
  default     = 10
}

variable "deploy_functions" {
  description = "Deploy the eventing functions as well as creating them."
  type        = bool
  default     = true
}

variable "storage_backend" {
  description = "couchstore or magma."
  type        = string
  default     = "couchstore"
}

variable "bucket_memory_mb" {
  description = "Memory for each bucket, per node."
  type        = number
  default     = 100
}

variable "bucket_replicas" {
  description = "Replicas for each bucket. Use 0 on a single-node cluster."
  type        = number
  default     = 1
}
