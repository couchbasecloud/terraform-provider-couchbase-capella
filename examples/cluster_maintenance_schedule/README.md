# Capella Cluster Maintenance Schedule Example

This example shows how to reschedule a cluster maintenance in Capella.

It lists the maintenance of an existing cluster with the `couchbase-capella_cluster_maintenances` data source, then sets the queue time of the pending or queued maintenance you choose with the `couchbase-capella_cluster_maintenance_schedule` resource. The resource does not create a maintenance; it only changes when an existing one starts.

To run, configure your Couchbase Capella provider as described in README in the root of this project.

# Example Walkthrough

In this example, we are going to do the following.

1. LIST: List the maintenance of the cluster as stated in the `list_cluster_maintenances.tf` file.
2. CREATE: Reschedule a maintenance as stated in the `create_cluster_maintenance_schedule.tf` file.
3. UPDATE: Change the queue time using Terraform.
4. IMPORT: Import the schedule of a maintenance that is not in the terraform state file.
5. DELETE: Remove the resource from the terraform state file.

Copy `terraform.template.tfvars` to `terraform.tfvars` and update the values of the variables for your organization.

## LIST

Command: `terraform apply -target=data.couchbase-capella_cluster_maintenances.existing_maintenances`

The `cluster_maintenances` output lists every maintenance with its `id`, `title`, `initiated_by`, `current_state`, `queue_at` and `window`. The `reschedulable_maintenance_ids` output lists the IDs of the pending or queued ones, which are the only ones that can be rescheduled. If it is empty, the cluster has nothing to reschedule.

## CREATE

Set `maintenance_id` in `terraform.tfvars` to one of the `reschedulable_maintenance_ids`, then run `terraform plan` and `terraform apply`.

The resource adopts that maintenance and, if its `queue_at` differs from `var.queue_at`, reschedules it. The ID is pinned in `terraform.tfvars` so later plans keep managing the same maintenance after it starts or completes.

## UPDATE

Change `queue_at` in `terraform.tfvars` to another time that is not in the past or after `window.end_date` in the `new_cluster_maintenance_schedule` output, then run `terraform apply`. The maintenance is rescheduled in place. Capella rejects the change if the maintenance is no longer pending or queued, or the time is after the window ends. A time before `window.start_date` is accepted and moves the start of the window to that time. Changing any of the IDs replaces the resource.

## ACROSS UPGRADE CYCLES

Each resource manages one maintenance. When that maintenance completes, the resource keeps reading it and has nothing more to reschedule. If the maintenance no longer exists, the next refresh drops the resource from the state, and `terraform apply` fails until the configuration changes. For the next cycle, do one of the following:

- Set `maintenance_id` to a new ID from `reschedulable_maintenance_ids`, and update `queue_at` in the same change. Use the new maintenance's current `queue_at` to adopt it as it is, or another time that is not in the past or after its `window.end_date` to reschedule it. If you leave the old `queue_at`, which is normally in the past by then, `terraform apply` tries to reschedule the new maintenance to it and Capella rejects it. This replaces the resource; the old maintenance is not touched.
- Remove the resource from the configuration.

## IMPORT

Remove the resource from the state file, then import it:

Command: `terraform state rm couchbase-capella_cluster_maintenance_schedule.new_cluster_maintenance_schedule`

Command: `terraform import couchbase-capella_cluster_maintenance_schedule.new_cluster_maintenance_schedule organization_id=<organization_id>,project_id=<project_id>,cluster_id=<cluster_id>,maintenance_id=<maintenance_id>`

Running `terraform plan` afterwards shows no changes.

## DELETE

Command: `terraform destroy`

This only removes the resource from the state file. The maintenance stays in Capella with its last queue time.
