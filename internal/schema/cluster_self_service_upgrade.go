package schema

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_self_service_upgrade"
)

// Fallback descriptions for the cluster self-service upgrade data source fields, used only until
// the published OpenAPI spec carries them.
const (
	ClusterSelfServiceUpgradeIdDescription = "\n - The ID of the self-service upgrade. It is the same value as the `id` of the matching cluster maintenance."

	ClusterAvailableVersionIdDescription = "\n - The Couchbase Server version. Use it as the `version_id` of the `couchbase-capella_cluster_self_service_upgrade` resource. It can be the cluster's current version, which means a patch: a newer build of that version."
)

// ClusterSelfServiceUpgrades is the list of self-service upgrades of a cluster: its maintenance
// records initiated by the customer.
type ClusterSelfServiceUpgrades struct {
	OrganizationId types.String             `tfsdk:"organization_id"`
	ProjectId      types.String             `tfsdk:"project_id"`
	ClusterId      types.String             `tfsdk:"cluster_id"`
	Data           []ClusterMaintenanceData `tfsdk:"data"`
}

// ClusterSelfServiceUpgradeAvailableVersions is the list of versions a cluster can be upgraded to.
type ClusterSelfServiceUpgradeAvailableVersions struct {
	OrganizationId types.String                                `tfsdk:"organization_id"`
	ProjectId      types.String                                `tfsdk:"project_id"`
	ClusterId      types.String                                `tfsdk:"cluster_id"`
	Data           []ClusterSelfServiceUpgradeAvailableVersion `tfsdk:"data"`
}

// ClusterSelfServiceUpgradeAvailableVersion is a single version a cluster can be upgraded to.
type ClusterSelfServiceUpgradeAvailableVersion struct {
	Id           types.String `tfsdk:"id"`
	Title        types.String `tfsdk:"title"`
	Description  types.String `tfsdk:"description"`
	ReleaseNotes types.List   `tfsdk:"release_notes"`
	Priority     types.String `tfsdk:"priority"`
}

// NewClusterSelfServiceUpgradeAvailableVersion maps an available version from the V4 API to its Terraform model.
func NewClusterSelfServiceUpgradeAvailableVersion(ctx context.Context, version cluster_self_service_upgrade.AvailableVersion) (ClusterSelfServiceUpgradeAvailableVersion, diag.Diagnostics) {
	releaseNotes, diags := types.ListValueFrom(ctx, types.StringType, version.ReleaseNotes)
	if diags.HasError() {
		return ClusterSelfServiceUpgradeAvailableVersion{}, diags
	}

	return ClusterSelfServiceUpgradeAvailableVersion{
		Id:           types.StringValue(version.Id),
		Title:        types.StringValue(version.Title),
		Description:  types.StringValue(version.Description),
		ReleaseNotes: releaseNotes,
		Priority:     types.StringValue(version.Priority),
	}, nil
}
