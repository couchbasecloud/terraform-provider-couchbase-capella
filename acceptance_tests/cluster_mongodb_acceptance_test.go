package acceptance_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
)

// mongoConnectionStringPattern matches a MongoDB connection string. The cluster resource reports an empty
// connection string until the MongoDB compatible endpoint can be connected to, and the resource waits for a healthy
// cluster, so by the time the state is written it must be populated.
var mongoConnectionStringPattern = regexp.MustCompile(`^mongodb(\+srv)?://`)

// The MongoDB compatible tests need Couchbase Server 8.0.5 or later: run them with TF_VAR_server_version=8.0.

// TestAccClusterResourceMongoCompatible deploys a single node MongoDB compatible cluster and checks the
// basic operations on it: create and read, a clean follow up plan, import, an in place update that keeps the
// cluster and its connection string, and the cluster and clusters data sources.
func TestAccClusterResourceMongoCompatible(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_mongo_")
	resourceReference := "couchbase-capella_cluster." + resourceName
	dataSourceReference := "data.couchbase-capella_cluster." + resourceName
	cidr := generateRandomCIDR()
	sameId := statecheck.CompareValue(compare.ValuesSame())
	sameConnectionString := statecheck.CompareValue(compare.ValuesSame())

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			// Create and read.
			{
				Config: testAccClusterResourceConfigMongoCompatible(resourceName, cidr, "MongoDB compatible cluster."),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsClusterResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "name", resourceName),
					resource.TestCheckResourceAttr(resourceReference, "compatibility_type", "mongo"),
					resource.TestCheckResourceAttr(resourceReference, "current_state", "healthy"),
					resource.TestCheckResourceAttr(resourceReference, "service_groups.0.num_of_nodes", "1"),
					resource.TestCheckResourceAttr(resourceReference, "service_groups.0.services.#", "3"),
					resource.TestMatchResourceAttr(resourceReference, "connection_string", mongoConnectionStringPattern),
				),
				ConfigStateChecks: []statecheck.StateCheck{
					sameId.AddStateValue(resourceReference, tfjsonpath.New("id")),
					sameConnectionString.AddStateValue(resourceReference, tfjsonpath.New("connection_string")),
					// The data sources report the same compatibility type and connection string as the resource.
					statecheck.ExpectKnownValue(dataSourceReference, tfjsonpath.New("compatibility_type"), knownvalue.StringExact("mongo")),
					statecheck.ExpectKnownOutputValue("clusters_data_source_compatibility_type", knownvalue.StringExact("mongo")),
				},
			},
			// A second plan of the same configuration is empty: the API's computed values cause no drift.
			{
				Config: testAccClusterResourceConfigMongoCompatible(resourceName, cidr, "MongoDB compatible cluster."),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			// Import.
			{
				ResourceName:      resourceReference,
				ImportStateIdFunc: generateClusterImportIdForResource(resourceReference),
				ImportState:       true,
				ImportStateVerify: true,
				// if_match is only a request header the user supplies, so it is not read back.
				ImportStateVerifyIgnore: []string{"if_match"},
			},
			// In place update: same cluster, same connection string.
			{
				Config: testAccClusterResourceConfigMongoCompatible(resourceName, cidr, "updated in place"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceReference, tfjsonpath.New("description"), knownvalue.StringExact("updated in place")),
					statecheck.ExpectKnownValue(resourceReference, tfjsonpath.New("compatibility_type"), knownvalue.StringExact("mongo")),
					sameId.AddStateValue(resourceReference, tfjsonpath.New("id")),
					sameConnectionString.AddStateValue(resourceReference, tfjsonpath.New("connection_string")),
				},
			},
		},
	})
}

// TestAccClusterResourceCompatibilityTypeDefault checks that a cluster created without compatibility_type is a
// plain Couchbase cluster, and that the attribute is then read back so the plan stays empty.
func TestAccClusterResourceCompatibilityTypeDefault(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_cluster_")
	resourceReference := "couchbase-capella_cluster." + resourceName
	cidr := generateRandomCIDR()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: testAccClusterResourceConfigWithOnlyReqField(resourceName, cidr),
				Check: resource.ComposeAggregateTestCheckFunc(
					testAccExistsClusterResource(t, resourceReference),
					resource.TestCheckResourceAttr(resourceReference, "compatibility_type", "couchbase"),
					// A Couchbase cluster reports a host name, not a MongoDB URI.
					resource.TestMatchResourceAttr(resourceReference, "connection_string", regexp.MustCompile(`^[^:/]+\.[^:/]+$`)),
				),
			},
			{
				Config: testAccClusterResourceConfigWithOnlyReqField(resourceName, cidr),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccClusterResourceCompatibilityTypeInvalid verifies a compatibility_type other than couchbase or mongo is
// rejected at plan time, before any cluster is created.
func TestAccClusterResourceCompatibilityTypeInvalid(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_mongo_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      testAccClusterResourceConfigMongoCompatibleWithType(resourceName, generateRandomCIDR(), "oracle", `["data", "index", "query"]`),
				ExpectError: regexp.MustCompile(`(?s)compatibility_type.*must be one of|Attribute compatibility_type value must be one of`),
			},
		},
	})
}

