# Capella XDCR Replication Example

This example shows how to create and manage an XDCR replication in Capella.

It replicates the `airline` and `airport` collections of the `inventory` scope from a bucket on a source cluster to a bucket on a target cluster. It uses a filter to replicate only documents whose key starts with `airline_`, and it removes the TTL (expiry time) from the replicated documents.

It also creates a second replication, `new_mobile_replication`, between two other buckets on the same clusters. That replication uses mobile sync mode and conflict logging.

To run, configure your Couchbase Capella provider as described in README in the root of this project.

# Before you start

- Both buckets must exist. Use the bucket **ID**, not the bucket name. The bucket ID is the URL-safe base64 encoding of the bucket name, for example the `id` attribute of a `couchbase-capella_bucket` resource.
- The scopes and collections in `mappings` must exist on both buckets.
- Both buckets must use the same conflict resolution type.
- Both clusters must be healthy. If a cluster is not healthy when Terraform creates the replication, for example during a rebalance, or soon after the last replication between the two clusters is deleted, Terraform tries the create again for up to 15 minutes.
- A refresh, for example in `terraform plan`, fails with a 422 error while the source cluster is not healthy. Run the command again when the cluster is healthy.
- For an external target, set `target.type = "external"`, use the cluster reference name as `target.cluster` and the bucket name as `target.bucket`. The cluster reference must already exist. An external target supports only `oneWay`.

# Mobile sync mode and conflict logging

The second replication, `new_mobile_replication`, needs:

- Couchbase Server 8.0 or later on both clusters. Conflict logging needs it.
- Two more buckets, one on each cluster. **The create turns on cross cluster versioning for both buckets, and cross cluster versioning cannot be turned off.** Use buckets that you can keep that way. The create turns it on even if the create then fails.
- The `inventory` scope, with the `airline` and `airport` collections, in its source bucket. The logging rules use them.
- A log bucket on the source cluster, with the `logs` scope and the `default` and `inventory` collections. On a `twoWay` replication, the log bucket, scope and collections must exist on both clusters.

About the settings:

- An update does not turn cross cluster versioning on. To set `mobile_sync_mode = "active"` or add `conflict_logging` on an existing replication, first enable cross cluster versioning on both buckets in the Capella UI or with the Management API. Otherwise the update fails with a 412 error.
- `bucket` and `collection` can be empty only when `disabled = true`.
- Each entry in `logging_rules` has one of these forms:
  - `{ bucket = "<bucket_id>", collection = "<scope>.<collection>" }`: log the conflicts of this scope or collection to this target.
  - `{}`: log to the default `bucket` and `collection`.
  - `null`: do not log.
  - A scope or collection with no entry uses the default `bucket` and `collection`.
- Removing the `conflict_logging` block clears the configuration.

## Pausing the replication on conflicts

`conflict_logging.pause_threshold` and `conflict_logging.monitor_duration_in_seconds` pause the replication when any source cluster node sees more than `pause_threshold` conflicts within `monitor_duration_in_seconds`. This example does not set them. To use them, add both to the `conflict_logging` block:

```hcl
conflict_logging = {
  disabled                    = false
  bucket                      = var.mobile_replication.log_bucket_id
  collection                  = "logs.default"
  pause_threshold             = 1000
  monitor_duration_in_seconds = 60
}
```

- Values above 0 need Couchbase Server 8.0.3 or later on the source cluster, and on the target cluster of a `twoWay` replication. On an older cluster the create or update fails with a 412 error at apply.
- Set both to 0, or both to a value above 0. Set them together: Terraform rejects one without the other at plan time.
- They take effect only while conflict logging is enabled.
- A value that is not set keeps its current value. To stop pausing, set both to 0. Removing the `conflict_logging` block also resets both to 0.
- A paused replication shows `status = "paused"` and stays paused until it is resumed. If the applications causing the conflicts keep writing while it is paused, the documents diverge. A `couchbase-capella_replication_activation_status` resource with `state = "running"` resumes it at the next apply.

# Forward local only

`replication.forward_local_only` is false in this example. When it is true, the replication sends only the changes made on the source bucket, and not the changes that reached the source bucket from another replication.

**Warning:** use it only in a full mesh of active-active replications that all have the same filter settings. In any other topology, or with different filters, it can cause data loss, because some changes do not reach every bucket. Turning it off again does not send the changes it skipped. Terraform cannot check the other replications in the mesh.

Before you set it to true:

- The source cluster, and the target cluster of a `twoWay` replication, must run Couchbase Server 8.0.3 or later. On an older cluster the API refuses to turn it on, with a 412 error before the request reaches Couchbase Server.
- Cross cluster versioning must be on for the source and target buckets, and on every other bucket in the mesh. Capella does not turn it on for `forward_local_only`. Without it, an update fails with a 412 error. A create is asynchronous, so it fails when the create job fails, and Terraform shows the job's error.
- `mobile_sync_mode` must not be `active`. Terraform rejects the combination at plan time.

# Key filter on deletions and expirations

By default, `filter.expressions.reg_ex` applies only to document changes. `document_exclude_options.deletion = true` stops every deletion, and `expiration = true` stops every expiration. To replicate the deletions or expirations of some documents only, set `apply_to_deletions` or `apply_to_expirations` to true in `filter.expressions`. The expression then also applies to them, so a deletion or expiration is replicated only when its document key matches.

```hcl
filter = {
  document_exclude_options = {
    deletion   = true
    expiration = true
  }
  expressions = {
    reg_ex               = "REGEXP_CONTAINS(META().id, '^airline_')"
    apply_to_deletions   = true
    apply_to_expirations = true
  }
}
```

- `apply_to_deletions` needs `document_exclude_options.deletion = true`, and `apply_to_expirations` needs `document_exclude_options.expiration = true`. Terraform checks this at plan time.
- The expression may use the document key only: `META().id` comparisons, `REGEXP_CONTAINS(META().id, "pattern")`, their `NOT` forms, and `AND` and `OR`. The API rejects any other expression.
- It needs Couchbase Server 7.6.10 or a later 7.6 release, or 8.0.1 or later, on the source cluster and on the target cluster of a `twoWay` replication. On an older cluster the API refuses the request with a 412 error at apply when either flag is true. Older Servers would otherwise ignore the flags and still drop every deletion or expiration.

# Memory throttler

This example does not set `dcp_flow_control_throttle` or `component_events_chan_length`. They lower the memory a replication uses, at the cost of throughput:

```hcl
dcp_flow_control_throttle    = 50   # 5 to 100, Couchbase Server's default is 100
component_events_chan_length = 5000 # 1000 to 10000, Couchbase Server's default is 10000
```

- They need Couchbase Server 8.5 or later on the source cluster, and on the target cluster of a `twoWay` replication. On an older cluster the API refuses the create or update with a 412 error.
- Terraform rejects a value out of range at plan time.
- A value that is not set keeps its current value, so removing one from the configuration does not reset it. Set it to the default to undo a change.
- On a source cluster older than 8.5 the API returns neither value, so both are null in the state.

# Example Walkthrough

In this example, we are going to do the following.

1. CREATE: Create two new replications in Capella as stated in the `create_replication.tf` file: one with the basic settings, and one with mobile sync mode and conflict logging.
2. IMPORT: Import a replication that exists in Capella but not in the terraform state file.
3. UPDATE: Update the replication settings using Terraform.
4. DESTROY: Delete the newly created replication from Capella.

If you check the `terraform.template.tfvars` file - Make sure you copy the file to `terraform.tfvars` and update the values of the variables as per the correct organization access.

