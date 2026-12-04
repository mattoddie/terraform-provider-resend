// Package template implements the resend_template resource, data source and
// list resource, resend_templates and the resend_template_publish and
// resend_template_duplicate actions.
package template

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

const statusPublished = "published"

// variableTypes are the API's variable types, which fallback_value must match.
var variableTypes = []string{"string", "number", "boolean", "object", "list"}

// optString maps an optional API string: unset and empty are both null,
// unless prior is "", which is kept so a configured "" shows no diff.
func optString(api *string, prior types.String) types.String {
	v := ""
	if api != nil {
		v = *api
	}
	if v == "" {
		if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() == "" {
			return prior
		}
		return types.StringNull()
	}
	return types.StringValue(v)
}

// replyToValue maps reply_to; none is null unless prior is a known empty list.
func replyToValue(api []string, prior types.List) types.List {
	if len(api) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 {
			return prior
		}
		return types.ListNull(types.StringType)
	}
	elems := make([]attr.Value, len(api))
	for i, a := range api {
		elems[i] = types.StringValue(a)
	}
	return types.ListValueMust(types.StringType, elems)
}

// variablesValue maps the API's variables. If equivalent to prior (same keys,
// types and fallbacks, ignoring container type and omitted null fallbacks),
// prior is kept so the configuration's form and number precision show no diff.
// Otherwise it is a tuple of {key, type, fallback_value?} objects. None is
// null unless prior is a known empty list or tuple.
func variablesValue(api []resendx.TemplateVariable, prior types.Dynamic) types.Dynamic {
	if len(api) == 0 {
		if variablesEmpty(prior) && !prior.IsNull() {
			return prior
		}
		return types.DynamicNull()
	}
	apiVars := make([]any, len(api))
	elems := make([]attr.Value, len(api))
	elemTypes := make([]attr.Type, len(api))
	for i, v := range api {
		canon := map[string]any{"key": v.Key, "type": v.Type}
		attrs := map[string]attr.Value{"key": types.StringValue(v.Key), "type": types.StringValue(v.Type)}
		if fb := fallbackJSON(v.FallbackValue); fb != nil {
			canon["fallback_value"] = fb
			attrs["fallback_value"] = jsonToAttr(fb)
		}
		apiVars[i] = canon
		elems[i] = objectOf(attrs)
		elemTypes[i] = elems[i].Type(context.Background())
	}
	sortByKey(apiVars)
	if p, ok := canonicalVariables(prior); ok && jsonEqual(p, apiVars) {
		return prior
	}
	return types.DynamicValue(types.TupleValueMust(elemTypes, elems))
}

func objectOf(attrs map[string]attr.Value) attr.Value {
	attrTypes := make(map[string]attr.Type, len(attrs))
	for k, v := range attrs {
		attrTypes[k] = v.Type(context.Background())
	}
	return types.ObjectValueMust(attrTypes, attrs)
}

// fallbackJSON decodes a fallback value with json.Number; nil if none.
func fallbackJSON(raw json.RawMessage) any {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil
	}
	return v
}

// canonicalVariables returns v as comparable objects without null fallbacks;
// false if v is null, unknown or not a list or tuple of objects.
func canonicalVariables(v types.Dynamic) ([]any, bool) {
	if v.IsNull() || v.IsUnknown() {
		return nil, false
	}
	j, ok := attrToJSON(v)
	list, isList := j.([]any)
	if !ok || !isList {
		return nil, false
	}
	for _, e := range list {
		o, isObj := e.(map[string]any)
		if !isObj {
			return nil, false
		}
		if o["fallback_value"] == nil {
			delete(o, "fallback_value")
		}
	}
	sortByKey(list)
	return list, true
}

// sortByKey orders variables by key so listing order does not matter.
func sortByKey(vars []any) {
	key := func(v any) string {
		k, _ := v.(map[string]any)["key"].(string)
		return k
	}
	sort.SliceStable(vars, func(i, j int) bool { return key(vars[i]) < key(vars[j]) })
}

// variablesEmpty reports whether v is null or an empty list or tuple.
func variablesEmpty(v types.Dynamic) bool {
	if v.IsNull() {
		return true
	}
	switch u := v.UnderlyingValue().(type) {
	case basetypes.ListValue:
		return len(u.Elements()) == 0
	case basetypes.TupleValue:
		return len(u.Elements()) == 0
	}
	return false
}

