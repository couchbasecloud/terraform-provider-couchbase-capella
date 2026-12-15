# Capella Converge MongoDB Admin User Example

This example shows how to manage the MongoDB admin user of a cluster that runs Converge for MongoDB, using the `couchbase-capella_converge_mongodb_admin_user` resource. The admin user holds the `root` role on the `admin` database, so MongoDB tools can use it to create and manage every other user on the cluster.

To run, configure your Couchbase Capella provider as described in README in the root of this project, then copy `terraform.template.tfvars` to `terraform.tfvars` and update the values of the variables as per the correct organization access. The cluster must be a MongoDB compatible cluster, see the `cluster/mongodb` example.

## Restrictions

- A cluster has exactly one admin user and it can't be deleted. `terraform destroy` only removes it from the Terraform state, and it stays on the cluster until the cluster is deleted.
- The API only returns the password when the admin user is created or reset. If the cluster already has an admin user, creating the resource takes it over without its password, and so does an import. Change `reset` to give it a new password.

## Example Walkthrough

1. CREATE: `terraform apply` creates the admin user as stated in the `create_converge_mongodb_admin_user.tf` file.
2. CONNECT: `terraform output -json new_admin_user` prints the admin user with its password, for MongoDB tools to log in with.
3. RESET: set `reset = 1` in `terraform.tfvars` and run `terraform apply`. A reset gives the admin user a new password, restores its `root` role if it was changed and recreates it if it was removed. Change the value again, for example to `2`, to reset it again.
4. DESTROY: `terraform destroy` removes the admin user from the state, with a warning that it stays on the cluster.
5. IMPORT: `terraform import couchbase-capella_converge_mongodb_admin_user.new_admin_user cluster_id=<cluster_id>,project_id=<project_id>,organization_id=<organization_id>` brings the admin user back into the state, without its password. Change `reset` to give it a new one.