## CREATE
### View the plan for the resources that Terraform will create

Command: `terraform plan`

Sample Output:
```
$ terraform plan
Terraform used the selected providers to generate the following execution
plan. Resource actions are indicated with the following symbols:
  + create

Terraform will perform the following actions:

  # couchbase-capella_replication.new_mobile_replication will be created
  + resource "couchbase-capella_replication" "new_mobile_replication" {
      + audit                        = (known after apply)
      + changes_left                 = (known after apply)
      + cluster_id                   = "<cluster_id>"
      + component_events_chan_length = (known after apply)
      + conflict_logging             = {
          + bucket                      = "<log_bucket_id>"
          + collection                  = "logs.default"
          + disabled                    = false
          + logging_rules               = {
              + "inventory" = {
                  + bucket     = "<log_bucket_id>"
                  + collection = "logs.inventory"
                },
              + "inventory.airline" = {},
                # (1 unchanged element hidden)
            }
          + monitor_duration_in_seconds = (known after apply)
          + pause_threshold             = (known after apply)
        }
      + dcp_flow_control_throttle    = (known after apply)
      + direction                    = "oneWay"
      + error                        = (known after apply)
      + forward_local_only           = false
      + id                           = (known after apply)
      + mobile_sync_mode             = "active"
      + network_usage_limit          = 0
      + organization_id              = "<organization_id>"
      + priority                     = "high"
      + project_id                   = "<project_id>"
      + reverse_replication_id       = (known after apply)
      + source_bucket                = "<mobile_source_bucket_id>"
      + source_details               = (known after apply)
      + status                       = (known after apply)
      + target                       = {
          + bucket  = "<mobile_target_bucket_id>"
          + cluster = "<target_cluster_id>"
          + type    = "capella"
        }
      + target_details               = (known after apply)
    }

  # couchbase-capella_replication.new_replication will be created
  + resource "couchbase-capella_replication" "new_replication" {
      + audit                        = (known after apply)
      + changes_left                 = (known after apply)
      + cluster_id                   = "<cluster_id>"
      + component_events_chan_length = (known after apply)
      + dcp_flow_control_throttle    = (known after apply)
      + direction                    = "oneWay"
      + error                        = (known after apply)
      + filter                       = {
          + document_exclude_options = {
              + binary     = false
              + deletion   = false
              + expiration = false
              + ttl        = true
            }
          + expressions              = {
              + apply_to_deletions   = false
              + apply_to_expirations = false
              + reg_ex               = "REGEXP_CONTAINS(META().id, '^airline_')"
              + skip_restream        = false
            }
        }
      + forward_local_only           = false
      + id                           = (known after apply)
      + mappings                     = [
          + {
              + collections  = [
                  + {
                      + source_collection = "airline"
                      + target_collection = "airline"
                    },
                  + {
                      + source_collection = "airport"
                      + target_collection = "airport"
                    },
                ]
              + source_scope = "inventory"
              + target_scope = "inventory"
            },
        ]
      + mobile_sync_mode             = "off"
      + network_usage_limit          = 0
      + organization_id              = "<organization_id>"
      + priority                     = "high"
      + project_id                   = "<project_id>"
      + reverse_replication_id       = (known after apply)
      + source_bucket                = "<source_bucket_id>"
      + source_details               = (known after apply)
      + status                       = (known after apply)
      + target                       = {
          + bucket  = "<target_bucket_id>"
          + cluster = "<target_cluster_id>"
          + type    = "capella"
        }
      + target_details               = (known after apply)
    }

Plan: 2 to add, 0 to change, 0 to destroy.

Changes to Outputs:
  + mobile_replication_id  = (known after apply)
  + new_mobile_replication = {
      + audit                  = (known after apply)
      + changes_left           = (known after apply)
      + cluster_id             = "<cluster_id>"
      + conflict_logging       = {
          + bucket                      = "<log_bucket_id>"
          + collection                  = "logs.default"
          + disabled                    = false
          + logging_rules               = {
              + inventory           = {
                  + bucket     = "<log_bucket_id>"
                  + collection = "logs.inventory"
                }
              + "inventory.airline" = {
                  + bucket     = null
                  + collection = null
                }
              + "inventory.airport" = null
            }
          + monitor_duration_in_seconds = (known after apply)
          + pause_threshold             = (known after apply)
        }
      + direction              = "oneWay"
      + error                  = (known after apply)
      + filter                 = null
      + forward_local_only     = false
      + id                     = (known after apply)
      + mappings               = null
      + mobile_sync_mode       = "active"
      + network_usage_limit    = 0
      + organization_id        = "<organization_id>"
      + priority               = "high"
      + project_id             = "<project_id>"
      + reverse_replication_id = (known after apply)
      + source_bucket          = "<mobile_source_bucket_id>"
      + source_details         = (known after apply)
      + status                 = (known after apply)
      + target                 = {
          + bucket  = "<mobile_target_bucket_id>"
          + cluster = "<target_cluster_id>"
          + type    = "capella"
        }
      + target_details         = (known after apply)
    }
  + new_replication        = {
      + audit                  = (known after apply)
      + changes_left           = (known after apply)
      + cluster_id             = "<cluster_id>"
      + conflict_logging       = null
      + direction              = "oneWay"
      + error                  = (known after apply)
      + filter                 = {
          + document_exclude_options = {
              + binary     = false
              + deletion   = false
              + expiration = false
              + ttl        = true
            }
          + expressions              = {
              + apply_to_deletions   = false
              + apply_to_expirations = false
              + reg_ex               = "REGEXP_CONTAINS(META().id, '^airline_')"
              + skip_restream        = false
            }
        }
      + forward_local_only     = false
      + id                     = (known after apply)
      + mappings               = [
          + {
              + collections  = [
                  + {
                      + source_collection = "airline"
                      + target_collection = "airline"
                    },
                  + {
                      + source_collection = "airport"
                      + target_collection = "airport"
                    },
                ]
              + source_scope = "inventory"
              + target_scope = "inventory"
            },
        ]
      + mobile_sync_mode       = "off"
      + network_usage_limit    = 0
      + organization_id        = "<organization_id>"
      + priority               = "high"
      + project_id             = "<project_id>"
      + reverse_replication_id = (known after apply)
      + source_bucket          = "<source_bucket_id>"
      + source_details         = (known after apply)
      + status                 = (known after apply)
      + target                 = {
          + bucket  = "<target_bucket_id>"
          + cluster = "<target_cluster_id>"
          + type    = "capella"
        }
      + target_details         = (known after apply)
    }
  + replication_id         = (known after apply)

─────────────────────────────────────────────────────────────────────────────

Note: You didn't use the -out option to save this plan, so Terraform can't
guarantee to take exactly these actions if you run "terraform apply" now.
```

### Apply the Plan, in order to create the new Replications

Command: `terraform apply`

The create call is asynchronous. Terraform waits until Capella has created the replication. The first replication between two clusters takes longer, because Capella builds the network link between them.

If the create fails after the replication was made, the next `terraform apply` fails with a conflict error that shows the replication ID. Import the replication with that ID (see IMPORT).

