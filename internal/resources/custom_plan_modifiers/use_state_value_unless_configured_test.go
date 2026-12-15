package custom_plan_modifiers

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
)

func TestUseStateValueUnlessConfiguredInt64(t *testing.T) {
	ctx := context.Background()

	testSchema := schema.Schema{Attributes: map[string]schema.Attribute{
		"top": schema.Int64Attribute{Optional: true, Computed: true},
		"block": schema.SingleNestedAttribute{
			Optional:   true,
			Attributes: map[string]schema.Attribute{"nested": schema.Int64Attribute{Optional: true, Computed: true}},
		},
	}}
	blockType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"nested": tftypes.Number}}
	stateType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"top": tftypes.Number, "block": blockType}}

	// state builds a state with the given top and nested values. Without withBlock the block is null.
	state := func(top, nested *int64, withBlock bool) tfsdk.State {
		number := func(v *int64) tftypes.Value {
			if v == nil {
				return tftypes.NewValue(tftypes.Number, nil)
			}
			return tftypes.NewValue(tftypes.Number, *v)
		}
		block := tftypes.NewValue(blockType, nil)
		if withBlock {
			block = tftypes.NewValue(blockType, map[string]tftypes.Value{"nested": number(nested)})
		}
		return tfsdk.State{Schema: testSchema, Raw: tftypes.NewValue(stateType, map[string]tftypes.Value{
			"top": number(top), "block": block,
		})}
	}
	stored := int64(1000)
	noState := tfsdk.State{Schema: testSchema, Raw: tftypes.NewValue(stateType, nil)}

	tests := []struct {
		name   string
		path   path.Path
		state  tfsdk.State
		config types.Int64
		want   types.Int64
	}{
		{name: "create leaves the value unknown", path: path.Root("top"), state: noState,
			config: types.Int64Null(), want: types.Int64Unknown()},
		{name: "a configured value is not changed", path: path.Root("top"), state: state(&stored, nil, true),
			config: types.Int64Value(5), want: types.Int64Unknown()},
		{name: "a null top-level state value is kept", path: path.Root("top"), state: state(nil, nil, true),
			config: types.Int64Null(), want: types.Int64Null()},
		{name: "a top-level state value is kept", path: path.Root("top"), state: state(&stored, nil, true),
			config: types.Int64Null(), want: types.Int64Value(1000)},
		{name: "a null nested state value is kept", path: path.Root("block").AtName("nested"), state: state(nil, nil, true),
			config: types.Int64Null(), want: types.Int64Null()},
		{name: "a nested state value is kept", path: path.Root("block").AtName("nested"), state: state(nil, &stored, true),
			config: types.Int64Null(), want: types.Int64Value(1000)},
		{name: "a block being added leaves the value unknown", path: path.Root("block").AtName("nested"),
			state: state(nil, nil, false), config: types.Int64Null(), want: types.Int64Unknown()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stateValue types.Int64
			if !tt.state.Raw.IsNull() {
				tt.state.GetAttribute(ctx, tt.path, &stateValue)
			} else {
				stateValue = types.Int64Null()
			}

			req := planmodifier.Int64Request{
				Path:        tt.path,
				State:       tt.state,
				StateValue:  stateValue,
				ConfigValue: tt.config,
				PlanValue:   types.Int64Unknown(),
			}
			resp := planmodifier.Int64Response{PlanValue: req.PlanValue}
			UseStateValueUnlessConfiguredInt64().PlanModifyInt64(ctx, req, &resp)

			assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tt.want, resp.PlanValue)
		})
	}
}
