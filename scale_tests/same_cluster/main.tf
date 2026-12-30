locals {
  prefix = "tfsc-${var.run_id}"

  buckets = {
    for i in range(var.bucket_count) : format("b%02d", i + 1) => "${local.prefix}-b${format("%02d", i + 1)}"
  }

  collections = merge([
    for key in keys(local.buckets) : {
      for i in range(var.collections_per_bucket) :
      "${key}-c${format("%02d", i + 1)}" => { bucket = key, name = format("c%02d", i + 1) }
    }
  ]...)

  # Indexes are spread over the collections, and credentials over the buckets.
  indexes = {
    for i in range(var.index_count) :
    format("i%03d", i + 1) => local.collections[keys(local.collections)[i % length(local.collections)]]
  }
  credentials = {
    for i in range(var.credential_count) :
    format("u%03d", i + 1) => keys(local.buckets)[i % length(local.buckets)]
  }

  # Each function listens to its own bucket.
  function_buckets = slice(keys(local.buckets), 0, var.function_count)

  # Each endpoint gets its own bucket, so endpoints never compete for the same
  # collection and any failure comes from the load.
  endpoint_buckets = slice(keys(local.buckets), 0, var.app_service_id == null ? 0 : var.endpoint_count)
}

resource "couchbase-capella_bucket" "stress" {
  for_each = local.buckets

  organization_id         = var.organization_id
  project_id              = var.project_id
  cluster_id              = var.cluster_id
  name                    = each.value
  storage_backend         = var.storage_backend
  memory_allocation_in_mb = var.bucket_memory_mb
  replicas                = var.bucket_replicas

  # Changed by the update phase.
  time_to_live_in_seconds = var.updated ? 86400 : 0
}

resource "couchbase-capella_scope" "stress" {
  for_each = couchbase-capella_bucket.stress

  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  bucket_id       = each.value.id
  scope_name      = "stress"
}

resource "couchbase-capella_collection" "stress" {
  for_each = local.collections

  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  bucket_id       = couchbase-capella_bucket.stress[each.value.bucket].id
  scope_name      = couchbase-capella_scope.stress[each.value.bucket].scope_name
  collection_name = each.value.name
}

resource "couchbase-capella_app_endpoint" "stress" {
  for_each = toset(local.endpoint_buckets)

  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  app_service_id  = var.app_service_id
  bucket          = couchbase-capella_bucket.stress[each.value].name
  name            = "${local.prefix}-e${each.value}"

  scopes = {
    "_default" = {
      collections = {
        "_default" = {}
      }
    }
  }

  # Changed by the update phase.
  delta_sync_enabled = var.updated
}

resource "couchbase-capella_database_credential" "stress" {
  for_each = local.credentials

  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  name            = "${local.prefix}-${each.key}"

  access = [
    {
      # Changed by the update phase.
      privileges = var.updated ? ["data_reader", "data_writer"] : ["data_reader"]
      resources = {
        buckets = [{ name = couchbase-capella_bucket.stress[each.value].name }]
      }
    }
  ]
}

# Not changed by the update phase: the provider can only change an index's replica
# count, which needs spare index nodes.
resource "couchbase-capella_query_indexes" "stress" {
  for_each = local.indexes

  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  bucket_name     = couchbase-capella_bucket.stress[each.value.bucket].name
  scope_name      = couchbase-capella_scope.stress[each.value.bucket].scope_name
  collection_name = couchbase-capella_collection.stress["${each.value.bucket}-${each.value.name}"].collection_name
  index_name      = "stress_${each.key}"
  index_keys      = ["f1"]

  with = {
    defer_build = false
  }
}

resource "couchbase-capella_eventing_function" "stress" {
  for_each = toset(local.function_buckets)

  organization_id = var.organization_id
  project_id      = var.project_id
  cluster_id      = var.cluster_id
  name            = "${local.prefix}-f${each.value}"
  code            = <<-EOT
    function OnUpdate(doc, meta) {
      log("updated", meta.id);
    }
  EOT

  # The update phase undeploys the function and changes it, because a deployed
  # function cannot be edited.
  state = var.deploy_functions && !var.updated ? "deployed" : "undeployed"

  settings = {
    worker_count   = 1
    script_timeout = var.updated ? 90 : 60
  }

  event_source = {
    bucket     = couchbase-capella_bucket.stress[each.value].name
    scope      = couchbase-capella_scope.stress[each.value].scope_name
    collection = couchbase-capella_collection.stress["${each.value}-c01"].collection_name
  }

  event_metadata_storage = {
    bucket     = couchbase-capella_bucket.stress[each.value].name
    scope      = couchbase-capella_scope.stress[each.value].scope_name
    collection = couchbase-capella_collection.stress["${each.value}-c02"].collection_name
  }
}