Sample Output:
```
$ terraform apply
Terraform used the selected providers to generate the following execution
plan. Resource actions are indicated with the following symbols:
  + create

Terraform will perform the following actions:

  # couchbase-capella_replication.new_mobile_replication will be created
  + resource "couchbase-capella_replication" "new_mobile_replication" {
      + audit                        = (known after apply)
      + changes_left                 = (known after apply)
      + cluster_id                   = "<cluster_id>"
      + component_events_chan_length = (known after apply)
      + conflict_logging             = {
          + bucket                      = "<log_bucket_id>"
          + collection                  = "logs.default"
          + disabled                    = false
          + logging_rules               = {
              + "inventory" = {
                  + bucket     = "<log_bucket_id>"
                  + collection = "logs.inventory"
                },
              + "inventory.airline" = {},
                # (1 unchanged element hidden)
            }
          + monitor_duration_in_seconds = (known after apply)
          + pause_threshold             = (known after apply)
        }
      + dcp_flow_control_throttle    = (known after apply)
      + direction                    = "oneWay"
      + error                        = (known after apply)
      + forward_local_only           = false
      + id                           = (known after apply)
      + mobile_sync_mode             = "active"
      + network_usage_limit          = 0
      + organization_id              = "<organization_id>"
      + priority                     = "high"
      + project_id                   = "<project_id>"
      + reverse_replication_id       = (known after apply)
      + source_bucket                = "<mobile_source_bucket_id>"
      + source_details               = (known after apply)
      + status                       = (known after apply)
      + target                       = {
          + bucket  = "<mobile_target_bucket_id>"
          + cluster = "<target_cluster_id>"
          + type    = "capella"
        }
      + target_details               = (known after apply)
    }

  # couchbase-capella_replication.new_replication will be created
  + resource "couchbase-capella_replication" "new_replication" {
      + audit                        = (known after apply)
      + changes_left                 = (known after apply)
      + cluster_id                   = "<cluster_id>"
      + component_events_chan_length = (known after apply)
      + dcp_flow_control_throttle    = (known after apply)
      + direction                    = "oneWay"
      + error                        = (known after apply)
      + filter                       = {
          + document_exclude_options = {
              + binary     = false
              + deletion   = false
              + expiration = false
              + ttl        = true
            }
          + expressions              = {
              + apply_to_deletions   = false
              + apply_to_expirations = false
              + reg_ex               = "REGEXP_CONTAINS(META().id, '^airline_')"
              + skip_restream        = false
            }
        }
      + forward_local_only           = false
      + id                           = (known after apply)
      + mappings                     = [
          + {
              + collections  = [
                  + {
                      + source_collection = "airline"
                      + target_collection = "airline"
                    },
                  + {
                      + source_collection = "airport"
                      + target_collection = "airport"
                    },
                ]
              + source_scope = "inventory"
              + target_scope = "inventory"
            },
        ]
      + mobile_sync_mode             = "off"
      + network_usage_limit          = 0
      + organization_id              = "<organization_id>"
      + priority                     = "high"
      + project_id                   = "<project_id>"
      + reverse_replication_id       = (known after apply)
      + source_bucket                = "<source_bucket_id>"
      + source_details               = (known after apply)
      + status                       = (known after apply)
      + target                       = {
          + bucket  = "<target_bucket_id>"
          + cluster = "<target_cluster_id>"
          + type    = "capella"
        }
      + target_details               = (known after apply)
    }

Plan: 2 to add, 0 to change, 0 to destroy.

Changes to Outputs:
  + mobile_replication_id  = (known after apply)
  + new_mobile_replication = {
      + audit                  = (known after apply)
      + changes_left           = (known after apply)
      + cluster_id             = "<cluster_id>"
      + conflict_logging       = {
          + bucket                      = "<log_bucket_id>"
          + collection                  = "logs.default"
          + disabled                    = false
          + logging_rules               = {
              + inventory           = {
                  + bucket     = "<log_bucket_id>"
                  + collection = "logs.inventory"
                }
              + "inventory.airline" = {
                  + bucket     = null
                  + collection = null
                }
              + "inventory.airport" = null
            }
          + monitor_duration_in_seconds = (known after apply)
          + pause_threshold             = (known after apply)
        }
      + direction              = "oneWay"
      + error                  = (known after apply)
      + filter                 = null
      + forward_local_only     = false
      + id                     = (known after apply)
      + mappings               = null
      + mobile_sync_mode       = "active"
      + network_usage_limit    = 0
      + organization_id        = "<organization_id>"
      + priority               = "high"
      + project_id             = "<project_id>"
      + reverse_replication_id = (known after apply)
      + source_bucket          = "<mobile_source_bucket_id>"
      + source_details         = (known after apply)
      + status                 = (known after apply)
      + target                 = {
          + bucket  = "<mobile_target_bucket_id>"
          + cluster = "<target_cluster_id>"
          + type    = "capella"
        }
      + target_details         = (known after apply)
    }
  + new_replication        = {
      + audit                  = (known after apply)
      + changes_left           = (known after apply)
      + cluster_id             = "<cluster_id>"
      + conflict_logging       = null
      + direction              = "oneWay"
      + error                  = (known after apply)
      + filter                 = {
          + document_exclude_options = {
              + binary     = false
              + deletion   = false
              + expiration = false
              + ttl        = true
            }
          + expressions              = {
              + apply_to_deletions   = false
              + apply_to_expirations = false
              + reg_ex               = "REGEXP_CONTAINS(META().id, '^airline_')"
              + skip_restream        = false
            }
        }
      + forward_local_only     = false
      + id                     = (known after apply)
      + mappings               = [
          + {
              + collections  = [
                  + {
                      + source_collection = "airline"
                      + target_collection = "airline"
                    },
                  + {
                      + source_collection = "airport"
                      + target_collection = "airport"
                    },
                ]
              + source_scope = "inventory"
              + target_scope = "inventory"
            },
        ]
      + mobile_sync_mode       = "off"
      + network_usage_limit    = 0
      + organization_id        = "<organization_id>"
      + priority               = "high"
      + project_id             = "<project_id>"
      + reverse_replication_id = (known after apply)
      + source_bucket          = "<source_bucket_id>"
      + source_details         = (known after apply)
      + status                 = (known after apply)
      + target                 = {
          + bucket  = "<target_bucket_id>"
          + cluster = "<target_cluster_id>"
          + type    = "capella"
        }
      + target_details         = (known after apply)
    }
  + replication_id         = (known after apply)

Do you want to perform these actions?
  Terraform will perform the actions described above.
  Only 'yes' will be accepted to approve.

  Enter a value: yes

couchbase-capella_replication.new_mobile_replication: Creating...
couchbase-capella_replication.new_replication: Creating...
couchbase-capella_replication.new_mobile_replication: Still creating... [00m10s elapsed]
couchbase-capella_replication.new_replication: Still creating... [00m10s elapsed]
couchbase-capella_replication.new_replication: Still creating... [00m20s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [00m20s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [00m30s elapsed]
couchbase-capella_replication.new_replication: Still creating... [00m30s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [00m40s elapsed]
couchbase-capella_replication.new_replication: Still creating... [00m40s elapsed]
couchbase-capella_replication.new_replication: Still creating... [00m50s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [00m50s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [01m00s elapsed]
couchbase-capella_replication.new_replication: Still creating... [01m00s elapsed]
couchbase-capella_replication.new_replication: Still creating... [01m10s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [01m10s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [01m20s elapsed]
couchbase-capella_replication.new_replication: Still creating... [01m20s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [01m30s elapsed]
couchbase-capella_replication.new_replication: Still creating... [01m30s elapsed]
couchbase-capella_replication.new_replication: Still creating... [01m40s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [01m40s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [01m50s elapsed]
couchbase-capella_replication.new_replication: Still creating... [01m50s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [02m00s elapsed]
couchbase-capella_replication.new_replication: Still creating... [02m00s elapsed]
couchbase-capella_replication.new_replication: Still creating... [02m10s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [02m10s elapsed]
couchbase-capella_replication.new_replication: Still creating... [02m20s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [02m20s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [02m30s elapsed]
couchbase-capella_replication.new_replication: Still creating... [02m30s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [02m40s elapsed]
couchbase-capella_replication.new_replication: Still creating... [02m40s elapsed]
couchbase-capella_replication.new_replication: Creation complete after 2m46s [id=<replication_id>]
couchbase-capella_replication.new_mobile_replication: Still creating... [02m50s elapsed]
couchbase-capella_replication.new_mobile_replication: Still creating... [03m00s elapsed]
couchbase-capella_replication.new_mobile_replication: Creation complete after 3m4s [id=<mobile_replication_id>]

Apply complete! Resources: 2 added, 0 changed, 0 destroyed.

Outputs:

mobile_replication_id = "<mobile_replication_id>"
new_mobile_replication = {
  "audit" = {
    "created_at" = "2026-10-16 02:51:59.671108971 +0000 UTC"
    "created_by" = "apikey-<api_key_id>"
  }
  "changes_left" = 0
  "cluster_id" = "<cluster_id>"
  "component_events_chan_length" = tonumber(null)
  "conflict_logging" = {
    "bucket" = "<log_bucket_id>"
    "collection" = "logs.default"
    "disabled" = false
    "logging_rules" = tomap({
      "inventory" = {
        "bucket" = "<log_bucket_id>"
        "collection" = "logs.inventory"
      }
      "inventory.airline" = {
        "bucket" = tostring(null)
        "collection" = tostring(null)
      }
      "inventory.airport" = null /* object */
    })
    "monitor_duration_in_seconds" = 0
    "pause_threshold" = 0
  }
  "dcp_flow_control_throttle" = tonumber(null)
  "direction" = "oneWay"
  "error" = tostring(null)
  "filter" = null /* object */
  "forward_local_only" = false
  "id" = "<mobile_replication_id>"
  "mappings" = toset(null) /* of object */
  "mobile_sync_mode" = "active"
  "network_usage_limit" = 0
  "organization_id" = "<organization_id>"
  "priority" = "high"
  "project_id" = "<project_id>"
  "reverse_replication_id" = tostring(null)
  "source_bucket" = "<mobile_source_bucket_id>"
  "source_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<mobile_source_bucket_id>"
      "name" = "xdcr_mobile_src"
    }
    "cluster" = {
      "id" = "<cluster_id>"
      "name" = "cluster-a"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
  }
  "status" = "running"
  "target" = {
    "bucket" = "<mobile_target_bucket_id>"
    "cluster" = "<target_cluster_id>"
    "type" = "capella"
  }
  "target_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<mobile_target_bucket_id>"
      "name" = "xdcr_mobile_tgt"
    }
    "cluster" = {
      "id" = "<target_cluster_id>"
      "name" = "cluster-b"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
    "type" = "capella"
  }
}
new_replication = {
  "audit" = {
    "created_at" = "2026-10-16 02:51:52.765112968 +0000 UTC"
    "created_by" = "apikey-<api_key_id>"
  }
  "changes_left" = 4098
  "cluster_id" = "<cluster_id>"
  "component_events_chan_length" = tonumber(null)
  "conflict_logging" = null /* object */
  "dcp_flow_control_throttle" = tonumber(null)
  "direction" = "oneWay"
  "error" = tostring(null)
  "filter" = {
    "document_exclude_options" = {
      "binary" = false
      "deletion" = false
      "expiration" = false
      "ttl" = true
    }
    "expressions" = {
      "apply_to_deletions" = false
      "apply_to_expirations" = false
      "reg_ex" = "REGEXP_CONTAINS(META().id, '^airline_')"
      "skip_restream" = false
    }
  }
  "forward_local_only" = false
  "id" = "<replication_id>"
  "mappings" = toset([
    {
      "collections" = toset([
        {
          "source_collection" = "airline"
          "target_collection" = "airline"
        },
        {
          "source_collection" = "airport"
          "target_collection" = "airport"
        },
      ])
      "source_scope" = "inventory"
      "target_scope" = "inventory"
    },
  ])
  "mobile_sync_mode" = "off"
  "network_usage_limit" = 0
  "organization_id" = "<organization_id>"
  "priority" = "high"
  "project_id" = "<project_id>"
  "reverse_replication_id" = tostring(null)
  "source_bucket" = "<source_bucket_id>"
  "source_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<source_bucket_id>"
      "name" = "xdcr_src"
    }
    "cluster" = {
      "id" = "<cluster_id>"
      "name" = "cluster-a"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
  }
  "status" = "running"
  "target" = {
    "bucket" = "<target_bucket_id>"
    "cluster" = "<target_cluster_id>"
    "type" = "capella"
  }
  "target_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<target_bucket_id>"
      "name" = "xdcr_tgt"
    }
    "cluster" = {
      "id" = "<target_cluster_id>"
      "name" = "cluster-b"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
    "type" = "capella"
  }
}
replication_id = "<replication_id>"
```

