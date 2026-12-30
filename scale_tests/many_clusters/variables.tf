variable "organization_id" {
  description = "Capella organization ID."
  type        = string
}

variable "project_id" {
  description = "Existing project to deploy into. Leave null to create a project for the run."
  type        = string
  default     = null
}

variable "run_id" {
  description = "Short label added to every resource name, so leftovers can be traced to a run."
  type        = string
  default     = "manual"
}

variable "cluster_count" {
  description = "Number of clusters to deploy in one apply."
  type        = number
  default     = 2

  validation {
    condition     = var.cluster_count >= 1 && var.cluster_count <= 500 && floor(var.cluster_count) == var.cluster_count
    error_message = "cluster_count must be a whole number from 1 to 500."
  }
}

variable "node_count" {
  description = "Nodes in each cluster. The IDEA-2309 target is 10."
  type        = number
  default     = 3
}

variable "services" {
  description = "Couchbase services on every node."
  type        = list(string)
  default     = ["data", "index", "query"]
}

variable "server_version" {
  description = "Couchbase Server version. Leave null for the Capella default."
  type        = string
  default     = null
}

variable "cloud_provider" {
  description = "Cloud provider and region for every cluster."
  type = object({
    type   = string
    region = string
  })
  default = {
    type   = "aws"
    region = "us-east-1"
  }
}

variable "compute" {
  description = "CPU and RAM (GB) for each node."
  type = object({
    cpu = number
    ram = number
  })
  default = {
    cpu = 4
    ram = 16
  }
}

variable "disk" {
  description = "Disk for each node. Omit storage and iops for Azure Premium disks."
  type = object({
    type    = string
    storage = optional(number)
    iops    = optional(number)
  })
  default = {
    type    = "gp3"
    storage = 50
    iops    = 3000
  }
}

variable "availability_type" {
  description = "single or multi availability zone."
  type        = string
  default     = "multi"
}

variable "support" {
  description = "Support plan and timezone."
  type = object({
    plan     = string
    timezone = string
  })
  default = {
    plan     = "developer pro"
    timezone = "PT"
  }
}

variable "base_cidr" {
  description = "Range that the cluster CIDRs are cut from. It must not overlap other clusters in the organization."
  type        = string
  default     = "10.64.0.0/12"
}

variable "cluster_prefix_length" {
  description = "Prefix length of each cluster CIDR."
  type        = number
  default     = 22
}

variable "cidr_offset" {
  description = "Number of CIDR blocks to skip at the start of base_cidr. Use it to run beside another benchmark."
  type        = number
  default     = 0
}
