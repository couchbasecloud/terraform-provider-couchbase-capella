resource "couchbase-capella_replication" "new_replication" {
  organization_id = "ffffffff-aaaa-1414-eeee-000000000000"
  project_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  cluster_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  source_bucket   = "dHJhdmVsLXNhbXBsZQ=="

  target = {
    cluster = "aaaaaaaa-bbbb-1414-eeee-000000000000"
    bucket  = "dHJhdmVsLXNhbXBsZQ=="
  }

  direction           = "oneWay"
  priority            = "high"
  network_usage_limit = 0

  mappings = [
    {
      source_scope = "inventory"
      target_scope = "inventory"
      collections = [
        { source_collection = "airline", target_collection = "airline" },
      ]
    },
  ]

  filter = {
    document_exclude_options = {
      deletion = false
      ttl      = true
    }
    expressions = {
      reg_ex = "REGEXP_CONTAINS(META().id, '^airline_')"
    }
  }
}

# Mobile sync mode and conflict logging. Both need cross cluster versioning on the source and
# target buckets. A create with mobile_sync_mode = "active" turns cross cluster versioning on.
# Conflict logging needs Couchbase Server 8.0 or later.
resource "couchbase-capella_replication" "mobile_replication" {
  organization_id = "ffffffff-aaaa-1414-eeee-000000000000"
  project_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  cluster_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  source_bucket   = "dHJhdmVsLXNhbXBsZQ=="

  target = {
    cluster = "aaaaaaaa-bbbb-1414-eeee-000000000000"
    bucket  = "dHJhdmVsLXNhbXBsZQ=="
  }

  mobile_sync_mode = "active"

  # pause_threshold and monitor_duration_in_seconds pause the replication when conflicts arrive too
  # fast. They need Couchbase Server 8.0.3 or later. Set both, or neither.
  conflict_logging = {
    disabled                    = false
    bucket                      = "Y29uZmxpY3Rsb2dz"
    collection                  = "logs.default"
    pause_threshold             = 1000
    monitor_duration_in_seconds = 60

    logging_rules = {
      "inventory"       = { bucket = "Y29uZmxpY3Rsb2dz", collection = "logs.inventory" } # log to this target
      "sales"           = {}                                                             # log to the default
      "agents.partners" = null                                                           # do not log
    }
  }
}

# Forward local only sends only the changes made on the source bucket. Use it only in a full mesh of
# active-active replications with the same filters on every replication, or the buckets in the topology
# can become inconsistent. It needs Couchbase Server 8.0.3 or later on the source cluster, and on the
# target cluster of a twoWay replication, and cross cluster versioning on both buckets, which the create
# does not turn on. It cannot be used with mobile_sync_mode = "active".
resource "couchbase-capella_replication" "forward_local_only_replication" {
  organization_id = "ffffffff-aaaa-1414-eeee-000000000000"
  project_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  cluster_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  source_bucket   = "dHJhdmVsLXNhbXBsZQ=="

  target = {
    cluster = "aaaaaaaa-bbbb-1414-eeee-000000000000"
    bucket  = "dHJhdmVsLXNhbXBsZQ=="
  }

  direction          = "twoWay"
  forward_local_only = true
}

# The key expression also applies to deletions and expirations, so only those of documents whose key
# starts with "airline_" are replicated. Each flag needs its document exclude option set to true, and
# Couchbase Server 7.6.10 or a later 7.6 release, or 8.0.1 or later, on the source cluster and on the
# target cluster of a twoWay replication. An older cluster gets a 412 error at apply.
resource "couchbase-capella_replication" "key_filter_replication" {
  organization_id = "ffffffff-aaaa-1414-eeee-000000000000"
  project_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  cluster_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  source_bucket   = "dHJhdmVsLXNhbXBsZQ=="

  target = {
    cluster = "aaaaaaaa-bbbb-1414-eeee-000000000000"
    bucket  = "dHJhdmVsLXNhbXBsZQ=="
  }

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
}

# The memory throttler settings lower the memory the replication uses, at the cost of throughput. They need
# Couchbase Server 8.5 or later on the source cluster, and on the target cluster of a twoWay replication.
resource "couchbase-capella_replication" "memory_throttled_replication" {
  organization_id = "ffffffff-aaaa-1414-eeee-000000000000"
  project_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  cluster_id      = "ffffffff-aaaa-1414-eeee-000000000000"
  source_bucket   = "dHJhdmVsLXNhbXBsZQ=="

  target = {
    cluster = "aaaaaaaa-bbbb-1414-eeee-000000000000"
    bucket  = "dHJhdmVsLXNhbXBsZQ=="
  }

  dcp_flow_control_throttle    = 50
  component_events_chan_length = 5000
}
