package acceptance_tests

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/appservice"
	clusterapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster"
)

// runTag, from TF_ACC_RUN_TAG, is appended to the names of the clusters and app
// services a CI run creates (for example "pr955_r48314671125"). Runs from
// different PRs share one project, so the tag keeps them from adopting each
// other's fixtures by name and lets a sweep find what one run or one PR left
// behind (AV-154699). It is empty outside CI, which keeps the plain names.
var runTag = os.Getenv("TF_ACC_RUN_TAG")

// sweepNamePrefix is required of every name a sweep deletes, whatever the
// pattern, so a loose pattern cannot reach resources the suite did not create.
const sweepNamePrefix = "tf_acc_"

func withRunTag(name string) string {
	if runTag == "" {
		return name
	}
	return name + "_" + runTag
}

// sweep deletes the app services and clusters in globalProjectId whose names
// start with tf_acc_ and match pattern. It is for runs that were cancelled or
// timed out before TestMain's cleanup ran. App services go first because
// Capella will not delete a cluster that still has one. Cluster deletes are not
// waited for: Capella finishes them on its own.
func sweep(ctx context.Context, client *api.Client, pattern string) error {
	if globalProjectId == "" {
		return errors.New("sweep: TF_VAR_project_id must be set")
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("sweep: bad pattern %q: %w", pattern, err)
	}
	matches := func(name string) bool {
		return strings.HasPrefix(name, sweepNamePrefix) && re.MatchString(name)
	}

	var b bestEffort

	appServicesURL := fmt.Sprintf("%s/v4/organizations/%s/appservices", globalHost, globalOrgId)
	listAppServices := func() ([]appservice.GetAppServiceResponse, error) {
		cfg := api.EndpointCfg{Url: appServicesURL, Method: http.MethodGet, SuccessStatus: http.StatusOK}
		all, err := api.GetPaginated[[]appservice.GetAppServiceResponse](ctx, client, globalToken, cfg, api.SortById)
		if err != nil {
			return nil, err
		}
		var mine []appservice.GetAppServiceResponse
		for _, a := range all {
			if a.ProjectId == globalProjectId && matches(a.Name) {
				mine = append(mine, a)
			}
		}
		return mine, nil
	}

	appServices, err := listAppServices()
	b.try("list app services", func() error { return err })
	for _, a := range appServices {
		b.try("delete app service "+a.Name, func() error {
			url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s",
				globalHost, globalOrgId, globalProjectId, a.ClusterId, a.Id)
			return ignoreNotFound(deleteResource(ctx, client, url))
		})
	}
	if len(appServices) > 0 {
		b.try("wait app services deleted", func() error {
			return pollUntil(ctx, 20*time.Minute, func() (bool, error) {
				left, err := listAppServices()
				return len(left) == 0, err
			})
		})
	}

	clustersURL := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters", globalHost, globalOrgId, globalProjectId)
	cfg := api.EndpointCfg{Url: clustersURL, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	clusters, err := api.GetPaginated[[]clusterapi.GetClusterResponse](ctx, client, globalToken, cfg, api.SortById)
	b.try("list clusters", func() error { return err })
	for _, c := range clusters {
		if !matches(c.Name) {
			continue
		}
		b.try("delete cluster "+c.Name, func() error {
			return ignoreNotFound(deleteResource(ctx, client, clustersURL+"/"+c.Id.String()))
		})
	}

	return b.err()
}

func deleteResource(ctx context.Context, client *api.Client, url string) error {
	cfg := api.EndpointCfg{Url: url, Method: http.MethodDelete, SuccessStatus: http.StatusAccepted}
	_, err := client.ExecuteWithRetry(ctx, cfg, nil, globalToken, nil)
	return err
}

func ignoreNotFound(err error) error {
	if err == nil {
		return nil
	}
	if notFound, _ := api.CheckResourceNotFoundError(err); notFound {
		return nil
	}
	return err
}

func pollUntil(ctx context.Context, limit time.Duration, done func() (bool, error)) error {
	deadline := time.Now().Add(limit)
	for {
		ok, err := done()
		if err == nil && ok {
			return nil
		}
		if time.Now().After(deadline) {
			if err == nil {
				err = errors.New("timed out")
			}
			return err
		}
		log.Printf("sweep: waiting for deletes to finish")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Second):
		}
	}
}