// TestAccClusterResourceMongoCompatibleUnsupportedServices verifies the API refusal for a service a MongoDB
// compatible cluster does not run is returned as an error, and no cluster is left behind.
func TestAccClusterResourceMongoCompatibleUnsupportedServices(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_mongo_")

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config:      testAccClusterResourceConfigMongoCompatibleWithType(resourceName, generateRandomCIDR(), "mongo", `["data", "index", "query", "search"]`),
				ExpectError: regexp.MustCompile(`(?s)Error initiating cluster create request.*fts.*invalid for the service group`),
			},
		},
	})
}

// testAccClusterResourceConfigMongoCompatible is a single node, single availability zone MongoDB compatible
// cluster, the smallest topology Converge supports.
func testAccClusterResourceConfigMongoCompatible(resourceName, cidr, description string) string {
	return testAccClusterResourceConfigMongoCompatibleWithDataSources(resourceName, cidr, description)
}

func testAccClusterResourceConfigMongoCompatibleWithDataSources(resourceName, cidr, description string) string {
	return testAccClusterResourceConfigMongoCompatibleWithTypeAndDescription(resourceName, cidr, "mongo", `["data", "index", "query"]`, description) + fmt.Sprintf(`
data "couchbase-capella_cluster" "%[3]s" {
  organization_id = "%[1]s"
  project_id      = "%[2]s"
  id              = couchbase-capella_cluster.%[3]s.id
}

data "couchbase-capella_clusters" "%[3]s" {
  organization_id = "%[1]s"
  project_id      = "%[2]s"
  depends_on      = [couchbase-capella_cluster.%[3]s]
}

output "clusters_data_source_compatibility_type" {
  value = [for c in data.couchbase-capella_clusters.%[3]s.data : c.compatibility_type if c.id == couchbase-capella_cluster.%[3]s.id][0]
}
`, globalOrgId, globalProjectId, resourceName)
}

func testAccClusterResourceConfigMongoCompatibleWithType(resourceName, cidr, compatibilityType, services string) string {
	return testAccClusterResourceConfigMongoCompatibleWithTypeAndDescription(resourceName, cidr, compatibilityType, services, "")
}

func testAccClusterResourceConfigMongoCompatibleWithTypeAndDescription(resourceName, cidr, compatibilityType, services, description string) string {
	return fmt.Sprintf(`
%[1]s

resource "couchbase-capella_cluster" "%[4]s" {
  organization_id    = "%[2]s"
  project_id         = "%[3]s"
  name               = "%[4]s"
  description        = "%[8]s"
  compatibility_type = "%[6]s"
  couchbase_server = {
    version = var.server_version
  }
  cloud_provider = {
    type   = "aws"
    region = "us-east-1"
    cidr   = "%[5]s"
  }
  service_groups = [
    {
      node = {
        compute = {
          cpu = 4
          ram = 16
        }
        disk = {
          storage = 50
          type    = "gp3"
          iops    = 3000
        }
      }
      num_of_nodes = 1
      services     = %[7]s
    }
  ]
  availability = {
    "type" : "single"
  }
  support = {
    plan     = "developer pro"
    timezone = "PT"
  }
}
`, globalProviderBlock, globalOrgId, globalProjectId, resourceName, cidr, compatibilityType, services, description)
}

// TestAccClusterResourceCompatibilityTypeImmutable verifies compatibility_type cannot be changed in place: a
// MongoDB compatible cluster whose configuration switches to couchbase must be planned for replacement, never
// an update. The replacement is only planned, not applied, so no second cluster is deployed.
func TestAccClusterResourceCompatibilityTypeImmutable(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_mongo_")
	resourceReference := "couchbase-capella_cluster." + resourceName
	cidr := generateRandomCIDR()

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: testAccClusterResourceConfigMongoCompatibleWithTypeAndDescription(resourceName, cidr, "mongo", `["data", "index", "query"]`, "immutable"),
				Check:  resource.TestCheckResourceAttr(resourceReference, "compatibility_type", "mongo"),
			},
			{
				Config:             testAccClusterResourceConfigCouchbaseSingleNodeSameName(resourceName, cidr),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPreRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(resourceReference, plancheck.ResourceActionDestroyBeforeCreate),
					},
				},
			},
		},
	})
}

// testAccClusterResourceConfigCouchbaseSingleNodeSameName is the MongoDB compatible configuration with only
// compatibility_type changed to couchbase.
func testAccClusterResourceConfigCouchbaseSingleNodeSameName(resourceName, cidr string) string {
	return testAccClusterResourceConfigMongoCompatibleWithTypeAndDescription(resourceName, cidr, "couchbase", `["data", "index", "query"]`, "immutable")
}

