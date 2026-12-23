package schema

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance_window"
)

// ClusterMaintenanceWindow is the preferred weekly maintenance window of a cluster.
type ClusterMaintenanceWindow struct {
	// OrganizationId is the organizationId of the capella tenant.
	OrganizationId types.String `tfsdk:"organization_id"`

	// ProjectId is the projectId of the capella tenant.
	ProjectId types.String `tfsdk:"project_id"`

	// ClusterId is the clusterId of the capella tenant.
	ClusterId types.String `tfsdk:"cluster_id"`

	// PreferredDay is the lowercase day of the week the maintenance window starts on.
	PreferredDay types.String `tfsdk:"preferred_day"`

	// PreferredHour is the hour of the day (0-23) the maintenance window starts at.
	PreferredHour types.Int64 `tfsdk:"preferred_hour"`

	// PreferredMinute is the minute of the hour (0-59) the maintenance window starts at.
	PreferredMinute types.Int64 `tfsdk:"preferred_minute"`
}

// Validate is used to verify that IDs have been properly imported.
func (c *ClusterMaintenanceWindow) Validate() (map[Attr]string, error) {
	state := map[Attr]basetypes.StringValue{
		OrganizationId: c.OrganizationId,
		ProjectId:      c.ProjectId,
		ClusterId:      c.ClusterId,
	}

	IDs, err := validateSchemaState(state, ClusterId)
	if err != nil {
		return nil, fmt.Errorf("failed to validate resource state: %w", err)
	}

	return IDs, nil
}

// NewClusterMaintenanceWindow creates a new ClusterMaintenanceWindow from the V4 API response.
func NewClusterMaintenanceWindow(
	resp *cluster_maintenance_window.MaintenanceWindow,
	organizationId, projectId, clusterId string,
) *ClusterMaintenanceWindow {
	return &ClusterMaintenanceWindow{
		OrganizationId:  types.StringValue(organizationId),
		ProjectId:       types.StringValue(projectId),
		ClusterId:       types.StringValue(clusterId),
		PreferredDay:    types.StringValue(resp.PreferredDay),
		PreferredHour:   types.Int64Value(resp.PreferredHour),
		PreferredMinute: types.Int64Value(resp.PreferredMinute),
	}
}
