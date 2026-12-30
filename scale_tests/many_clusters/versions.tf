terraform {
  required_version = ">= 1.5.0"

  required_providers {
    couchbase-capella = {
      source = "couchbasecloud/couchbase-capella"
    }
  }
}

# The host and token come from CAPELLA_HOST and CAPELLA_AUTHENTICATION_TOKEN, so
# neither is written to the plan file, the state or the benchmark results.
provider "couchbase-capella" {}
