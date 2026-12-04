package template

import (
	"context"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func variable(key, typ, fallback string) resendx.TemplateVariable {
	v := resendx.TemplateVariable{Key: key, Type: typ}
	if fallback != "" {
		v.FallbackValue = json.RawMessage(fallback)
	}
	return v
}

func obj(attrs map[string]attr.Value) attr.Value { return objectOf(attrs) }

// TestVariablesValue_KeepsWhatWasWritten checks that variables read from the
// API are the prior value, unchanged, when they mean the same.
func TestVariablesValue_KeepsWhatWasWritten(t *testing.T) {
	bigNumber, _, _ := big.ParseFloat("0.1", 10, 512, big.ToNearestEven)
	prior := types.DynamicValue(types.ListValueMust(
		types.ObjectType{AttrTypes: map[string]attr.Type{"key": types.StringType, "type": types.StringType, "fallback_value": types.NumberType}},
		[]attr.Value{types.ObjectValueMust(
			map[string]attr.Type{"key": types.StringType, "type": types.StringType, "fallback_value": types.NumberType},
			map[string]attr.Value{"key": types.StringValue("N"), "type": types.StringValue("number"), "fallback_value": types.NumberValue(bigNumber)},
		)},
	))
	got := variablesValue([]resendx.TemplateVariable{variable("N", "number", "0.10")}, prior)
	if !got.Equal(prior) {
		t.Errorf("got %v, want the prior list unchanged", got)
	}

	// A fallback null in the API and left out of the configuration is the same.
	noFallback := types.DynamicValue(types.TupleValueMust([]attr.Type{types.ObjectType{AttrTypes: map[string]attr.Type{
		"key": types.StringType, "type": types.StringType,
	}}}, []attr.Value{obj(map[string]attr.Value{"key": types.StringValue("A"), "type": types.StringValue("string")})}))
	if got := variablesValue([]resendx.TemplateVariable{variable("A", "string", "null")}, noFallback); !got.Equal(noFallback) {
		t.Errorf("got %v, want the prior tuple unchanged", got)
	}
}

func TestVariablesValue_DriftAndEmpty(t *testing.T) {
	prior := types.DynamicValue(types.TupleValueMust([]attr.Type{types.ObjectType{AttrTypes: map[string]attr.Type{
		"key": types.StringType, "type": types.StringType, "fallback_value": types.StringType,
	}}}, []attr.Value{obj(map[string]attr.Value{
		"key": types.StringValue("A"), "type": types.StringValue("string"), "fallback_value": types.StringValue("x"),
	})}))
	got := variablesValue([]resendx.TemplateVariable{variable("A", "string", `"changed"`)}, prior)
	if got.Equal(prior) {
		t.Error("a changed fallback came back as the prior value")
	}
	if c, _ := canonicalVariables(got); len(c) != 1 || c[0].(map[string]any)["fallback_value"] != "changed" {
		t.Errorf("got %v, want the API's fallback", got)
	}

	if got := variablesValue(nil, types.DynamicNull()); !got.IsNull() {
		t.Errorf("no variables = %v, want null", got)
	}
	empty := types.DynamicValue(types.TupleValueMust(nil, nil))
	if got := variablesValue(nil, empty); !got.Equal(empty) {
		t.Errorf("no variables with an empty prior = %v, want the prior", got)
	}
	if got := variablesValue(nil, prior); !got.IsNull() {
		t.Errorf("no variables with a non-empty prior = %v, want null", got)
	}
}

func TestVariablesEqual(t *testing.T) {
	list := func(fallback attr.Value) types.Dynamic {
		attrs := map[string]attr.Value{"key": types.StringValue("A"), "type": types.StringValue("string")}
		if fallback != nil {
			attrs["fallback_value"] = fallback
		}
		return types.DynamicValue(types.TupleValueMust([]attr.Type{obj(attrs).Type(context.Background())}, []attr.Value{obj(attrs)}))
	}
	if !variablesEqual(list(nil), list(types.StringNull())) {
		t.Error("a missing and a null fallback differ")
	}
	if variablesEqual(list(types.StringValue("a")), list(types.StringValue("b"))) {
		t.Error("different fallbacks are equal")
	}
	if !variablesEqual(types.DynamicNull(), types.DynamicValue(types.TupleValueMust(nil, nil))) {
		t.Error("null and empty differ")
	}
}

func TestMatchesType(t *testing.T) {
	obj := types.ObjectValueMust(map[string]attr.Type{"a": types.StringType}, map[string]attr.Value{"a": types.StringValue("x")})
	tuple := types.TupleValueMust([]attr.Type{types.StringType}, []attr.Value{types.StringValue("x")})
	for _, c := range []struct {
		typ   string
		v     attr.Value
		match bool
	}{
		{"string", types.StringValue("x"), true},
		{"string", types.NumberValue(big.NewFloat(1)), false},
		{"number", types.NumberValue(big.NewFloat(1)), true},
		{"boolean", types.BoolValue(true), true},
		{"boolean", types.StringValue("true"), false},
		{"object", obj, true},
		{"object", types.MapValueMust(types.StringType, map[string]attr.Value{"a": types.StringValue("x")}), true},
		{"object", tuple, false},
		{"list", tuple, true},
		{"list", types.ListValueMust(types.StringType, []attr.Value{types.StringValue("x")}), true},
		{"list", obj, false},
		{"string", types.StringUnknown(), true},
		{"number", types.StringNull(), true},
	} {
		if _, ok := matchesType(c.typ, c.v); ok != c.match {
			t.Errorf("matchesType(%q, %v) = %v, want %v", c.typ, c.v, ok, c.match)
		}
	}
}

func TestJSONEqual_NumbersByValue(t *testing.T) {
	dec := func(s string) any {
		var v any
		d := json.NewDecoder(stringsReader(s))
		d.UseNumber()
		if err := d.Decode(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if !jsonEqual(dec(`{"a":[1.0,2]}`), dec(`{"a":[1,2.00]}`)) {
		t.Error("1.0 and 1 differ")
	}
	if jsonEqual(dec(`{"a":[1]}`), dec(`{"a":[1,2]}`)) || jsonEqual(dec(`"1"`), dec(`1`)) {
		t.Error("different JSON is equal")
	}
}

func stringsReader(s string) *strings.Reader { return strings.NewReader(s) }

// TestVariablesValue_OrderDoesNotMatter checks that variables the API lists in
// another order than the configuration are not a change.
func TestVariablesValue_OrderDoesNotMatter(t *testing.T) {
	prior := types.DynamicValue(types.TupleValueMust(
		[]attr.Type{objectOf(map[string]attr.Value{"key": types.StringValue("B"), "type": types.StringValue("string")}).Type(context.Background()),
			objectOf(map[string]attr.Value{"key": types.StringValue("A"), "type": types.StringValue("string")}).Type(context.Background())},
		[]attr.Value{
			objectOf(map[string]attr.Value{"key": types.StringValue("B"), "type": types.StringValue("string")}),
			objectOf(map[string]attr.Value{"key": types.StringValue("A"), "type": types.StringValue("string")}),
		}))
	got := variablesValue([]resendx.TemplateVariable{variable("A", "string", ""), variable("B", "string", "")}, prior)
	if !got.Equal(prior) {
		t.Errorf("got %v, want the prior value", got)
	}
}

// TestVariablesValue_NullInsideFallbackFitsState checks that a fallback with a
// null inside, which has no static type, can be saved in state.
func TestVariablesValue_NullInsideFallbackFitsState(t *testing.T) {
	ctx := context.Background()
	var sresp resource.SchemaResponse
	NewTemplateResource().Schema(ctx, resource.SchemaRequest{}, &sresp)
	state := tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(sresp.Schema.Type().TerraformType(ctx), nil)}

	m := templateModel{
		templateFields: templateFields{ReplyTo: types.ListNull(types.StringType)},
		Publish:        types.BoolValue(true),
	}
	m.setFromAPI(resendx.Template{ID: "t", Name: "n", HTML: "x", Variables: []resendx.TemplateVariable{variable("O", "object", `{"a":null,"b":[null,1]}`)}})
	if diags := state.Set(ctx, &m); diags.HasError() {
		t.Fatalf("saving state: %v", diags)
	}
	var back templateModel
	if diags := state.Get(ctx, &back); diags.HasError() {
		t.Fatalf("reading state: %v", diags)
	}
	if !back.Variables.Equal(m.Variables) {
		t.Errorf("state round trip = %v, want %v", back.Variables, m.Variables)
	}
}
