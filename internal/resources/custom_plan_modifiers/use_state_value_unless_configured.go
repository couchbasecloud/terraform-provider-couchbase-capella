package custom_plan_modifiers

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// UseStateValueUnlessConfiguredInt64 keeps the prior state value in the plan, null included, when the
// attribute is not configured. int64planmodifier.UseStateForUnknown skips a null state value, so an
// attribute that the API does not return would be unknown in every update plan, and the update would
// send it again.
//
// It does nothing on create, or when the attribute's parent object is not in state, for example a nested
// block that is being added. The value then comes from the API after apply.
func UseStateValueUnlessConfiguredInt64() planmodifier.Int64 {
	return useStateValueUnlessConfiguredInt64{}
}

type useStateValueUnlessConfiguredInt64 struct{}

func (m useStateValueUnlessConfiguredInt64) Description(_ context.Context) string {
	return "Keeps the prior state value, including null, when the attribute is not configured."
}

func (m useStateValueUnlessConfiguredInt64) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m useStateValueUnlessConfiguredInt64) PlanModifyInt64(
	ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response,
) {
	if !req.ConfigValue.IsNull() || !req.PlanValue.IsUnknown() || req.State.Raw.IsNull() {
		return
	}

	if parent := req.Path.ParentPath(); len(parent.Steps()) > 0 {
		var parentValue types.Object
		diags := req.State.GetAttribute(ctx, parent, &parentValue)
		if diags.HasError() || parentValue.IsNull() || parentValue.IsUnknown() {
			return
		}
	}

	resp.PlanValue = req.StateValue
}