// variablesEqual reports whether a and b declare the same variables.
func variablesEqual(a, b types.Dynamic) bool {
	if variablesEmpty(a) && variablesEmpty(b) {
		return true
	}
	ca, okA := canonicalVariables(a)
	cb, okB := canonicalVariables(b)
	if okA && okB {
		return jsonEqual(ca, cb)
	}
	return a.Equal(b)
}

// variableElements returns the objects of the variables attribute, or nil.
func variableElements(v types.Dynamic) []attr.Value {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	switch u := v.UnderlyingValue().(type) {
	case basetypes.ListValue:
		return u.Elements()
	case basetypes.TupleValue:
		return u.Elements()
	}
	return nil
}

// jsonToAttr converts JSON decoded with UseNumber to a Terraform value.
func jsonToAttr(v any) attr.Value {
	switch v := v.(type) {
	case nil:
		return types.DynamicNull()
	case string:
		return types.StringValue(v)
	case bool:
		return types.BoolValue(v)
	case json.Number:
		f, _, err := big.ParseFloat(v.String(), 10, 512, big.ToNearestEven)
		if err != nil {
			return types.StringValue(v.String())
		}
		return types.NumberValue(f)
	case map[string]any:
		attrTypes := make(map[string]attr.Type, len(v))
		attrs := make(map[string]attr.Value, len(v))
		for k, e := range v {
			attrs[k] = jsonToAttr(e)
			attrTypes[k] = attrs[k].Type(context.Background())
		}
		return types.ObjectValueMust(attrTypes, attrs)
	case []any:
		elemTypes := make([]attr.Type, len(v))
		elems := make([]attr.Value, len(v))
		for i, e := range v {
			elems[i] = jsonToAttr(e)
			elemTypes[i] = elems[i].Type(context.Background())
		}
		return types.TupleValueMust(elemTypes, elems)
	}
	return types.StringValue(fmt.Sprint(v))
}

// attrToJSON converts v to JSON-encodable values (numbers as json.Number);
// false if anything in it is unknown.
func attrToJSON(v attr.Value) (any, bool) {
	if v.IsUnknown() {
		return nil, false
	}
	if v.IsNull() {
		return nil, true
	}
	switch v := v.(type) {
	case basetypes.DynamicValue:
		return attrToJSON(v.UnderlyingValue())
	case basetypes.StringValue:
		return v.ValueString(), true
	case basetypes.BoolValue:
		return v.ValueBool(), true
	case basetypes.NumberValue:
		return numberToJSON(v.ValueBigFloat()), true
	case basetypes.ListValue:
		return sliceToJSON(v.Elements())
	case basetypes.TupleValue:
		return sliceToJSON(v.Elements())
	case basetypes.SetValue:
		return sliceToJSON(v.Elements())
	case basetypes.MapValue:
		return mapToJSON(v.Elements())
	case basetypes.ObjectValue:
		return mapToJSON(v.Attributes())
	}
	return nil, false
}

func numberToJSON(f *big.Float) json.Number {
	if f.IsInt() {
		return json.Number(f.Text('f', 0))
	}
	return json.Number(f.Text('g', -1))
}

