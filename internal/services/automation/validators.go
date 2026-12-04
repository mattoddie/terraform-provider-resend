package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// arrayOfObjects decodes a configured JSON array of objects, adding an error
// and returning false otherwise. Invalid JSON is left to jsontypes.Normalized.
func arrayOfObjects(req validator.StringRequest, resp *validator.StringResponse) ([]map[string]any, bool) {
	var v any
	if json.Unmarshal([]byte(req.ConfigValue.ValueString()), &v) != nil {
		return nil, false
	}
	arr, ok := v.([]any)
	if !ok {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid "+req.Path.String(),
			fmt.Sprintf("Attribute %s must be a JSON array (use jsonencode([...])).", req.Path))
		return nil, false
	}
	out := make([]map[string]any, len(arr))
	for i, e := range arr {
		obj, ok := e.(map[string]any)
		if !ok {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid "+req.Path.String(),
				fmt.Sprintf("Element %d of attribute %s must be a JSON object.", i, req.Path))
			return nil, false
		}
		out[i] = obj
	}
	return out, true
}

// unknownKeys reports the keys of obj not in allowed: Resend silently drops
// them, so a misspelt key (confg for config) would be lost.
func unknownKeys(req validator.StringRequest, resp *validator.StringResponse, what string, i int, obj map[string]any, allowed ...string) {
	var extra []string
	for k := range obj {
		if !slices.Contains(allowed, k) {
			extra = append(extra, k)
		}
	}
	if len(extra) == 0 {
		return
	}
	slices.Sort(extra)
	resp.Diagnostics.AddAttributeError(req.Path, "Unknown "+strings.ToLower(what)+" key",
		fmt.Sprintf("%s %d of %s has the unknown key(s) %s; a %s has only %s.",
			what, i, req.Path, strings.Join(extra, ", "), strings.ToLower(what), strings.Join(allowed, ", ")))
}

// stepsValidator checks steps: 1 to 150 objects, each with a key and a known
// type, and nothing besides key, type and config. Resend checks unknown values
// at apply time.
type stepsValidator struct{}

func (stepsValidator) Description(context.Context) string {
	return fmt.Sprintf("must be a JSON array of 1 to %d steps, each with a key, a type of %s and optionally a config, and no other keys",
		maxSteps, strings.Join(stepTypes, ", "))
}

func (v stepsValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (stepsValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	steps, ok := arrayOfObjects(req, resp)
	if !ok {
		return
	}
	if len(steps) < 1 || len(steps) > maxSteps {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid number of steps",
			fmt.Sprintf("An automation must have between 1 and %d steps; %s has %d.", maxSteps, req.Path, len(steps)))
		return
	}
	for i, s := range steps {
		unknownKeys(req, resp, "Step", i, s, "key", "type", "config")
		if key, ok := s["key"].(string); !ok || key == "" {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid step",
				fmt.Sprintf("Step %d of %s must have a key: a non-empty string that connections refer to.", i, req.Path))
		}
		if typ, _ := s["type"].(string); !slices.Contains(stepTypes, typ) {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid step type",
				fmt.Sprintf("Step %d of %s has the type %q; the type must be one of %s.",
					i, req.Path, fmt.Sprint(s["type"]), strings.Join(stepTypes, ", ")))
		}
	}
}

// connectionsValidator checks that connections is a JSON array of objects,
// each with from and to, and nothing besides from, to and type.
type connectionsValidator struct{}

func (connectionsValidator) Description(context.Context) string {
	return "must be a JSON array of connections, each with from, to and optionally type, and no other keys"
}

func (v connectionsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (connectionsValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	conns, ok := arrayOfObjects(req, resp)
	if !ok {
		return
	}
	for i, c := range conns {
		unknownKeys(req, resp, "Connection", i, c, "from", "to", "type")
		from, _ := c["from"].(string)
		to, _ := c["to"].(string)
		if from == "" || to == "" {
			resp.Diagnostics.AddAttributeError(req.Path, "Invalid connection",
				fmt.Sprintf("Connection %d of %s must have from and to, the keys of the steps it connects.", i, req.Path))
		}
	}
}

// keepEquivalent keeps the prior steps or connections when the configured
// value means the same, so key order, spacing and defaults plan no change.
type keepEquivalent struct {
	equivalent func(a, b string) bool
}

func (keepEquivalent) Description(context.Context) string {
	return "keeps the prior value when the new one means the same"
}

func (m keepEquivalent) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (m keepEquivalent) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if m.equivalent(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}
