package schema

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
)

// BucketRateLimiting is the cluster-level bucket rate limiting settings.
type BucketRateLimiting struct {
	OrganizationId types.String `tfsdk:"organization_id"`
	ProjectId      types.String `tfsdk:"project_id"`
	ClusterId      types.String `tfsdk:"cluster_id"`

	// ThrottleEnabled turns bucket rate limiting on for every bucket in the cluster.
	ThrottleEnabled types.Bool `tfsdk:"throttle_enabled"`

	// NodeCapacity is the units per second per Data Service node; null means no limit.
	NodeCapacity types.Int64 `tfsdk:"node_capacity"`
}

// Validate is used to verify that IDs have been properly imported.
func (b *BucketRateLimiting) Validate() (map[Attr]string, error) {
	state := map[Attr]basetypes.StringValue{
		OrganizationId: b.OrganizationId,
		ProjectId:      b.ProjectId,
		Id:             b.ClusterId,
	}

	IDs, err := validateSchemaState(state)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errors.ErrValidatingResource, err)
	}

	return IDs, nil
}