func sliceToJSON(elems []attr.Value) (any, bool) {
	out := make([]any, len(elems))
	for i, e := range elems {
		v, ok := attrToJSON(e)
		if !ok {
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

func mapToJSON(elems map[string]attr.Value) (any, bool) {
	out := make(map[string]any, len(elems))
	for k, e := range elems {
		v, ok := attrToJSON(e)
		if !ok {
			return nil, false
		}
		out[k] = v
	}
	return out, true
}

// jsonEqual compares decoded JSON, comparing numbers by value.
func jsonEqual(a, b any) bool {
	switch a := a.(type) {
	case json.Number:
		bn, ok := b.(json.Number)
		if !ok {
			return false
		}
		af, _, errA := big.ParseFloat(a.String(), 10, 512, big.ToNearestEven)
		bf, _, errB := big.ParseFloat(bn.String(), 10, 512, big.ToNearestEven)
		return errA == nil && errB == nil && af.Cmp(bf) == 0
	case []any:
		b, ok := b.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !jsonEqual(a[i], b[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		b, ok := b.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for k, av := range a {
			bv, ok := b[k]
			if !ok || !jsonEqual(av, bv) {
				return false
			}
		}
		return true
	}
	return a == b
}

// variableRequests converts variables for the API; values must be known.
func variableRequests(variables types.Dynamic) ([]*resend.TemplateVariable, diag.Diagnostics) {
	var diags diag.Diagnostics
	var out []*resend.TemplateVariable
	for i, e := range variableElements(variables) {
		o, ok := e.(types.Object)
		if !ok || o.IsNull() || o.IsUnknown() {
			continue
		}
		key, _ := o.Attributes()["key"].(types.String)
		typ, _ := o.Attributes()["type"].(types.String)
		v := &resend.TemplateVariable{Key: key.ValueString(), Type: resend.VariableType(typ.ValueString())}
		if fb, has := o.Attributes()["fallback_value"]; has && !fb.IsNull() {
			j, ok := attrToJSON(fb)
			if !ok {
				diags.AddAttributeError(path.Root("variables"), "Unknown fallback value",
					fmt.Sprintf("The fallback value of variable %d is not known yet, so it cannot be sent to Resend.", i))
				continue
			}
			// Validation skipped values that were unknown then.
			if got, ok := matchesType(string(v.Type), unwrapDynamic(fb)); !ok {
				diags.AddAttributeError(path.Root("variables"), "Fallback value does not match the variable type",
					fmt.Sprintf("Variable %q has type %q, but its fallback_value is %s.", key.ValueString(), typ.ValueString(), got))
				continue
			}
			v.FallbackValue = j
		}
		out = append(out, v)
	}
	return out, diags
}

// unwrapDynamic returns the value inside a dynamic value, or v itself.
func unwrapDynamic(v attr.Value) attr.Value {
	if d, ok := v.(types.Dynamic); ok {
		return d.UnderlyingValue()
	}
	return v
}

// replyToList returns the addresses of a reply_to list.
func replyToList(ctx context.Context, replyTo types.List, diags *diag.Diagnostics) []string {
	var addrs []string
	diags.Append(replyTo.ElementsAs(ctx, &addrs, false)...)
	return addrs
}

// replyToRequest returns the reply_to to send: nil (omitted) for none.
func replyToRequest(ctx context.Context, replyTo types.List, diags *diag.Diagnostics) any {
	var addrs []string
	diags.Append(replyTo.ElementsAs(ctx, &addrs, false)...)
	if len(addrs) == 0 {
		return nil
	}
	return addrs
}

// listTemplates returns up to max templates in the account, newest first;
// max <= 0 means all.
func listTemplates(ctx context.Context, sdk *resend.Client, max int) ([]*resend.TemplateListItem, error) {
	return tfx.ListUpTo(ctx, max, func(ctx context.Context, opts *resend.ListOptions) ([]*resend.TemplateListItem, bool, error) {
		resp, err := sdk.Templates.ListWithContext(ctx, opts)
		if err != nil {
			return nil, false, err
		}
		return resp.Data, resp.HasMore, nil
	}, func(t *resend.TemplateListItem) string { return t.Id })
}

// variablesValidator checks the variables' shape and that known fallbacks match
// their type. The attribute is dynamic because the framework cannot put a
// dynamic value inside a list.
type variablesValidator struct{}

func (variablesValidator) Description(context.Context) string {
	return "must be a list of objects with key, type and optionally fallback_value, which must match type"
}

func (v variablesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (variablesValidator) ValidateDynamic(_ context.Context, req validator.DynamicRequest, resp *validator.DynamicResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.IsUnderlyingValueNull() ||
		req.ConfigValue.IsUnderlyingValueUnknown() {
		return
	}
	var elems []attr.Value
	switch u := req.ConfigValue.UnderlyingValue().(type) {
	case basetypes.ListValue:
		elems = u.Elements()
	case basetypes.TupleValue:
		elems = u.Elements()
	default:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid variables",
			fmt.Sprintf("Attribute %s must be a list of objects with key, type and optionally fallback_value, got %s.",
				req.Path, strings.ToLower(req.ConfigValue.UnderlyingValue().Type(context.Background()).String())))
		return
	}
	seen := map[string]bool{}
	for i, e := range elems {
		p := req.Path.AtListIndex(i)
		if e.IsUnknown() {
			continue
		}
		o, ok := e.(types.Object)
		if !ok || o.IsNull() {
			resp.Diagnostics.AddAttributeError(p, "Invalid variable", "Each variable must be an object with key, type and optionally fallback_value.")
			continue
		}
		attrs := o.Attributes()
		for name := range attrs {
			if name != "key" && name != "type" && name != "fallback_value" {
				resp.Diagnostics.AddAttributeError(p, "Invalid variable",
					fmt.Sprintf("A variable has the attributes key, type and fallback_value, not %q.", name))
			}
		}
		key, typ := variableString(attrs["key"]), variableString(attrs["type"])
		resp.Diagnostics.Append(checkVariableString(p.AtMapKey("key"), "key", attrs, nil)...)
		resp.Diagnostics.Append(checkVariableString(p.AtMapKey("type"), "type", attrs, variableTypes)...)
		if key.known && key.value != "" {
			if seen[key.value] {
				resp.Diagnostics.AddAttributeError(p.AtMapKey("key"), "Duplicate variable", fmt.Sprintf("Variable %q is declared more than once.", key.value))
			}
			seen[key.value] = true
		}
		fb, has := attrs["fallback_value"]
		if !has || !typ.known || fb.IsNull() || fb.IsUnknown() {
			continue
		}
		if d, isDyn := fb.(types.Dynamic); isDyn {
			if d.IsNull() || d.IsUnknown() || d.IsUnderlyingValueUnknown() {
				continue
			}
			fb = d.UnderlyingValue()
		}
		if got, ok := matchesType(typ.value, fb); !ok {
			resp.Diagnostics.AddAttributeError(p.AtMapKey("fallback_value"),
				"Fallback value does not match the variable type",
				fmt.Sprintf("Variable %q has type %q, but its fallback_value is %s.", key.value, typ.value, got))
		}
	}
}

type knownString struct {
	value string
	known bool
}

// variableString returns v if it is a known string.
func variableString(v attr.Value) knownString {
	s, ok := v.(types.String)
	if !ok || s.IsNull() || s.IsUnknown() {
		return knownString{}
	}
	return knownString{value: s.ValueString(), known: true}
}

// checkVariableString checks a variable's key or type is a present string,
// and one of allowed when non-nil.
func checkVariableString(p path.Path, name string, attrs map[string]attr.Value, allowed []string) diag.Diagnostics {
	var diags diag.Diagnostics
	v, has := attrs[name]
	if !has || v.IsNull() {
		diags.AddAttributeError(p, "Missing variable "+name, fmt.Sprintf("Every variable needs a %s.", name))
		return diags
	}
	if v.IsUnknown() {
		return diags
	}
	s, ok := v.(types.String)
	switch {
	case !ok:
		diags.AddAttributeError(p, "Invalid variable "+name, fmt.Sprintf("The %s of a variable must be a string.", name))
	case s.ValueString() == "":
		diags.AddAttributeError(p, "Invalid variable "+name, fmt.Sprintf("The %s of a variable must be at least 1 character long.", name))
	case allowed != nil && !slices.Contains(allowed, s.ValueString()):
		diags.AddAttributeError(p, "Invalid variable "+name,
			fmt.Sprintf("The %s of a variable must be one of %s, got %q.", name, strings.Join(allowed, ", "), s.ValueString()))
	}
	return diags
}

// matchesType reports whether v fits type typ, describing v if not. Unknown
// values pass.
func matchesType(typ string, v attr.Value) (string, bool) {
	if v.IsNull() || v.IsUnknown() {
		return "", true
	}
	var kind string
	switch v.(type) {
	case basetypes.StringValue:
		kind = "string"
	case basetypes.NumberValue:
		kind = "number"
	case basetypes.BoolValue:
		kind = "boolean"
	case basetypes.ObjectValue, basetypes.MapValue:
		kind = "object"
	case basetypes.ListValue, basetypes.TupleValue:
		kind = "list"
	default:
		kind = strings.ToLower(v.Type(context.Background()).String())
	}
	return "a " + kind, kind == typ
}
