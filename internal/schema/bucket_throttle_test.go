package schema

import (
	"math"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func u64(v uint64) *uint64 { return &v }

func TestThrottleReservedValue(t *testing.T) {
	got, err := ThrottleReservedValue(nil)
	require.NoError(t, err)
	assert.Equal(t, types.Int64Value(0), got, "an absent reservation is 0")

	got, err = ThrottleReservedValue(u64(1000))
	require.NoError(t, err)
	assert.Equal(t, types.Int64Value(1000), got)

	_, err = ThrottleReservedValue(u64(math.MaxUint64))
	assert.Error(t, err)
}

func TestThrottleHardLimitValue(t *testing.T) {
	assert.Equal(t, types.Int64Null(), ThrottleHardLimitValue(nil), "an absent hard limit is no limit")
	assert.Equal(t, types.Int64Null(), ThrottleHardLimitValue(u64(math.MaxUint64)), "the no-limit value is no limit")
	assert.Equal(t, types.Int64Value(5000), ThrottleHardLimitValue(u64(5000)))
}
