// Package segment implements the resend_segment resource, data source and
// list resource, and the resend_segments data source.
package segment

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// filterValue maps the API's filter: null if none, prior if equivalent JSON
// (keeping its formatting), and null with a warning if invalid JSON.
func filterValue(raw json.RawMessage, prior jsontypes.Normalized, diags *diag.Diagnostics) jsontypes.Normalized {
	var compact bytes.Buffer
	if len(raw) > 0 {
		if err := json.Compact(&compact, raw); err != nil {
			diags.AddAttributeWarning(path.Root("filter"), "Unreadable segment filter",
				fmt.Sprintf("Resend returned a segment filter that is not valid JSON (%v); it is read as null.", err))
			return jsontypes.NewNormalizedNull()
		}
	}
	if !resendx.HasFilter(raw) {
		return jsontypes.NewNormalizedNull()
	}
	api := jsontypes.NewNormalizedValue(compact.String())
	if !prior.IsNull() && !prior.IsUnknown() {
		if equal, diags := prior.StringSemanticEquals(context.Background(), api); equal && !diags.HasError() {
			return prior
		}
	}
	return api
}

// listSegments returns every segment, newest first, without filters.
func listSegments(ctx context.Context, x *resendx.Client) ([]resendx.Segment, error) {
	return tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resendx.Segment, bool, error) {
		return x.ListSegments(ctx, opts)
	}, func(s resendx.Segment) string { return s.ID })
}

// objectValidator requires a non-empty JSON object; empty or null would read
// back as no filter.
type objectValidator struct{}

func (objectValidator) Description(context.Context) string { return "must be a non-empty JSON object" }

func (v objectValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (objectValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var v any
	if json.Unmarshal([]byte(req.ConfigValue.ValueString()), &v) != nil {
		// Invalid JSON is reported by the jsontypes.Normalized type itself.
		return
	}
	switch obj, isObject := v.(map[string]any); {
	case v == nil || (isObject && len(obj) == 0):
		resp.Diagnostics.AddAttributeError(req.Path, "Empty filter",
			fmt.Sprintf("Attribute %s must not be null or an empty object: omit filter to have none.", req.Path))
	case !isObject:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid filter",
			fmt.Sprintf("Attribute %s must be a JSON object.", req.Path))
	}
}

// keepEquivalentJSON keeps the prior value when the new one is equivalent
// JSON, so reformatting plans no change or replacement.
type keepEquivalentJSON struct{}

func (keepEquivalentJSON) Description(context.Context) string {
	return "keeps the prior value when the new one is equivalent JSON"
}

func (v keepEquivalentJSON) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (keepEquivalentJSON) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	prior := jsontypes.NewNormalizedValue(req.StateValue.ValueString())
	equal, diags := prior.StringSemanticEquals(ctx, jsontypes.NewNormalizedValue(req.PlanValue.ValueString()))
	if equal && !diags.HasError() {
		resp.PlanValue = req.StateValue
	}
}
