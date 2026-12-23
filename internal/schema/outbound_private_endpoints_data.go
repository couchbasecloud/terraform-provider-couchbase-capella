package schema

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/types"

	outboundpe "github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/outbound_private_endpoint"
)

// OutboundPrivateEndpointData is an outbound private endpoint as the data sources return it: the
// resource's own fields, plus when Capella last read the status from the cloud. The resource leaves
// that out, because it moves on every read and would show as a change on every plan.
type OutboundPrivateEndpointData struct {
	OutboundPrivateEndpoint
	StatusCheckedAt timetypes.RFC3339 `tfsdk:"status_checked_at"`
}

// OutboundPrivateEndpoints is the data source model for every outbound private endpoint on a cluster.
type OutboundPrivateEndpoints struct {
	OrganizationId types.String                  `tfsdk:"organization_id"`
	ProjectId      types.String                  `tfsdk:"project_id"`
	ClusterId      types.String                  `tfsdk:"cluster_id"`
	Data           []OutboundPrivateEndpointData `tfsdk:"data"`
}

// NewOutboundPrivateEndpointData builds the data sources' state from the API's endpoint.
func NewOutboundPrivateEndpointData(
	ctx context.Context,
	endpoint *outboundpe.GetOutboundPrivateEndpointResponse,
	organizationId, projectId, clusterId string,
) (*OutboundPrivateEndpointData, error) {
	shared, err := NewOutboundPrivateEndpoint(ctx, endpoint, organizationId, projectId, clusterId)
	if err != nil {
		return nil, err
	}

	return &OutboundPrivateEndpointData{
		OutboundPrivateEndpoint: *shared,
		StatusCheckedAt:         timetypes.NewRFC3339TimePointerValue(endpoint.StatusCheckedAt),
	}, nil
}