### Note the Replication ID for the new Replication

Command: `terraform output new_replication`

Sample Output:
```
$ terraform output new_replication
{
  "audit" = {
    "created_at" = "2026-10-16 02:51:52.765112968 +0000 UTC"
    "created_by" = "apikey-<api_key_id>"
  }
  "changes_left" = 4098
  "cluster_id" = "<cluster_id>"
  "component_events_chan_length" = tonumber(null)
  "conflict_logging" = null /* object */
  "dcp_flow_control_throttle" = tonumber(null)
  "direction" = "oneWay"
  "error" = tostring(null)
  "filter" = {
    "document_exclude_options" = {
      "binary" = false
      "deletion" = false
      "expiration" = false
      "ttl" = true
    }
    "expressions" = {
      "apply_to_deletions" = false
      "apply_to_expirations" = false
      "reg_ex" = "REGEXP_CONTAINS(META().id, '^airline_')"
      "skip_restream" = false
    }
  }
  "forward_local_only" = false
  "id" = "<replication_id>"
  "mappings" = toset([
    {
      "collections" = toset([
        {
          "source_collection" = "airline"
          "target_collection" = "airline"
        },
        {
          "source_collection" = "airport"
          "target_collection" = "airport"
        },
      ])
      "source_scope" = "inventory"
      "target_scope" = "inventory"
    },
  ])
  "mobile_sync_mode" = "off"
  "network_usage_limit" = 0
  "organization_id" = "<organization_id>"
  "priority" = "high"
  "project_id" = "<project_id>"
  "reverse_replication_id" = tostring(null)
  "source_bucket" = "<source_bucket_id>"
  "source_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<source_bucket_id>"
      "name" = "xdcr_src"
    }
    "cluster" = {
      "id" = "<cluster_id>"
      "name" = "cluster-a"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
  }
  "status" = "running"
  "target" = {
    "bucket" = "<target_bucket_id>"
    "cluster" = "<target_cluster_id>"
    "type" = "capella"
  }
  "target_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<target_bucket_id>"
      "name" = "xdcr_tgt"
    }
    "cluster" = {
      "id" = "<target_cluster_id>"
      "name" = "cluster-b"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
    "type" = "capella"
  }
}
```

### Note the Replication ID for the replication with mobile sync mode and conflict logging

Command: `terraform output new_mobile_replication`

