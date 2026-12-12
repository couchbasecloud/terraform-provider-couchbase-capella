# Capella App Services Blocked CIDR Example

This example shows how to create and manage blocked CIDR blocks for an App Service in Capella.

This creates a new blocked CIDR block in the selected Capella App Service and lists its blocked CIDR blocks. It uses the App Service ID to create and list blocked CIDR blocks.

To run, configure your Couchbase Capella provider as described in README in the root of this project.

# Example Walkthrough

In the following example, we will:

1. CREATE: Block a CIDR block from the App Service's public API, as stated in the `create_blocked_cidr.tf` file.
2. LIST: List the blocked CIDR blocks of the App Service, as stated in the `list_blocked_cidrs.tf` file.
3. DESTROY: Delete the newly created blocked CIDR block from Capella.

Copy the `terraform.template.tfvars` file to `terraform.tfvars`. Then update the values of the variables for your organization.

All the arguments of a blocked CIDR force a replacement. Terraform cannot update a blocked CIDR in place.

## CREATE
### Apply the plan to create a new blocked CIDR

Command: `terraform apply`

Sample Output:
```
$ terraform apply

Terraform will perform the following actions:

  # couchbase-capella_app_services_blocked_cidr.new_blocked_cidr will be created
  + resource "couchbase-capella_app_services_blocked_cidr" "new_blocked_cidr" {
      + app_service_id  = "ffffffff-aaaa-1414-eeee-000000000000"
      + audit           = (known after apply)
      + cidr            = "1.2.3.4/32"
      + cluster_id      = "ffffffff-aaaa-1414-eeee-000000000000"
      + comment         = "terraform blocked cidr test"
      + id              = (known after apply)
      + organization_id = "ffffffff-aaaa-1414-eeee-000000000000"
      + project_id      = "ffffffff-aaaa-1414-eeee-000000000000"
    }

Plan: 1 to add, 0 to change, 0 to destroy.

Do you want to perform these actions?
  Terraform will perform the actions described above.
  Only 'yes' will be accepted to approve.

  Enter a value: yes

couchbase-capella_app_services_blocked_cidr.new_blocked_cidr: Creating...
couchbase-capella_app_services_blocked_cidr.new_blocked_cidr: Creation complete after 3s [id=ffffffff-aaaa-1414-eeee-000000000000]

Apply complete! Resources: 1 added, 0 changed, 0 destroyed.

Outputs:

new_blocked_cidr = {
  "app_service_id" = "ffffffff-aaaa-1414-eeee-000000000000"
  "audit" = {
    "created_at" = "2026-12-12 01:13:03.873946917 +0000 UTC"
    "created_by" = "tjdgdSpmBCOc0gFaZ8hB9iRyu6CYtbKa"
    "modified_at" = "2026-12-12 01:13:03.873946917 +0000 UTC"
    "modified_by" = "tjdgdSpmBCOc0gFaZ8hB9iRyu6CYtbKa"
    "version" = 1
  }
  "cidr" = "1.2.3.4/32"
  "cluster_id" = "ffffffff-aaaa-1414-eeee-000000000000"
  "comment" = "terraform blocked cidr test"
  "expires_at" = tostring(null)
  "id" = "ffffffff-aaaa-1414-eeee-000000000000"
  "organization_id" = "ffffffff-aaaa-1414-eeee-000000000000"
  "project_id" = "ffffffff-aaaa-1414-eeee-000000000000"
}
```

## LIST
### View the blocked CIDR blocks of the App Service

Command: `terraform plan`

Sample Output:
```
$ terraform plan
data.couchbase-capella_app_services_blocked_cidrs.existing_blocked_cidrs: Reading...
data.couchbase-capella_app_services_blocked_cidrs.existing_blocked_cidrs: Read complete after 0s

Changes to Outputs:
  + blocked_cidrs_list = {
      + app_service_id  = "ffffffff-aaaa-1414-eeee-000000000000"
      + cluster_id      = "ffffffff-aaaa-1414-eeee-000000000000"
      + data            = [
          + {
              + audit      = {
                  + created_at  = "2026-12-12 01:13:03.873946917 +0000 UTC"
                  + created_by  = "tjdgdSpmBCOc0gFaZ8hB9iRyu6CYtbKa"
                  + modified_at = "2026-12-12 01:13:03.873946917 +0000 UTC"
                  + modified_by = "tjdgdSpmBCOc0gFaZ8hB9iRyu6CYtbKa"
                  + version     = 1
                }
              + cidr       = "1.2.3.4/32"
              + comment    = "terraform blocked cidr test"
              + expires_at = null
              + id         = "ffffffff-aaaa-1414-eeee-000000000000"
            },
        ]
      + organization_id = "ffffffff-aaaa-1414-eeee-000000000000"
      + project_id      = "ffffffff-aaaa-1414-eeee-000000000000"
    }
```

## DESTROY
### Destroy the resources created by Terraform

Command: `terraform destroy`

Sample Output:
```
$ terraform destroy
couchbase-capella_app_services_blocked_cidr.new_blocked_cidr: Refreshing state... [id=ffffffff-aaaa-1414-eeee-000000000000]

Terraform will perform the following actions:

  # couchbase-capella_app_services_blocked_cidr.new_blocked_cidr will be destroyed
  - resource "couchbase-capella_app_services_blocked_cidr" "new_blocked_cidr" {
      - app_service_id  = "ffffffff-aaaa-1414-eeee-000000000000" -> null
      - audit           = {
          - created_at  = "2026-12-12 01:13:03.873946917 +0000 UTC" -> null
          - created_by  = "tjdgdSpmBCOc0gFaZ8hB9iRyu6CYtbKa" -> null
          - modified_at = "2026-12-12 01:13:03.873946917 +0000 UTC" -> null
          - modified_by = "tjdgdSpmBCOc0gFaZ8hB9iRyu6CYtbKa" -> null
          - version     = 1 -> null
        } -> null
      - cidr            = "1.2.3.4/32" -> null
      - cluster_id      = "ffffffff-aaaa-1414-eeee-000000000000" -> null
      - comment         = "terraform blocked cidr test" -> null
      - id              = "ffffffff-aaaa-1414-eeee-000000000000" -> null
      - organization_id = "ffffffff-aaaa-1414-eeee-000000000000" -> null
      - project_id      = "ffffffff-aaaa-1414-eeee-000000000000" -> null
    }

Plan: 0 to add, 0 to change, 1 to destroy.

Do you really want to destroy all resources?
  Terraform will destroy all your managed infrastructure, as shown above.
  There is no undo. Only 'yes' will be accepted to confirm.

  Enter a value: yes

couchbase-capella_app_services_blocked_cidr.new_blocked_cidr: Destroying... [id=ffffffff-aaaa-1414-eeee-000000000000]
couchbase-capella_app_services_blocked_cidr.new_blocked_cidr: Destruction complete after 2s

Destroy complete! Resources: 1 destroyed.
```
