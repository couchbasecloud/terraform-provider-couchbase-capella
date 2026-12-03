package acceptance_tests

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"testing"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
)

// this is the entry point for acceptance tests.
// it setups a common project, cluster and app service.
// once acceptance tests are completed, these resources are destroyed.
func TestMain(m *testing.M) {
	if err := getEnvVars(); err != nil {
		log.Print(err)
		os.Exit(1)
	}

	// The server_version default is injected from globalServerVersion so HCL that
	// references var.server_version resolves to the same version the API-created
	// fixture clusters use. Terraform also reads TF_VAR_server_version directly
	// when it is set, which yields the same value.
	globalProviderBlock = fmt.Sprintf(`
variable "host" {
  description = "The globalHost URL of Couchbase Cloud."
}

variable "auth_token" {
  description = "Authentication API Key"
  sensitive   = true
}

variable "server_version" {
  description = "Couchbase Server version for clusters created by acceptance tests."
  type        = string
  default     = %q
}

provider "couchbase-capella" {
  host                 = var.host
  authentication_token = var.auth_token
}
`, globalServerVersion)

	var code int
	ctx := context.Background()
	client := api.NewClient(timeout)
	globalClient = client

	err := setup(ctx, client)
	if err != nil {
		log.Print(err)
		code = 1
	} else {
		code = m.Run()
	}

	if err = cleanup(ctx, client); err != nil {
		log.Print(err)
		code = 1
	}

	os.Exit(code)
}

func setup(ctx context.Context, client *api.Client) error {
	// Create project only if not provided via env var
	if globalProjectId == "" {
		created, err := createProject(ctx, client)
		if err != nil {
			return err
		}
		globalProjectCreated = created
	} else {
		log.Printf("Using existing project: %s", globalProjectId)
	}

	// Create cluster only if not provided via env var
	if globalClusterId == "" {
		if err := createCluster(ctx, client); err != nil {
			// Only fall back to findClusterByName on 5xx (AV-129960): the backend
			// sometimes returns 500 while still creating the cluster.
			var apiErr *api.Error
			if !errors.As(err, &apiErr) || apiErr.HttpStatusCode < 500 {
				return err
			}
			id, findErr := findClusterByName(ctx, client, globalClusterName)
			if findErr != nil || id == "" {
				return err
			}
			log.Printf("createCluster returned 5xx but cluster was found; adopting %s", id)
			globalClusterId = id
		} else {
			globalClusterCreated = true
		}
		if err := clusterWait(ctx, client, false); err != nil {
			return err
		}
	} else {
		log.Printf("Using existing cluster: %s", globalClusterId)
	}

	if err := resolveBucket(ctx, client); err != nil {
		return err
	}

	if err := resolveMetadataBucket(ctx, client); err != nil {
		return err
	}

	// Bucket creation triggers a cluster rebalance; wait for the cluster to
	// return to Healthy before creating dependent resources, otherwise
	// createAppService races and fails with 412 "cluster is rebalancing".
	// No-op when the bucket was pre-existing (cluster already Healthy).
	if err := clusterWait(ctx, client, false); err != nil {
		return err
	}

	// The data-management cluster is provisioned lazily by ensureDMCluster()
	// from the first data_management_* test that runs, so non-DM runs skip it.

	// The app service and app endpoint are the last things set up here, so runs
	// that don't need them (e.g. private endpoint tests) can skip the slow
	// provisioning entirely via ACC_SKIP_APP_SERVICE and return early.
	if globalSkipAppService {
		log.Print("ACC_SKIP_APP_SERVICE set; skipping app service and app endpoint setup")
		return nil
	}

	// Create app service only if not provided via env var
	if globalAppServiceId == "" {
		if err := createAppService(ctx, client); err != nil {
			return err
		}
		globalAppServiceCreated = true
		if err := appServiceWait(ctx, client, false); err != nil {
			return err
		}
	} else {
		log.Printf("Using existing app service: %s", globalAppServiceId)
	}

	appEndpointCreated, err := createAppEndpoint(ctx, client, globalAppEndpointName, globalBucketName)
	if err != nil {
		return err
	}
	globalAppEndpointCreated = appEndpointCreated
	if err := appEndpointWait(ctx, client, globalAppEndpointName); err != nil {
		return err
	}

	return nil
}

// cleanup tears down the shared fixtures. It is best effort: a failed step is
// logged and the remaining steps still run, so one stuck resource does not leak
// everything after it (AV-154699). A wait only runs when its delete succeeded.
func cleanup(ctx context.Context, client *api.Client) error {
	var errs []error
	try := func(step string, fn func() error) bool {
		if err := fn(); err != nil {
			log.Printf("cleanup: %s: %v", step, err)
			errs = append(errs, fmt.Errorf("%s: %w", step, err))
			return false
		}
		return true
	}

	try("app endpoint test environment", func() error { return cleanupAppEndpointTestEnvironment(ctx, client) })

	if globalAppEndpointCreated {
		try("fixture app endpoint", func() error { return deleteFixtureEndpoint(ctx, client, globalAppEndpointName) })
	}

	if globalAppServiceCreated {
		if try("app service", func() error { return destroyAppService(ctx, client) }) {
			try("wait app service destroyed", func() error { return appServiceWait(ctx, client, true) })
		}
	}

	if replicationAnchorCreated {
		try("replication anchor", func() error { return destroyReplicationAnchor(ctx, client) })
	}

	if dmBucketCreated {
		try("data migration bucket", func() error { return destroyDMBucket(ctx, client) })
	}

	if dmClusterCreated {
		if try("data migration cluster", func() error { return destroyDMCluster(ctx, client) }) {
			try("wait data migration cluster destroyed", func() error { return dmClusterWait(ctx, client, true) })
		}
	}

	if globalClusterCreated {
		if try("cluster", func() error { return destroyCluster(ctx, client) }) {
			try("wait cluster destroyed", func() error { return clusterWait(ctx, client, true) })
		}
	}

	// Destroy snapshot cluster only if ensureSnapshotCluster() created one.
	try("snapshot cluster", func() error { return destroySnapshotClusterIfCreated(ctx, client) })

	// Attempted even after earlier failures: Capella rejects deleting a project
	// that still holds clusters, but if they did go away the project should too.
	if globalProjectCreated {
		try("project", func() error { return destroyProject(ctx, client) })
	}

	return errors.Join(errs...)
}