Sample Output:
```
$ terraform output new_mobile_replication
{
  "audit" = {
    "created_at" = "2026-10-16 02:51:59.671108971 +0000 UTC"
    "created_by" = "apikey-<api_key_id>"
  }
  "changes_left" = 0
  "cluster_id" = "<cluster_id>"
  "component_events_chan_length" = tonumber(null)
  "conflict_logging" = {
    "bucket" = "<log_bucket_id>"
    "collection" = "logs.default"
    "disabled" = false
    "logging_rules" = tomap({
      "inventory" = {
        "bucket" = "<log_bucket_id>"
        "collection" = "logs.inventory"
      }
      "inventory.airline" = {
        "bucket" = tostring(null)
        "collection" = tostring(null)
      }
      "inventory.airport" = null /* object */
    })
    "monitor_duration_in_seconds" = 0
    "pause_threshold" = 0
  }
  "dcp_flow_control_throttle" = tonumber(null)
  "direction" = "oneWay"
  "error" = tostring(null)
  "filter" = null /* object */
  "forward_local_only" = false
  "id" = "<mobile_replication_id>"
  "mappings" = toset(null) /* of object */
  "mobile_sync_mode" = "active"
  "network_usage_limit" = 0
  "organization_id" = "<organization_id>"
  "priority" = "high"
  "project_id" = "<project_id>"
  "reverse_replication_id" = tostring(null)
  "source_bucket" = "<mobile_source_bucket_id>"
  "source_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<mobile_source_bucket_id>"
      "name" = "xdcr_mobile_src"
    }
    "cluster" = {
      "id" = "<cluster_id>"
      "name" = "cluster-a"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
  }
  "status" = "running"
  "target" = {
    "bucket" = "<mobile_target_bucket_id>"
    "cluster" = "<target_cluster_id>"
    "type" = "capella"
  }
  "target_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<mobile_target_bucket_id>"
      "name" = "xdcr_mobile_tgt"
    }
    "cluster" = {
      "id" = "<target_cluster_id>"
      "name" = "cluster-b"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
    "type" = "capella"
  }
}
```

### List the resources that are present in the Terraform State file.

Command: `terraform state list`

Sample Output:
```
$ terraform state list
couchbase-capella_replication.new_mobile_replication
couchbase-capella_replication.new_replication
```

## IMPORT
### Remove the resource `new_replication` from the Terraform State file

Command: `terraform state rm couchbase-capella_replication.new_replication`

Sample Output:
```
$ terraform state rm couchbase-capella_replication.new_replication
Removed couchbase-capella_replication.new_replication
Successfully removed 1 resource instance(s).
```

Please note, this command will only remove the resource from the Terraform State file, but in reality, the resource exists in Capella.

### Now, let's import the resource in Terraform

Command: `terraform import couchbase-capella_replication.new_replication id=<replication_id>,cluster_id=<cluster_id>,project_id=<project_id>,organization_id=<organization_id>`

Sample Output:
```
$ terraform import couchbase-capella_replication.new_replication id=<replication_id>,cluster_id=<cluster_id>,project_id=<project_id>,organization_id=<organization_id>
couchbase-capella_replication.new_replication: Importing from ID "id=<replication_id>,cluster_id=<cluster_id>,project_id=<project_id>,organization_id=<organization_id>"...
couchbase-capella_replication.new_replication: Import prepared!
  Prepared couchbase-capella_replication for import
couchbase-capella_replication.new_replication: Refreshing state... [id=id=<replication_id>,cluster_id=<cluster_id>,project_id=<project_id>,organization_id=<organization_id>]

Import successful!

The resources that were imported are shown above. These resources are now in
your Terraform state and will henceforth be managed by Terraform.
```

Here, we pass the IDs as a single comma-separated string.
The first ID in the string is the replication ID i.e. the ID of the resource that we want to import.
The second ID is the cluster ID i.e. the ID of the source cluster of the replication.
The third ID is the project ID i.e. the ID of the project to which the cluster belongs.
The fourth ID is the organization ID i.e. the ID of the organization to which the project belongs.

After an import:

- `reverse_replication_id` is null. The API returns it only when the replication is created.
- `filter.expressions.skip_restream` is `false`. The API does not return it.

### Let's run a terraform plan to confirm that the import was successful and no resource states were impacted

Command: `terraform plan`

Sample Output:
```
$ terraform plan
couchbase-capella_replication.new_mobile_replication: Refreshing state... [id=<mobile_replication_id>]
couchbase-capella_replication.new_replication: Refreshing state... [id=<replication_id>]

No changes. Your infrastructure matches the configuration.

Terraform has compared your real infrastructure against your configuration
and found no differences, so no changes are needed.
```

## UPDATE
### Update the replication settings by overriding the `replication` variable.

Command: `terraform apply -var 'replication={priority="low",network_usage_limit=100}'`

`priority`, `network_usage_limit`, `mappings` and `filter` are updated in place. For a `twoWay` replication, the change applies to both directions.

- Removing `mappings` replicates all scopes again.
- Removing `filter`, or a part of it, clears that part on the server.

A change to `source_bucket`, `target` or `direction` replaces the replication. When the last replication between two clusters is deleted, Capella waits up to 10 minutes before it creates a new replication between them. So a replacement of the only replication between two clusters can take up to 10 minutes longer.

