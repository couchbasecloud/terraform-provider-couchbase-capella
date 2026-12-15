# Capella OpenTelemetry Export Integrations Example

This example shows how to create, read, update and delete OpenTelemetry export integrations in a Capella project. An integration sends a project's cluster metrics or logs to an OTLP destination such as Datadog, Dynatrace or your own OpenTelemetry collector.

- `create_otel_metrics_export.tf` creates a metrics export that sends every metric of the listed services from one cluster.
- `create_otel_logs_export.tf` creates a logs export that sends the listed log sources from one cluster, with a redaction policy.
- `get_otel_export_integration.tf` reads one integration by its ID, including its credential's header name and the last four characters of its secret. The secret itself is never returned.
- `list_otel_export_integrations.tf` lists the project's integrations. Set `otel_export_signal` to `metrics` or `logs` to list only those. A listed integration does not include its credential.

Both exports are enabled when they are created, so applying this example starts sending the cluster's metrics and logs to the destination you configure. Capella checks that the destination accepts the credential before it saves an integration, so `otel_export_secret` must be a real key for that destination.

To run, configure your Couchbase Capella provider as described in README in the root of this project.

# Example Walkthrough

In this example, we are going to do the following.

1. CREATE: Create a metrics export and a logs export, as stated in the `create_otel_metrics_export.tf` and `create_otel_logs_export.tf` files.
2. GET: Read one integration and list the project's integrations, as stated in the `get_otel_export_integration.tf` and `list_otel_export_integrations.tf` files.
3. UPDATE: Change the logs export's redaction policy and log sources in place.
4. IMPORT: Import an existing integration into the Terraform state.
5. DELETE: Delete both integrations from Capella.

If you check the `terraform.template.tfvars` file - Make sure you copy the file to `terraform.tfvars` and update the values of the variables as per the correct organization access. Set:

- `cluster_id`: the cluster to export from.
- `otel_export_secret`: the destination's API key, for example a Datadog API key. It is stored in the Terraform state but never returned by the API.
- `otel_export_integration_id`: an existing integration for the GET data source. After the first apply you can set it to the `otel_logs_export_id` or `otel_metrics_export_id` output.
- `otel_logs_export.redaction`: all three flags are required. The API replaces the whole policy on every update, so a flag left out would be stored as false.

## CREATE
### View the plan for the resources that Terraform will create

Command: `terraform plan`

Sample Output (abbreviated):
```
$ terraform plan

Terraform will perform the following actions:

  # couchbase-capella_otel_logs_export.new_otel_logs_export will be created
  + resource "couchbase-capella_otel_logs_export" "new_otel_logs_export" {
      + audit             = (known after apply)
      + connection_status = (known after apply)
      + destination       = {
          + credential = {
              + header_name  = (known after apply)
              + secret       = (sensitive value)
              + secret_last4 = (known after apply)
            }
          + endpoint   = "https://otlp.datadoghq.com/v1/logs"
        }
      + enabled           = true
      + id                = (known after apply)
      + kind              = "datadog"
      + name              = "datadog-logs"
      + organization_id   = "<organization_id>"
      + project_id        = "<project_id>"
      + redaction         = {
          + policy = {
              + redact_document_keys = true
              + redact_query_text    = true
              + redact_user_names    = true
            }
        }
      + tags              = {
          + "env" = "dev"
        }
      + targets           = [
          + {
              + cluster_id  = "<cluster_id>"
              + log_sources = [
                  + "query",
                  + "audit",
                ]
            },
        ]
    }

  # couchbase-capella_otel_metrics_export.new_otel_metrics_export will be created
  + resource "couchbase-capella_otel_metrics_export" "new_otel_metrics_export" {
      ...
    }

Plan: 2 to add, 0 to change, 0 to destroy.
```

### Apply the Plan, in order to create the integrations

Command: `terraform apply`

```
couchbase-capella_otel_logs_export.new_otel_logs_export: Creating...
couchbase-capella_otel_metrics_export.new_otel_metrics_export: Creating...
couchbase-capella_otel_logs_export.new_otel_logs_export: Creation complete after 1s [id=<logs_integration_id>]
couchbase-capella_otel_metrics_export.new_otel_metrics_export: Creation complete after 1s [id=<metrics_integration_id>]

Apply complete! Resources: 2 added, 0 changed, 0 destroyed.

Outputs:

new_otel_logs_export = <sensitive>
new_otel_metrics_export = <sensitive>
otel_logs_export_id = "<logs_integration_id>"
otel_metrics_export_id = "<metrics_integration_id>"
```

`connection_status` is `unknown` until the cluster's nodes report on the export, which can take a few minutes.

## GET
### Read an integration and list the project's integrations

Set `otel_export_integration_id` to one of the IDs above, then run `terraform apply` again. The `otel_export_integration` output shows the integration with `signal`, `targets`, `redaction` (logs only; null for metrics), `connection_status` and the credential's `header_name` and `secret_last4`. The `otel_export_integrations` output lists the integrations without their credentials.

```
Apply complete! Resources: 0 added, 0 changed, 0 destroyed.
```

## UPDATE
### Change the redaction policy and log sources

Edit `otel_logs_export` in `terraform.tfvars`, for example set `redact_query_text = false` and add `"http"` to `log_sources`, then run `terraform apply`. The integration is updated in place, and Capella checks the destination again before it saves the change.

```
  # couchbase-capella_otel_logs_export.new_otel_logs_export will be updated in-place
  ~ resource "couchbase-capella_otel_logs_export" "new_otel_logs_export" {
      ~ redaction         = {
          ~ policy = {
              ~ redact_query_text    = true -> false
                # (2 unchanged attributes hidden)
            }
        }
      ~ targets           = [
          ~ {
              ~ log_sources = [
                  + "http",
                    # (2 unchanged elements hidden)
                ]
                # (1 unchanged attribute hidden)
            },
        ]
        # (10 unchanged attributes hidden)
    }

Plan: 0 to add, 1 to change, 0 to destroy.
...
Apply complete! Resources: 0 added, 1 changed, 0 destroyed.
```

## IMPORT
### Import an existing integration

Remove a resource from the state with `terraform state rm couchbase-capella_otel_logs_export.new_otel_logs_export`, then import it:

Command: `terraform import couchbase-capella_otel_logs_export.new_otel_logs_export id=<logs_integration_id>,organization_id=<organization_id>,project_id=<project_id>`

```
couchbase-capella_otel_logs_export.new_otel_logs_export: Importing from ID "id=<logs_integration_id>,organization_id=<organization_id>,project_id=<project_id>"...
couchbase-capella_otel_logs_export.new_otel_logs_export: Import prepared!
couchbase-capella_otel_logs_export.new_otel_logs_export: Refreshing state... [id=<logs_integration_id>]

Import successful!
```

The API never returns the secret, so the imported state has no `destination.credential.secret`. The next `terraform apply` sets it from your configuration.

## DELETE
### Destroy the resources

Command: `terraform destroy`

Destroying deletes both integrations from Capella, and the cluster stops sending metrics and logs to the destination. The data sources only remove their outputs from the state.

```
couchbase-capella_otel_logs_export.new_otel_logs_export: Destroying... [id=<logs_integration_id>]
couchbase-capella_otel_metrics_export.new_otel_metrics_export: Destroying... [id=<metrics_integration_id>]
couchbase-capella_otel_logs_export.new_otel_logs_export: Destruction complete after 0s
couchbase-capella_otel_metrics_export.new_otel_metrics_export: Destruction complete after 0s

Destroy complete! Resources: 2 destroyed.
```
