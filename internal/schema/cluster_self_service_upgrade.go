package schema

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_self_service_upgrade"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
)

// Descriptions of the cluster self-service upgrade fields. The resource's are used instead of the
// OpenAPI spec's; ClusterAvailableVersionIdDescription only until the published spec carries one.
const (
	ClusterSelfServiceUpgradeIdDescription        = "\n - The ID of the self-service upgrade. It is the same value as the `id` of the matching cluster maintenance."
	ClusterSelfServiceUpgradeVersionIdDescription = "\n - The Couchbase Server version to upgrade to, as listed by the `couchbase-capella_cluster_self_service_upgrade_available_versions` data source. It can be changed while the upgrade is `pending` or `queued`."
	ClusterSelfServiceUpgradeQueueAtDescription   = "\n - The RFC3339 time at which the upgrade is queued. It must be no more than 7 days ahead. The upgrade usually starts within 10 minutes of this time, but can start later, for example while a backup is running. Omit it to upgrade the cluster now."

	ClusterAvailableVersionIdDescription = "\n - The Couchbase Server version. Use it as the `version_id` of the `couchbase-capella_cluster_self_service_upgrade` resource. It can be the cluster's current version, which means a patch: a newer build of that version."
)

// ClusterSelfServiceUpgrade is a customer-initiated upgrade of a cluster.
type ClusterSelfServiceUpgrade struct {
	OrganizationId types.String      `tfsdk:"organization_id"`
	ProjectId      types.String      `tfsdk:"project_id"`
	ClusterId      types.String      `tfsdk:"cluster_id"`
	Id             types.String      `tfsdk:"id"`
	VersionId      types.String      `tfsdk:"version_id"`
	QueueAt        timetypes.RFC3339 `tfsdk:"queue_at"`
	CurrentState   types.String      `tfsdk:"current_state"`
	CompletedAt    timetypes.RFC3339 `tfsdk:"completed_at"`
	Audit          types.Object      `tfsdk:"audit"`
}

// Validate is used to verify that IDs have been properly imported.
func (c ClusterSelfServiceUpgrade) Validate() (map[Attr]string, error) {
	state := map[Attr]basetypes.StringValue{
		OrganizationId: c.OrganizationId,
		ProjectId:      c.ProjectId,
		ClusterId:      c.ClusterId,
		Id:             c.Id,
	}

	IDs, err := validateSchemaState(state)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrValidatingResource, err)
	}

	return IDs, nil
}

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