Sample Output:
```
$ terraform apply -var 'replication={priority="low",network_usage_limit=100}'
couchbase-capella_replication.new_mobile_replication: Refreshing state... [id=<mobile_replication_id>]
couchbase-capella_replication.new_replication: Refreshing state... [id=<replication_id>]

Terraform used the selected providers to generate the following execution
plan. Resource actions are indicated with the following symbols:
  ~ update in-place

Terraform will perform the following actions:

  # couchbase-capella_replication.new_replication will be updated in-place
  ~ resource "couchbase-capella_replication" "new_replication" {
      ~ changes_left           = 0 -> (known after apply)
      + error                  = (known after apply)
        id                     = "<replication_id>"
      ~ network_usage_limit    = 0 -> 100
      ~ priority               = "high" -> "low"
      + reverse_replication_id = (known after apply)
      ~ status                 = "running" -> (known after apply)
        # (13 unchanged attributes hidden)
    }

Plan: 0 to add, 1 to change, 0 to destroy.

Changes to Outputs:
  ~ new_replication        = {
      ~ changes_left           = 0 -> (known after apply)
      + error                  = (known after apply)
        id                     = "<replication_id>"
      ~ network_usage_limit    = 0 -> 100
      ~ priority               = "high" -> "low"
      + reverse_replication_id = (known after apply)
      ~ status                 = "running" -> (known after apply)
        # (14 unchanged attributes hidden)
    }

Do you want to perform these actions?
  Terraform will perform the actions described above.
  Only 'yes' will be accepted to approve.

  Enter a value: yes

couchbase-capella_replication.new_replication: Modifying... [id=<replication_id>]
couchbase-capella_replication.new_replication: Still modifying... [id=<replication_id>, 00m10s elapsed]
couchbase-capella_replication.new_replication: Modifications complete after 12s [id=<replication_id>]

Apply complete! Resources: 0 added, 1 changed, 0 destroyed.

Outputs:

mobile_replication_id = "<mobile_replication_id>"
new_mobile_replication = {
  "audit" = {
    "created_at" = "2026-10-16 02:51:59.671108971 +0000 UTC"
    "created_by" = "apikey-<api_key_id>"
  }
  "changes_left" = 0
  "cluster_id" = "<cluster_id>"
  "component_events_chan_length" = tonumber(null)
  "conflict_logging" = {
    "bucket" = "<log_bucket_id>"
    "collection" = "logs.default"
    "disabled" = false
    "logging_rules" = tomap({
      "inventory" = {
        "bucket" = "<log_bucket_id>"
        "collection" = "logs.inventory"
      }
      "inventory.airline" = {
        "bucket" = tostring(null)
        "collection" = tostring(null)
      }
      "inventory.airport" = null /* object */
    })
    "monitor_duration_in_seconds" = 0
    "pause_threshold" = 0
  }
  "dcp_flow_control_throttle" = tonumber(null)
  "direction" = "oneWay"
  "error" = tostring(null)
  "filter" = null /* object */
  "forward_local_only" = false
  "id" = "<mobile_replication_id>"
  "mappings" = toset(null) /* of object */
  "mobile_sync_mode" = "active"
  "network_usage_limit" = 0
  "organization_id" = "<organization_id>"
  "priority" = "high"
  "project_id" = "<project_id>"
  "reverse_replication_id" = tostring(null)
  "source_bucket" = "<mobile_source_bucket_id>"
  "source_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<mobile_source_bucket_id>"
      "name" = "xdcr_mobile_src"
    }
    "cluster" = {
      "id" = "<cluster_id>"
      "name" = "cluster-a"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
  }
  "status" = "running"
  "target" = {
    "bucket" = "<mobile_target_bucket_id>"
    "cluster" = "<target_cluster_id>"
    "type" = "capella"
  }
  "target_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<mobile_target_bucket_id>"
      "name" = "xdcr_mobile_tgt"
    }
    "cluster" = {
      "id" = "<target_cluster_id>"
      "name" = "cluster-b"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
    "type" = "capella"
  }
}
new_replication = {
  "audit" = {
    "created_at" = "2026-10-16 02:51:52.765112968 +0000 UTC"
    "created_by" = "apikey-<api_key_id>"
  }
  "changes_left" = 0
  "cluster_id" = "<cluster_id>"
  "component_events_chan_length" = tonumber(null)
  "conflict_logging" = null /* object */
  "dcp_flow_control_throttle" = tonumber(null)
  "direction" = "oneWay"
  "error" = tostring(null)
  "filter" = {
    "document_exclude_options" = {
      "binary" = false
      "deletion" = false
      "expiration" = false
      "ttl" = true
    }
    "expressions" = {
      "apply_to_deletions" = false
      "apply_to_expirations" = false
      "reg_ex" = "REGEXP_CONTAINS(META().id, '^airline_')"
      "skip_restream" = false
    }
  }
  "forward_local_only" = false
  "id" = "<replication_id>"
  "mappings" = toset([
    {
      "collections" = toset([
        {
          "source_collection" = "airline"
          "target_collection" = "airline"
        },
        {
          "source_collection" = "airport"
          "target_collection" = "airport"
        },
      ])
      "source_scope" = "inventory"
      "target_scope" = "inventory"
    },
  ])
  "mobile_sync_mode" = "off"
  "network_usage_limit" = 100
  "organization_id" = "<organization_id>"
  "priority" = "low"
  "project_id" = "<project_id>"
  "reverse_replication_id" = tostring(null)
  "source_bucket" = "<source_bucket_id>"
  "source_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<source_bucket_id>"
      "name" = "xdcr_src"
    }
    "cluster" = {
      "id" = "<cluster_id>"
      "name" = "cluster-a"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
  }
  "status" = "running"
  "target" = {
    "bucket" = "<target_bucket_id>"
    "cluster" = "<target_cluster_id>"
    "type" = "capella"
  }
  "target_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<target_bucket_id>"
      "name" = "xdcr_tgt"
    }
    "cluster" = {
      "id" = "<target_cluster_id>"
      "name" = "cluster-b"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
    "type" = "capella"
  }
}
replication_id = "<replication_id>"
```

### Turn off conflict logging by overriding the `conflict_logging_disabled` variable.

Command: `terraform apply -var 'replication={priority="low",network_usage_limit=100}' -var 'conflict_logging_disabled=true'`

The command passes the `replication` value again, so that `new_replication` keeps the settings from the previous step.

The API replaces the whole conflict logging configuration on update, so Terraform sends the whole `conflict_logging` block again. The configuration is kept, but conflicts are not logged. To clear the configuration, remove the `conflict_logging` block.

