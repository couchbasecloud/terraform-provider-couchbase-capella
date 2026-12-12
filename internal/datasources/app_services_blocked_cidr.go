package datasources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
	providerschema "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/schema"
)

var (
	_ datasource.DataSource              = (*AppServicesBlockedCidrs)(nil)
	_ datasource.DataSourceWithConfigure = (*AppServicesBlockedCidrs)(nil)
)

// AppServicesBlockedCidrs is the data source implementation for retrieving blocked CIDRs for an App Service.
type AppServicesBlockedCidrs struct {
	*providerschema.Data
}

// NewAppServicesBlockedCidrs is used in (p *capellaProvider) DataSources for building the provider.
func NewAppServicesBlockedCidrs() datasource.DataSource {
	return &AppServicesBlockedCidrs{}
}

// Metadata returns the App Service blocked CIDRs data source type name.
func (a *AppServicesBlockedCidrs) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_services_blocked_cidrs"
}

// Schema defines the schema for the App Service blocked CIDRs data source.
func (a *AppServicesBlockedCidrs) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = AppServicesBlockedCidrsSchema()
}

// Read refreshes the Terraform state with the blocked CIDRs of the App Service.
func (a *AppServicesBlockedCidrs) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config providerschema.AppServiceCIDRs
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	organizationId, projectId, clusterId, appServiceId, err := config.Validate()
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Reading App Service Blocked CIDRs",
			"Could not validate App Service blocked CIDRs for App Service "+config.AppServiceId.String()+": "+err.Error(),
		)
		return
	}

	url := fmt.Sprintf(
		"%s/v4/organizations/%s/projects/%s/clusters/%s/appservices/%s/blockedcidrs",
		a.HostURL,
		organizationId,
		projectId,
		clusterId,
		appServiceId,
	)
	cfg := api.EndpointCfg{Url: url, Method: http.MethodGet, SuccessStatus: http.StatusOK}

	// A blocked CIDR has the same response shape as an allowed CIDR.
	blockedCidrs, err := api.GetPaginated[[]api.AppServiceAllowedCIDRResponse](ctx, a.ClientV1, a.Token, cfg, api.SortById)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Listing App Service Blocked CIDRs",
			fmt.Sprintf("Could not list blocked CIDRs for App Service %s, unexpected error: %s", appServiceId, api.ParseError(err)),
		)
		return
	}

	state := providerschema.AppServiceCIDRs{
		OrganizationId: config.OrganizationId,
		ProjectId:      config.ProjectId,
		ClusterId:      config.ClusterId,
		AppServiceId:   config.AppServiceId,
		Data:           make([]providerschema.AppServiceCIDRData, 0, len(blockedCidrs)),
	}
	for _, blockedCidr := range blockedCidrs {
		data, diags := morphBlockedCidr(ctx, blockedCidr)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		state.Data = append(state.Data, data)
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func morphBlockedCidr(ctx context.Context, blockedCidr api.AppServiceAllowedCIDRResponse) (providerschema.AppServiceCIDRData, diag.Diagnostics) {
	audit := providerschema.NewCouchbaseAuditData(blockedCidr.Audit)
	auditObj, diags := types.ObjectValueFrom(ctx, audit.AttributeTypes(), audit)

	data := providerschema.AppServiceCIDRData{
		Id:    types.StringValue(blockedCidr.Id),
		Cidr:  types.StringValue(blockedCidr.Cidr),
		Audit: auditObj,
	}
	if blockedCidr.Comment != "" {
		data.Comment = types.StringValue(blockedCidr.Comment)
	}
	if blockedCidr.ExpiresAt != "" {
		data.ExpiresAt = types.StringValue(blockedCidr.ExpiresAt)
	}
	return data, diags
}

// Configure is used to configure the AppServicesBlockedCidrs data source with the provider data.
func (a *AppServicesBlockedCidrs) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	data, ok := req.ProviderData.(*providerschema.Data)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *providerschema.Data, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	a.Data = data
}
