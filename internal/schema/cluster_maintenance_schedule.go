package schema

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
)

// Descriptions of the cluster maintenance schedule inputs. The OpenAPI spec describes maintenanceId
// for App Services and leaves the reschedule limits out of queueAt, so these are used instead of it.
const (
	ClusterMaintenanceScheduleIdDescription      = "\n - The ID of the cluster maintenance record, as listed by the `couchbase-capella_cluster_maintenances` data source."
	ClusterMaintenanceScheduleQueueAtDescription = "\n - The RFC3339 time at which the maintenance is queued to run. It cannot be in the past or after `window.end_date`. A time before `window.start_date` moves the start of `window` to that time."
)

// ClusterMaintenanceSchedule is the queue time of an existing cluster maintenance record.
type ClusterMaintenanceSchedule struct {
	OrganizationId types.String      `tfsdk:"organization_id"`
	ProjectId      types.String      `tfsdk:"project_id"`
	ClusterId      types.String      `tfsdk:"cluster_id"`
	MaintenanceId  types.String      `tfsdk:"maintenance_id"`
	QueueAt        timetypes.RFC3339 `tfsdk:"queue_at"`
	VersionId      types.String      `tfsdk:"version_id"`
	ClusterMaintenanceDetails
}

// Validate is used to verify that IDs have been properly imported.
func (c ClusterMaintenanceSchedule) Validate() (map[Attr]string, error) {
	state := map[Attr]basetypes.StringValue{
		OrganizationId: c.OrganizationId,
		ProjectId:      c.ProjectId,
		ClusterId:      c.ClusterId,
		MaintenanceId:  c.MaintenanceId,
	}

	IDs, err := validateSchemaState(state, MaintenanceId)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrValidatingResource, err)
	}

	return IDs, nil
}
