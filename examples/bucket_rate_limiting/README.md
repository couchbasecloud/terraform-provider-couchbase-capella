# Capella Bucket Rate Limiting Example

This example shows how to manage the bucket rate limiting settings of a Capella cluster. These settings apply to every bucket on the cluster.

Bucket rate limiting needs Couchbase Server 8.5 or later. On older clusters the API returns an error.

To run, configure your Couchbase Capella provider as described in README in the root of this project.

# Example Walkthrough

In this example, we are going to do the following.

1. CREATE: Apply the bucket rate limiting settings per the `create_bucket_rate_limiting.tf` file.
2. READ: Read the current settings with the `couchbase-capella_bucket_rate_limiting` data source in `get_bucket_rate_limiting.tf`.
3. UPDATE: Change `throttle_enabled` or `node_capacity` and apply again.
4. IMPORT: Import the settings of a cluster that are not in the Terraform state file.
5. DELETE: The API has no delete. Destroying the resource returns the cluster to the defaults: rate limiting off and no node capacity.

Copy `terraform.template.tfvars` to `terraform.tfvars` and update the values of the variables for your organization.

## Settings

- `throttle_enabled`: turns bucket rate limiting on for every bucket in the cluster. Defaults to false.
- `node_capacity`: the units per second that all buckets on a Data Service node can consume together. Omit it for no limit. It cannot be less than the total `throttle_reserved` across all buckets on the cluster.

Each bucket's own limits are set with `throttle_reserved` and `throttle_hard_limit` on the `couchbase-capella_bucket` resource. See `examples/bucket`.

Because a bucket's `throttle_reserved` counts against `node_capacity`, the order in which Terraform applies the two can decide whether a plan succeeds. Lowering `node_capacity` below the buckets' total reservation fails, and so does raising a bucket's reservation past the node capacity. Use `depends_on` to order them when you change both in one plan.

## Commands

- `terraform plan`
- `terraform apply`
- `terraform import couchbase-capella_bucket_rate_limiting.new_bucket_rate_limiting id=<cluster_id>,project_id=<project_id>,organization_id=<organization_id>`
- `terraform destroy`
