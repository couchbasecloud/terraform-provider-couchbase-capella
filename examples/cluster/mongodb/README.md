# Capella MongoDB Compatible Cluster Example

This example shows how to create a MongoDB compatible cluster in Capella by setting `compatibility_type = "mongo"` on the `couchbase-capella_cluster` resource. MongoDB clients connect to the cluster with the connection string in the cluster's `connection_string` attribute.

To run, configure your Couchbase Capella provider as described in README in the root of this project, then copy `terraform.template.tfvars` to `terraform.tfvars` and update the values of the variables as per the correct organization access.

## Restrictions

- MongoDB compatibility must be enabled for your organization. Otherwise the API rejects `compatibility_type`.
- The organization must be on a paid plan. Trial organizations can't create MongoDB compatible clusters.
- The cluster must be on AWS.
- The cluster must run Couchbase Server 8.0.5 or later.
- The cluster can only run the `data`, `index` and `query` services, and must run all three across its service groups.
- `compatibility_type` can't be changed on an existing cluster. Changing it forces a new cluster to be created.

## Connection string

For a MongoDB compatible cluster, `connection_string` holds a MongoDB connection string of the form:

```
mongodb+srv://<hostname>/?loadBalanced=true&retryWrites=false
```

It can be empty straight after the cluster is created, until the cluster can be connected to. Run `terraform refresh` (or any later `plan`/`apply`) to pick it up.

## Example Walkthrough

1. CREATE: `terraform apply` creates the cluster as stated in the `create_cluster.tf` file.
2. CONNECT: `terraform output mongodb_connection_string` prints the connection string for MongoDB clients.
3. DELETE: `terraform destroy` deletes the cluster.
