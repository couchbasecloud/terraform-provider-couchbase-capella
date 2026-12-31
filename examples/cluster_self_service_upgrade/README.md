# Capella Cluster Self-Service Upgrade Example

This example shows how to upgrade an operational cluster in Capella, either now or at a scheduled time.

It lists the Couchbase Server versions the cluster can be upgraded to with the `couchbase-capella_cluster_self_service_upgrade_available_versions` data source, creates an upgrade with the `couchbase-capella_cluster_self_service_upgrade` resource, and lists the cluster's self-service upgrades with the `couchbase-capella_cluster_self_service_upgrades` data source.

The upgrade is read back through the cluster maintenance endpoints, so the API key needs the Organization Owner or Project Owner role.

To run, configure your Couchbase Capella provider as described in README in the root of this project.

# Example Walkthrough

In this example, we are going to do the following.

1. LIST VERSIONS: List the available versions as stated in the `list_cluster_self_service_upgrade_available_versions.tf` file.
2. CREATE: Schedule an upgrade as stated in the `create_cluster_self_service_upgrade.tf` file.
3. UPDATE: Change the version or queue time using Terraform.
4. LIST UPGRADES: List the self-service upgrades as stated in the `list_cluster_self_service_upgrades.tf` file.
5. IMPORT: Import an upgrade that is not in the terraform state file.
6. DELETE: Cancel the upgrade.

Copy `terraform.template.tfvars` to `terraform.tfvars` and update the values of the variables for your organization.

## LIST VERSIONS

Command: `terraform apply -target=data.couchbase-capella_cluster_self_service_upgrade_available_versions.available_versions`

The `available_version_ids` output lists the versions the cluster can be upgraded to. A version can be the cluster's current one, which means a patch. If the list is empty, there is nothing to upgrade to.

## CREATE

Set `version_id` in `terraform.tfvars` to one of the `available_version_ids`, and `queue_at` to a time no more than 7 days ahead. Then run `terraform plan` and `terraform apply`.

Leaving `queue_at` unset upgrades the cluster now, and `queue_at` is then read back from Capella. The upgrade usually starts within 10 minutes of `queue_at`, but can start later, for example while a backup is running.

## UPDATE

Change `version_id` or `queue_at` in `terraform.tfvars`, then run `terraform apply`. The upgrade is changed in place while it is pending or queued, and only the changed field is sent. Once it has completed, failed or been cancelled, a change replaces the resource with a new upgrade. Changing any of the IDs replaces the resource.

## LIST UPGRADES

Command: `terraform apply -target=data.couchbase-capella_cluster_self_service_upgrades.existing_upgrades`

The `cluster_self_service_upgrades` output lists every self-service upgrade of the cluster with its `id`, `version_id`, `current_state` and `queue_at`. Maintenance initiated by Couchbase is not included; the `couchbase-capella_cluster_maintenances` data source lists it.

## IMPORT

Remove the resource from the state file, then import it:

Command: `terraform state rm couchbase-capella_cluster_self_service_upgrade.new_cluster_self_service_upgrade`

Command: `terraform import couchbase-capella_cluster_self_service_upgrade.new_cluster_self_service_upgrade id=<upgrade_id>,cluster_id=<cluster_id>,project_id=<project_id>,organization_id=<organization_id>`

Running `terraform plan` afterwards shows no changes. An upgrade whose target version Capella does not report cannot be imported.

## DELETE

Command: `terraform destroy`

A pending or queued upgrade is cancelled. An upgrade that has completed, failed or been cancelled is only removed from the state file. An upgrade that has already started cannot be cancelled, so destroy fails and keeps it in state until it finishes.