Sample Output:
```
$ terraform apply -var 'replication={priority="low",network_usage_limit=100}' -var 'conflict_logging_disabled=true'
couchbase-capella_replication.new_mobile_replication: Refreshing state... [id=<mobile_replication_id>]
couchbase-capella_replication.new_replication: Refreshing state... [id=<replication_id>]

Terraform used the selected providers to generate the following execution
plan. Resource actions are indicated with the following symbols:
  ~ update in-place

Terraform will perform the following actions:

  # couchbase-capella_replication.new_mobile_replication will be updated in-place
  ~ resource "couchbase-capella_replication" "new_mobile_replication" {
      ~ changes_left           = 0 -> (known after apply)
      ~ conflict_logging       = {
          ~ disabled                    = false -> true
            # (5 unchanged attributes hidden)
        }
      + error                  = (known after apply)
        id                     = "<mobile_replication_id>"
      + reverse_replication_id = (known after apply)
      ~ status                 = "running" -> (known after apply)
        # (13 unchanged attributes hidden)
    }

Plan: 0 to add, 1 to change, 0 to destroy.

Changes to Outputs:
  ~ new_mobile_replication = {
      ~ changes_left           = 0 -> (known after apply)
      ~ conflict_logging       = {
          ~ disabled                    = false -> true
            # (5 unchanged attributes hidden)
        }
      + error                  = (known after apply)
        id                     = "<mobile_replication_id>"
      + reverse_replication_id = (known after apply)
      ~ status                 = "running" -> (known after apply)
        # (15 unchanged attributes hidden)
    }

Do you want to perform these actions?
  Terraform will perform the actions described above.
  Only 'yes' will be accepted to approve.

  Enter a value: yes

couchbase-capella_replication.new_mobile_replication: Modifying... [id=<mobile_replication_id>]
couchbase-capella_replication.new_mobile_replication: Still modifying... [id=<mobile_replication_id>, 00m10s elapsed]
couchbase-capella_replication.new_mobile_replication: Modifications complete after 14s [id=<mobile_replication_id>]

Apply complete! Resources: 0 added, 1 changed, 0 destroyed.

Outputs:

mobile_replication_id = "<mobile_replication_id>"
new_mobile_replication = {
  "audit" = {
    "created_at" = "2026-10-16 02:51:59.671108971 +0000 UTC"
    "created_by" = "apikey-<api_key_id>"
  }
  "changes_left" = 0
  "cluster_id" = "<cluster_id>"
  "component_events_chan_length" = tonumber(null)
  "conflict_logging" = {
    "bucket" = "<log_bucket_id>"
    "collection" = "logs.default"
    "disabled" = true
    "logging_rules" = tomap({
      "inventory" = {
        "bucket" = "<log_bucket_id>"
        "collection" = "logs.inventory"
      }
      "inventory.airline" = {
        "bucket" = tostring(null)
        "collection" = tostring(null)
      }
      "inventory.airport" = null /* object */
    })
    "monitor_duration_in_seconds" = 0
    "pause_threshold" = 0
  }
  "dcp_flow_control_throttle" = tonumber(null)
  "direction" = "oneWay"
  "error" = tostring(null)
  "filter" = null /* object */
  "forward_local_only" = false
  "id" = "<mobile_replication_id>"
  "mappings" = toset(null) /* of object */
  "mobile_sync_mode" = "active"
  "network_usage_limit" = 0
  "organization_id" = "<organization_id>"
  "priority" = "high"
  "project_id" = "<project_id>"
  "reverse_replication_id" = tostring(null)
  "source_bucket" = "<mobile_source_bucket_id>"
  "source_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<mobile_source_bucket_id>"
      "name" = "xdcr_mobile_src"
    }
    "cluster" = {
      "id" = "<cluster_id>"
      "name" = "cluster-a"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
  }
  "status" = "running"
  "target" = {
    "bucket" = "<mobile_target_bucket_id>"
    "cluster" = "<target_cluster_id>"
    "type" = "capella"
  }
  "target_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<mobile_target_bucket_id>"
      "name" = "xdcr_mobile_tgt"
    }
    "cluster" = {
      "id" = "<target_cluster_id>"
      "name" = "cluster-b"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
    "type" = "capella"
  }
}
new_replication = {
  "audit" = {
    "created_at" = "2026-10-16 02:51:52.765112968 +0000 UTC"
    "created_by" = "apikey-<api_key_id>"
  }
  "changes_left" = 0
  "cluster_id" = "<cluster_id>"
  "component_events_chan_length" = tonumber(null)
  "conflict_logging" = null /* object */
  "dcp_flow_control_throttle" = tonumber(null)
  "direction" = "oneWay"
  "error" = tostring(null)
  "filter" = {
    "document_exclude_options" = {
      "binary" = false
      "deletion" = false
      "expiration" = false
      "ttl" = true
    }
    "expressions" = {
      "apply_to_deletions" = false
      "apply_to_expirations" = false
      "reg_ex" = "REGEXP_CONTAINS(META().id, '^airline_')"
      "skip_restream" = false
    }
  }
  "forward_local_only" = false
  "id" = "<replication_id>"
  "mappings" = toset([
    {
      "collections" = toset([
        {
          "source_collection" = "airline"
          "target_collection" = "airline"
        },
        {
          "source_collection" = "airport"
          "target_collection" = "airport"
        },
      ])
      "source_scope" = "inventory"
      "target_scope" = "inventory"
    },
  ])
  "mobile_sync_mode" = "off"
  "network_usage_limit" = 100
  "organization_id" = "<organization_id>"
  "priority" = "low"
  "project_id" = "<project_id>"
  "reverse_replication_id" = tostring(null)
  "source_bucket" = "<source_bucket_id>"
  "source_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<source_bucket_id>"
      "name" = "xdcr_src"
    }
    "cluster" = {
      "id" = "<cluster_id>"
      "name" = "cluster-a"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
  }
  "status" = "running"
  "target" = {
    "bucket" = "<target_bucket_id>"
    "cluster" = "<target_cluster_id>"
    "type" = "capella"
  }
  "target_details" = {
    "bucket" = {
      "conflict_resolution_type" = "seqno"
      "id" = "<target_bucket_id>"
      "name" = "xdcr_tgt"
    }
    "cluster" = {
      "id" = "<target_cluster_id>"
      "name" = "cluster-b"
    }
    "project" = {
      "id" = "<project_id>"
      "name" = "my-project"
    }
    "type" = "capella"
  }
}
replication_id = "<replication_id>"
```

## DESTROY
### Finally, destroy the resources created by Terraform

Command: `terraform destroy`

For a `twoWay` replication, one delete removes both directions.

