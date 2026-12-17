variable "organization_id" {
  description = "Capella Organization ID"
}

variable "project_id" {
  description = "Capella Project ID"
}

variable "cluster_id" {
  description = "ID of a Capella cluster that runs Converge for MongoDB"
}

variable "auth_token" {
  description = "Authentication API Key"
  sensitive   = true
}

variable "reset" {
  description = "Change this value to reset the admin user and give it a new password"
  type        = number
  default     = null
}