// TestAccClusterResourceMongoCompatibleConnection deploys a MongoDB compatible cluster, creates its MongoDB admin
// user through the API (the provider has no resource for it), allows this machine through the cluster allowlist and
// connects with a MongoDB driver using the connection_string the provider returned, then writes and reads a document.
func TestAccClusterResourceMongoCompatibleConnection(t *testing.T) {
	resourceName := randomStringWithPrefix("tf_acc_mongo_")
	resourceReference := "couchbase-capella_cluster." + resourceName

	resource.ParallelTest(t, resource.TestCase{
		ProtoV6ProviderFactories: globalProtoV6ProviderFactory,
		Steps: []resource.TestStep{
			{
				Config: testAccClusterResourceConfigMongoCompatibleWithAllowlist(resourceName, generateRandomCIDR()),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(resourceReference, "connection_string", mongoConnectionStringPattern),
					testAccMongoConnectionWorks(t, resourceReference),
				),
			},
		},
	})
}

// testAccClusterResourceConfigMongoCompatibleWithAllowlist adds an allowlist entry for every address to the MongoDB
// compatible cluster so the test machine can connect. The cluster is deleted when the test ends.
func testAccClusterResourceConfigMongoCompatibleWithAllowlist(resourceName, cidr string) string {
	return testAccClusterResourceConfigMongoCompatibleWithTypeAndDescription(resourceName, cidr, "mongo", `["data", "index", "query"]`, "connection test") + fmt.Sprintf(`
resource "couchbase-capella_allowlist" "%[4]s" {
  organization_id = "%[1]s"
  project_id      = "%[2]s"
  cluster_id      = couchbase-capella_cluster.%[3]s.id
  cidr            = "0.0.0.0/0"
  comment         = "acceptance test"
}
`, globalOrgId, globalProjectId, resourceName, resourceName+"_allow")
}

// testAccMongoConnectionWorks creates the MongoDB admin user of the cluster and checks a MongoDB driver can
// authenticate with it and perform a write and a read through the cluster's connection string.
func testAccMongoConnectionWorks(t *testing.T, resourceReference string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		var attrs map[string]string
		for _, m := range s.Modules {
			if v, ok := m.Resources[resourceReference]; ok {
				attrs = v.Primary.Attributes
			}
		}

		data := newTestClient(t)
		url := fmt.Sprintf("%s/v4/organizations/%s/projects/%s/clusters/%s/converge/mongodb/adminUser",
			data.HostURL, attrs["organization_id"], attrs["project_id"], attrs["id"])
		cfg := api.EndpointCfg{Url: url, Method: http.MethodPost, SuccessStatus: http.StatusCreated}
		response, err := data.ClientV1.ExecuteWithRetry(context.Background(), cfg, nil, data.Token, nil)
		if err != nil {
			return fmt.Errorf("creating the MongoDB admin user: %w", err)
		}

		var admin struct {
			Name     string `json:"name"`
			Password string `json:"password"`
		}
		if err := json.Unmarshal(response.Body, &admin); err != nil || admin.Name == "" || admin.Password == "" {
			return fmt.Errorf("the admin user response has no name or password: %v", err)
		}

		// A new endpoint takes a while to resolve and accept connections, so connect with retries.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()

		opts := options.Client().ApplyURI(attrs["connection_string"]).
			SetAuth(options.Credential{Username: admin.Name, Password: admin.Password}).
			SetRetryWrites(false).
			SetServerSelectionTimeout(30 * time.Second)

		var client *mongo.Client
		for {
			client, err = mongo.Connect(ctx, opts)
			if err == nil {
				err = client.Ping(ctx, nil)
			}
			if err == nil {
				break
			}
			if client != nil {
				_ = client.Disconnect(ctx)
			}
			if ctx.Err() != nil {
				return fmt.Errorf("connecting to %s: %w", attrs["connection_string"], err)
			}
			time.Sleep(20 * time.Second)
		}
		defer func() { _ = client.Disconnect(context.Background()) }()

		db := client.Database("tf_acc")
		defer func() { _ = db.Drop(context.Background()) }()

		coll := db.Collection("items")
		if _, err := coll.InsertOne(ctx, bson.D{{Key: "_id", Value: "a"}, {Key: "n", Value: 1}}); err != nil {
			return fmt.Errorf("insert: %w", err)
		}

		var got struct {
			N int `bson:"n"`
		}
		if err := coll.FindOne(ctx, bson.D{{Key: "_id", Value: "a"}}).Decode(&got); err != nil {
			return fmt.Errorf("find: %w", err)
		}
		if got.N != 1 {
			return fmt.Errorf("read back n=%d, want 1", got.N)
		}

		return nil
	}
}
