# Capella OpenTelemetry Export Integrations Example

This example shows how to read the OpenTelemetry export integrations in a Capella project. An integration sends a project's cluster metrics or logs to an OTLP destination such as Datadog, Dynatrace or your own OpenTelemetry collector.

- `get_otel_export_integration.tf` reads one integration by its ID, including its credential's header name and the last four characters of its secret. The secret itself is never returned.
- `list_otel_export_integrations.tf` lists the project's integrations. Set `otel_export_signal` to `metrics` or `logs` to list only those. A listed integration does not include its credential.

To run, configure your Couchbase Capella provider as described in README in the root of this project.

# Example Walkthrough

In this example, we are going to do the following.

1. GET: Read and display one integration, and the project's metrics integrations, as stated in the `get_otel_export_integration.tf` and `list_otel_export_integrations.tf` files.
2. DELETE: Delete the data source outputs from terraform state.

If you check the `terraform.template.tfvars` file - Make sure you copy the file to `terraform.tfvars` and update the values of the variables as per the correct organization access.

## GET
### View the plan for the resources that Terraform will create

Command: `terraform plan`

Sample Output:
```
$ terraform plan
╷
│ Warning: Provider development overrides are in effect
│
│ The following provider development overrides are set in the CLI configuration:
│  - couchbasecloud/couchbase-capella in /Users/$USER/workspace/terraform-provider-capella
│
│ The behavior may therefore not match any released version of the provider and applying changes may cause the state to become incompatible with published releases.
╵
data.couchbase-capella_otel_export_integrations.existing_integrations: Reading...
data.couchbase-capella_otel_export_integration.existing_integration: Reading...
data.couchbase-capella_otel_export_integrations.existing_integrations: Read complete after 0s
data.couchbase-capella_otel_export_integration.existing_integration: Read complete after 0s [id=ffffffff-aaaa-1414-eeee-000000000001]

Changes to Outputs:
  + otel_export_integration  = {
      + audit              = {
          + created_at  = "2026-11-20T10:00:00Z"
          + created_by  = "someone"
          + modified_at = "2026-11-21T10:00:00Z"
          + modified_by = "someone"
          + version     = 2
        }
      + connection_failure = null
      + connection_status  = "healthy"
      + destination        = {
          + credential = {
              + header_name  = "dd-api-key"
              + secret_last4 = "7f2a"
            }
          + endpoint   = "https://otlp.datadoghq.com/v1/metrics"
          + headers    = {
              + X-Source = "capella"
            }
        }
      + enabled            = true
      + id                 = "ffffffff-aaaa-1414-eeee-000000000001"
      + kind               = "datadog"
      + metrics            = [
          + {
              + all          = true
              + metric_names = null
              + service      = "data"
            },
          + {
              + all          = null
              + metric_names = [
                  + "n1ql_requests",
                ]
              + service      = "query"
            },
        ]
      + metrics_as_of      = "8.0.2"
      + name               = "datadog-metrics"
      + organization_id    = "ffffffff-aaaa-1414-eeee-000000000000"
      + project_id         = "ffffffff-aaaa-1414-eeee-000000000002"
      + signal             = "metrics"
      + tags               = {
          + env = "prod"
        }
      + targets            = [
          + {
              + cluster_id  = "ffffffff-aaaa-1414-eeee-000000000003"
              + log_sources = null
              + services    = [
                  + "data",
                  + "query",
                ]
            },
        ]
    }
  + otel_export_integrations = {
      + data            = [
          + {
              + audit              = {
                  + created_at  = "2026-11-20T10:00:00Z"
                  + created_by  = "someone"
                  + modified_at = "2026-11-21T10:00:00Z"
                  + modified_by = "someone"
                  + version     = 2
                }
              + connection_failure = null
              + connection_status  = "healthy"
              + destination        = {
                  + credential = null
                  + endpoint   = "https://otlp.datadoghq.com/v1/metrics"
                  + headers    = {
                      + X-Source = "capella"
                    }
                }
              + enabled            = true
              + id                 = "ffffffff-aaaa-1414-eeee-000000000001"
              + kind               = "datadog"
              + metrics            = [
                  + {
                      + all          = true
                      + metric_names = null
                      + service      = "data"
                    },
                  + {
                      + all          = null
                      + metric_names = [
                          + "n1ql_requests",
                        ]
                      + service      = "query"
                    },
                ]
              + metrics_as_of      = "8.0.2"
              + name               = "datadog-metrics"
              + signal             = "metrics"
              + tags               = {
                  + env = "prod"
                }
              + targets            = [
                  + {
                      + cluster_id  = "ffffffff-aaaa-1414-eeee-000000000003"
                      + log_sources = null
                      + services    = [
                          + "data",
                          + "query",
                        ]
                    },
                ]
            },
        ]
      + organization_id = "ffffffff-aaaa-1414-eeee-000000000000"
      + project_id      = "ffffffff-aaaa-1414-eeee-000000000002"
      + signal          = "metrics"
    }

You can apply this plan to save these new output values to the Terraform
state, without changing any real infrastructure.
```

### Apply the Plan, in order to get the integrations.

Command: `terraform apply`

Running `terraform apply` shows the same plan, asks for confirmation, and then prints the `otel_export_integration` and `otel_export_integrations` outputs with the values above.

```
Apply complete! Resources: 0 added, 0 changed, 0 destroyed.
```

## DELETE
### Destroy the resources

Command: `terraform destroy`

The data sources create nothing in Capella, so destroying them only removes the outputs from the Terraform state.

```
Destroy complete! Resources: 0 destroyed.
```
