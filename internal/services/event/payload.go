package event

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// payloadObject converts a dynamic object or map payload to JSON; null is nil.
func payloadObject(ctx context.Context, payload types.Dynamic) (map[string]any, error) {
	return tfx.DynamicObject(ctx, payload, "the payload")
}

// objectPayload requires a known dynamic payload to be an object or a map.
type objectPayload struct{}

func (objectPayload) Description(context.Context) string { return "must be an object" }

func (v objectPayload) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (objectPayload) ValidateDynamic(ctx context.Context, req validator.DynamicRequest, resp *validator.DynamicResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.IsUnderlyingValueNull() ||
		req.ConfigValue.IsUnderlyingValueUnknown() {
		return
	}
	t := req.ConfigValue.UnderlyingValue().Type(ctx).TerraformType(ctx)
	if !tfx.IsObjectType(t) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid payload",
			fmt.Sprintf("Attribute %s must be an object, such as { plan = \"pro\" }.", req.Path))
	}
}
