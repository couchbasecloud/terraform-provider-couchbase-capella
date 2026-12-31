package schema

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api/cluster_maintenance"
)

func TestNewClusterMaintenanceData(t *testing.T) {
	audit := `"audit":{"createdAt":"2026-12-01T10:00:00Z","createdBy":"u1","modifiedAt":"2026-12-02T10:00:00Z","modifiedBy":"u2","version":3}`
	tests := []struct {
		name     string
		body     string
		expected func(*testing.T, ClusterMaintenanceData)
	}{
		{
			name: "every field set",
			body: `{"id":"m1","title":"Minor Version Upgrade","description":"desc","priority":"Critical",` +
				`"releaseNotes":["fix 1","fix 2"],"initiatedBy":"selfService","versionId":"8.0.3","currentState":"queued",` +
				`"queueAt":"2026-12-10T11:50:00Z","window":{"startDate":"2026-12-05T00:00:00Z","endDate":"2026-12-20T00:00:00Z"},` +
				`"selfServiceEndDate":"2026-12-31T00:00:00Z",` +
				`"progress":{"startTime":"2026-12-10T11:51:00Z","completionPercentage":40,"currentStep":"Upgrading nodes"},` +
				`"completedAt":"2026-12-10T13:00:00Z",` + audit + `}`,
			expected: func(t *testing.T, got ClusterMaintenanceData) {
				assert.Equal(t, types.StringValue("m1"), got.Id)
				assert.Equal(t, types.StringValue("8.0.3"), got.VersionId)
				assert.Equal(t, timetypes.NewRFC3339ValueMust("2026-12-10T11:50:00Z"), got.QueueAt)
				assert.Equal(t, types.StringValue("Minor Version Upgrade"), got.Title)
				assert.Equal(t, types.StringValue("Critical"), got.Priority)
				assert.Equal(t, types.StringValue("selfService"), got.InitiatedBy)
				assert.Equal(t, types.StringValue("queued"), got.CurrentState)
				assert.Equal(t, timetypes.NewRFC3339ValueMust("2026-12-31T00:00:00Z"), got.SelfServiceEndDate)
				assert.Equal(t, timetypes.NewRFC3339ValueMust("2026-12-10T13:00:00Z"), got.CompletedAt)

				var notes []string
				require.False(t, got.ReleaseNotes.ElementsAs(context.Background(), &notes, false).HasError())
				assert.Equal(t, []string{"fix 1", "fix 2"}, notes)

				var window ClusterMaintenanceWindowRange
				require.False(t, got.Window.As(context.Background(), &window, basetypes.ObjectAsOptions{}).HasError())
				assert.Equal(t, timetypes.NewRFC3339ValueMust("2026-12-05T00:00:00Z"), window.StartDate)
				assert.Equal(t, timetypes.NewRFC3339ValueMust("2026-12-20T00:00:00Z"), window.EndDate)

				var progress ClusterMaintenanceProgress
				require.False(t, got.Progress.As(context.Background(), &progress, basetypes.ObjectAsOptions{}).HasError())
				assert.Equal(t, types.Int64Value(40), progress.CompletionPercentage)
				assert.Equal(t, types.StringValue("Upgrading nodes"), progress.CurrentStep)

				var auditData CouchbaseAuditData
				require.False(t, got.Audit.As(context.Background(), &auditData, basetypes.ObjectAsOptions{}).HasError())
				assert.Equal(t, types.StringValue("2026-12-01T10:00:00Z"), auditData.CreatedAt, "audit times are RFC3339")
			},
		},
		{
			name: "optional fields omitted map to null",
			body: `{"id":"m2","title":"t","description":"","priority":"Patch","initiatedBy":"couchbase","currentState":"pending",` +
				`"queueAt":"2026-12-10T11:50:00Z","window":{"startDate":"2026-12-05T00:00:00Z","endDate":"2026-12-20T00:00:00Z"},` + audit + `}`,
			expected: func(t *testing.T, got ClusterMaintenanceData) {
				assert.True(t, got.VersionId.IsNull())
				assert.True(t, got.ReleaseNotes.IsNull())
				assert.True(t, got.SelfServiceEndDate.IsNull())
				assert.True(t, got.Progress.IsNull())
				assert.True(t, got.CompletedAt.IsNull())
				assert.Equal(t, types.StringValue(""), got.Description)
				assert.False(t, got.Window.IsNull())
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var resp cluster_maintenance.GetMaintenanceResponse
			require.NoError(t, json.Unmarshal([]byte(tt.body), &resp))

			got, diags := NewClusterMaintenanceData(context.Background(), &resp)

			require.False(t, diags.HasError(), diags)
			tt.expected(t, got)
		})
	}
}
