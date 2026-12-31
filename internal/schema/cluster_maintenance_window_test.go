package schema

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance_window"
)

func TestClusterMaintenanceWindowValidate(t *testing.T) {
	tests := []struct {
		name        string
		input       ClusterMaintenanceWindow
		expectError bool
	}{
		{
			name: "[POSITIVE] IDs passed via terraform apply",
			input: ClusterMaintenanceWindow{
				OrganizationId: types.StringValue("a"),
				ProjectId:      types.StringValue("b"),
				ClusterId:      types.StringValue("c"),
			},
		},
		{
			name: "[POSITIVE] IDs passed via terraform import",
			input: ClusterMaintenanceWindow{
				ClusterId: types.StringValue("organization_id=a,project_id=b,cluster_id=c"),
			},
		},
		{
			name: "[NEGATIVE] import string without cluster_id",
			input: ClusterMaintenanceWindow{
				ClusterId: types.StringValue("organization_id=a,project_id=b"),
			},
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			IDs, err := tt.input.Validate()
			if tt.expectError {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, map[Attr]string{
				OrganizationId: "a",
				ProjectId:      "b",
				ClusterId:      "c",
			}, IDs)
		})
	}
}

func TestNewClusterMaintenanceWindow(t *testing.T) {
	got := NewClusterMaintenanceWindow(&cluster_maintenance_window.MaintenanceWindow{
		PreferredDay:    "sunday",
		PreferredHour:   2,
		PreferredMinute: 30,
	}, "a", "b", "c")

	assert.Equal(t, ClusterMaintenanceWindow{
		OrganizationId:  types.StringValue("a"),
		ProjectId:       types.StringValue("b"),
		ClusterId:       types.StringValue("c"),
		PreferredDay:    types.StringValue("sunday"),
		PreferredHour:   types.Int64Value(2),
		PreferredMinute: types.Int64Value(30),
	}, *got)
}