Sample Output:
```
$ terraform destroy
couchbase-capella_replication.new_mobile_replication: Refreshing state... [id=<mobile_replication_id>]
couchbase-capella_replication.new_replication: Refreshing state... [id=<replication_id>]

Terraform used the selected providers to generate the following execution
plan. Resource actions are indicated with the following symbols:
  - destroy

Terraform will perform the following actions:

  # couchbase-capella_replication.new_mobile_replication will be destroyed
  - resource "couchbase-capella_replication" "new_mobile_replication" {
      - audit               = {
          - created_at = "2026-10-16 02:51:59.671108971 +0000 UTC" -> null
          - created_by = "apikey-<api_key_id>" -> null
        } -> null
      - changes_left        = 0 -> null
      - cluster_id          = "<cluster_id>" -> null
      - conflict_logging    = {
          - bucket                      = "<log_bucket_id>" -> null
          - collection                  = "logs.default" -> null
          - disabled                    = true -> null
          - logging_rules               = {
              - "inventory" = {
                  - bucket     = "<log_bucket_id>" -> null
                  - collection = "logs.inventory" -> null
                },
              - "inventory.airline" = {},
                # (1 unchanged element hidden)
            } -> null
          - monitor_duration_in_seconds = 0 -> null
          - pause_threshold             = 0 -> null
        } -> null
      - direction           = "oneWay" -> null
      - forward_local_only  = false -> null
      - id                  = "<mobile_replication_id>" -> null
      - mobile_sync_mode    = "active" -> null
      - network_usage_limit = 0 -> null
      - organization_id     = "<organization_id>" -> null
      - priority            = "high" -> null
      - project_id          = "<project_id>" -> null
      - source_bucket       = "<mobile_source_bucket_id>" -> null
      - source_details      = {
          - bucket  = {
              - conflict_resolution_type = "seqno" -> null
              - id                       = "<mobile_source_bucket_id>" -> null
              - name                     = "xdcr_mobile_src" -> null
            } -> null
          - cluster = {
              - id   = "<cluster_id>" -> null
              - name = "cluster-a" -> null
            } -> null
          - project = {
              - id   = "<project_id>" -> null
              - name = "my-project" -> null
            } -> null
        } -> null
      - status              = "running" -> null
      - target              = {
          - bucket  = "<mobile_target_bucket_id>" -> null
          - cluster = "<target_cluster_id>" -> null
          - type    = "capella" -> null
        } -> null
      - target_details      = {
          - bucket  = {
              - conflict_resolution_type = "seqno" -> null
              - id                       = "<mobile_target_bucket_id>" -> null
              - name                     = "xdcr_mobile_tgt" -> null
            } -> null
          - cluster = {
              - id   = "<target_cluster_id>" -> null
              - name = "cluster-b" -> null
            } -> null
          - project = {
              - id   = "<project_id>" -> null
              - name = "my-project" -> null
            } -> null
          - type    = "capella" -> null
        } -> null
    }

  # couchbase-capella_replication.new_replication will be destroyed
  - resource "couchbase-capella_replication" "new_replication" {
      - audit               = {
          - created_at = "2026-10-16 02:51:52.765112968 +0000 UTC" -> null
          - created_by = "apikey-<api_key_id>" -> null
        } -> null
      - changes_left        = 0 -> null
      - cluster_id          = "<cluster_id>" -> null
      - direction           = "oneWay" -> null
      - filter              = {
          - document_exclude_options = {
              - binary     = false -> null
              - deletion   = false -> null
              - expiration = false -> null
              - ttl        = true -> null
            } -> null
          - expressions              = {
              - apply_to_deletions   = false -> null
              - apply_to_expirations = false -> null
              - reg_ex               = "REGEXP_CONTAINS(META().id, '^airline_')" -> null
              - skip_restream        = false -> null
            } -> null
        } -> null
      - forward_local_only  = false -> null
      - id                  = "<replication_id>" -> null
      - mappings            = [
          - {
              - collections  = [
                  - {
                      - source_collection = "airline" -> null
                      - target_collection = "airline" -> null
                    },
                  - {
                      - source_collection = "airport" -> null
                      - target_collection = "airport" -> null
                    },
                ] -> null
              - source_scope = "inventory" -> null
              - target_scope = "inventory" -> null
            },
        ] -> null
      - mobile_sync_mode    = "off" -> null
      - network_usage_limit = 100 -> null
      - organization_id     = "<organization_id>" -> null
      - priority            = "low" -> null
      - project_id          = "<project_id>" -> null
      - source_bucket       = "<source_bucket_id>" -> null
      - source_details      = {
          - bucket  = {
              - conflict_resolution_type = "seqno" -> null
              - id                       = "<source_bucket_id>" -> null
              - name                     = "xdcr_src" -> null
            } -> null
          - cluster = {
              - id   = "<cluster_id>" -> null
              - name = "cluster-a" -> null
            } -> null
          - project = {
              - id   = "<project_id>" -> null
              - name = "my-project" -> null
            } -> null
        } -> null
      - status              = "running" -> null
      - target              = {
          - bucket  = "<target_bucket_id>" -> null
          - cluster = "<target_cluster_id>" -> null
          - type    = "capella" -> null
        } -> null
      - target_details      = {
          - bucket  = {
              - conflict_resolution_type = "seqno" -> null
              - id                       = "<target_bucket_id>" -> null
              - name                     = "xdcr_tgt" -> null
            } -> null
          - cluster = {
              - id   = "<target_cluster_id>" -> null
              - name = "cluster-b" -> null
            } -> null
          - project = {
              - id   = "<project_id>" -> null
              - name = "my-project" -> null
            } -> null
          - type    = "capella" -> null
        } -> null
    }

Plan: 0 to add, 0 to change, 2 to destroy.

Changes to Outputs:
  - mobile_replication_id  = "<mobile_replication_id>" -> null
  - new_mobile_replication = {
      - audit                  = {
          - created_at = "2026-10-16 02:51:59.671108971 +0000 UTC"
          - created_by = "apikey-<api_key_id>"
        }
      - changes_left           = 0
      - cluster_id             = "<cluster_id>"
      - conflict_logging       = {
          - bucket                      = "<log_bucket_id>"
          - collection                  = "logs.default"
          - disabled                    = true
          - logging_rules               = {
              - inventory           = {
                  - bucket     = "<log_bucket_id>"
                  - collection = "logs.inventory"
                }
              - "inventory.airline" = {
                  - bucket     = null
                  - collection = null
                }
              - "inventory.airport" = null
            }
          - monitor_duration_in_seconds = 0
          - pause_threshold             = 0
        }
      - direction              = "oneWay"
      - error                  = null
      - filter                 = null
      - forward_local_only     = false
      - id                     = "<mobile_replication_id>"
      - mappings               = null
      - mobile_sync_mode       = "active"
      - network_usage_limit    = 0
      - organization_id        = "<organization_id>"
      - priority               = "high"
      - project_id             = "<project_id>"
      - reverse_replication_id = null
      - source_bucket          = "<mobile_source_bucket_id>"
      - source_details         = {
          - bucket  = {
              - conflict_resolution_type = "seqno"
              - id                       = "<mobile_source_bucket_id>"
              - name                     = "xdcr_mobile_src"
            }
          - cluster = {
              - id   = "<cluster_id>"
              - name = "cluster-a"
            }
          - project = {
              - id   = "<project_id>"
              - name = "my-project"
            }
        }
      - status                 = "running"
      - target                 = {
          - bucket  = "<mobile_target_bucket_id>"
          - cluster = "<target_cluster_id>"
          - type    = "capella"
        }
      - target_details         = {
          - bucket  = {
              - conflict_resolution_type = "seqno"
              - id                       = "<mobile_target_bucket_id>"
              - name                     = "xdcr_mobile_tgt"
            }
          - cluster = {
              - id   = "<target_cluster_id>"
              - name = "cluster-b"
            }
          - project = {
              - id   = "<project_id>"
              - name = "my-project"
            }
          - type    = "capella"
        }
    } -> null
  - new_replication        = {
      - audit                  = {
          - created_at = "2026-10-16 02:51:52.765112968 +0000 UTC"
          - created_by = "apikey-<api_key_id>"
        }
      - changes_left           = 0
      - cluster_id             = "<cluster_id>"
      - conflict_logging       = null
      - direction              = "oneWay"
      - error                  = null
      - filter                 = {
          - document_exclude_options = {
              - binary     = false
              - deletion   = false
              - expiration = false
              - ttl        = true
            }
          - expressions              = {
              - apply_to_deletions   = false
              - apply_to_expirations = false
              - reg_ex               = "REGEXP_CONTAINS(META().id, '^airline_')"
              - skip_restream        = false
            }
        }
      - forward_local_only     = false
      - id                     = "<replication_id>"
      - mappings               = [
          - {
              - collections  = [
                  - {
                      - source_collection = "airline"
                      - target_collection = "airline"
                    },
                  - {
                      - source_collection = "airport"
                      - target_collection = "airport"
                    },
                ]
              - source_scope = "inventory"
              - target_scope = "inventory"
            },
        ]
      - mobile_sync_mode       = "off"
      - network_usage_limit    = 100
      - organization_id        = "<organization_id>"
      - priority               = "low"
      - project_id             = "<project_id>"
      - reverse_replication_id = null
      - source_bucket          = "<source_bucket_id>"
      - source_details         = {
          - bucket  = {
              - conflict_resolution_type = "seqno"
              - id                       = "<source_bucket_id>"
              - name                     = "xdcr_src"
            }
          - cluster = {
              - id   = "<cluster_id>"
              - name = "cluster-a"
            }
          - project = {
              - id   = "<project_id>"
              - name = "my-project"
            }
        }
      - status                 = "running"
      - target                 = {
          - bucket  = "<target_bucket_id>"
          - cluster = "<target_cluster_id>"
          - type    = "capella"
        }
      - target_details         = {
          - bucket  = {
              - conflict_resolution_type = "seqno"
              - id                       = "<target_bucket_id>"
              - name                     = "xdcr_tgt"
            }
          - cluster = {
              - id   = "<target_cluster_id>"
              - name = "cluster-b"
            }
          - project = {
              - id   = "<project_id>"
              - name = "my-project"
            }
          - type    = "capella"
        }
    } -> null
  - replication_id         = "<replication_id>" -> null

Do you really want to destroy all resources?
  Terraform will destroy all your managed infrastructure, as shown above.
  There is no undo. Only 'yes' will be accepted to confirm.

  Enter a value: yes

couchbase-capella_replication.new_mobile_replication: Destroying... [id=<mobile_replication_id>]
couchbase-capella_replication.new_replication: Destroying... [id=<replication_id>]
couchbase-capella_replication.new_replication: Still destroying... [id=<replication_id>, 00m10s elapsed]
couchbase-capella_replication.new_mobile_replication: Still destroying... [id=<mobile_replication_id>, 00m10s elapsed]
couchbase-capella_replication.new_replication: Destruction complete after 18s
couchbase-capella_replication.new_mobile_replication: Still destroying... [id=<mobile_replication_id>, 00m20s elapsed]
couchbase-capella_replication.new_mobile_replication: Still destroying... [id=<mobile_replication_id>, 00m30s elapsed]
couchbase-capella_replication.new_mobile_replication: Destruction complete after 38s

Destroy complete! Resources: 2 destroyed.
```
