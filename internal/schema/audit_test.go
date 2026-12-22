package schema

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/api"
)

// TestNewCouchbaseAuditDataTimeFormats guards both formats (AV-153224). The App Service audit log export job objects
// use RFC3339. NewCouchbaseAuditData must keep time.Time.String(): the other resources that use it already store
// that format in released state, and changing it would show a diff on their next refresh.
func TestNewCouchbaseAuditDataTimeFormats(t *testing.T) {
	audit := api.CouchbaseAuditData{
		CreatedAt:  time.Date(2026, 11, 30, 22, 24, 34, 512345678, time.UTC),
		CreatedBy:  "apikey-1",
		ModifiedAt: time.Date(2026, 11, 30, 22, 25, 1, 120000000, time.UTC),
		ModifiedBy: "apikey-2",
		Version:    2,
	}

	rfc := NewCouchbaseAuditDataRFC3339(audit)
	assert.Equal(t, "2026-11-30T22:24:34Z", rfc.CreatedAt.ValueString())
	assert.Equal(t, "2026-11-30T22:25:01Z", rfc.ModifiedAt.ValueString())
	assert.Equal(t, "apikey-1", rfc.CreatedBy.ValueString())
	assert.Equal(t, "apikey-2", rfc.ModifiedBy.ValueString())
	assert.Equal(t, int64(2), rfc.Version.ValueInt64())

	legacy := NewCouchbaseAuditData(audit)
	assert.Equal(t, "2026-11-30 22:24:34.512345678 +0000 UTC", legacy.CreatedAt.ValueString())
	assert.Equal(t, "2026-11-30 22:25:01.12 +0000 UTC", legacy.ModifiedAt.ValueString())
}
