package datasources

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	bucketapi "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/bucket"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/utils"
)

// Ensure the implementation satisfies the expected interfaces.
var (
	_ datasource.DataSource              = &BucketRateLimiting{}
	_ datasource.DataSourceWithConfigure = &BucketRateLimiting{}
)

// BucketRateLimiting is the bucket rate limiting settings data source implementation.
type BucketRateLimiting struct {
	*providerschema.Data
}

// NewBucketRateLimiting is a helper function to simplify the provider implementation.
func NewBucketRateLimiting() datasource.DataSource {
	return &BucketRateLimiting{}
}

// Metadata returns the bucket rate limiting data source type name.
func (b *BucketRateLimiting) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bucket_rate_limiting"
}

// Schema defines the schema for the bucket rate limiting data source.
func (b *BucketRateLimiting) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = BucketRateLimitingSchema()
}

// Read refreshes the Terraform state with the latest bucket rate limiting settings.
func (b *BucketRateLimiting) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state providerschema.BucketRateLimiting
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := b.validate(state); err != nil {
		resp.Diagnostics.AddError(
			"Error reading bucket rate limiting settings",
			"Could not read bucket rate limiting settings for cluster "+state.ClusterId.String()+": "+err.Error(),
		)
		return
	}

	url := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/bucketRateLimiting",
		b.HostURL,
		state.OrganizationId.ValueString(),
		state.ProjectId.ValueString(),
		state.ClusterId.ValueString(),
	)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}
	response, err := b.ClientV1.ExecuteWithRetry(ctx, cfg, nil, b.Token, nil)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error reading bucket rate limiting settings",
			"Could not read bucket rate limiting settings for cluster "+state.ClusterId.String()+": "+api.ParseError(err),
		)
		return
	}

	settings := bucketapi.BucketRateLimiting{}
	if err := json.Unmarshal(response.Body, &settings); err != nil {
		resp.Diagnostics.AddError(
			"Error reading bucket rate limiting settings",
			"Could not read bucket rate limiting settings, unexpected error: "+err.Error(),
		)
		return
	}

	state.ThrottleEnabled = types.BoolValue(settings.ThrottleEnabled)
	state.NodeCapacity = utils.Int64ValueFromUint64Ptr(settings.NodeCapacity)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Configure adds the provider configured client to the bucket rate limiting data source.
func (b *BucketRateLimiting) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	data, ok := req.ProviderData.(*providerschema.Data)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *ProviderSourceData, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	b.Data = data
}

func (b *BucketRateLimiting) validate(state providerschema.BucketRateLimiting) error {
	if state.OrganizationId.IsNull() {
		return errors.ErrOrganizationIdMissing
	}
	if state.ProjectId.IsNull() {
		return errors.ErrProjectIdMissing
	}
	if state.ClusterId.IsNull() {
		return errors.ErrClusterIdMissing
	}
	return nil
}
