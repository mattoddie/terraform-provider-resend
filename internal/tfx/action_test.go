package tfx_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-validators/actionvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// testAction is an action with attribute validators, nested attributes,
// config validators and ValidateConfig, to check RevalidateAction runs them
// all.
type testAction struct{}

var (
	_ action.ActionWithConfigValidators = testAction{}
	_ action.ActionWithValidateConfig   = testAction{}
)

func (testAction) Metadata(context.Context, action.MetadataRequest, *action.MetadataResponse) {}
func (testAction) Schema(context.Context, action.SchemaRequest, *action.SchemaResponse)       {}
func (testAction) Invoke(context.Context, action.InvokeRequest, *action.InvokeResponse)       {}

func (testAction) ConfigValidators(context.Context) []action.ConfigValidator {
	return []action.ConfigValidator{actionvalidator.ExactlyOneOf(path.MatchRoot("a"), path.MatchRoot("b"))}
}

func (testAction) ValidateConfig(ctx context.Context, req action.ValidateConfigRequest, resp *action.ValidateConfigResponse) {
	var name types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &name)...)
	if name.ValueString() == "forbidden" {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "ValidateConfig ran", "name is forbidden")
	}
}

var testActionSchema = schema.Schema{Attributes: map[string]schema.Attribute{
	"name": schema.StringAttribute{Required: true, Validators: []validator.String{stringvalidator.LengthAtLeast(3)}},
	"a":    schema.StringAttribute{Optional: true},
	"b":    schema.StringAttribute{Optional: true},
	"items": schema.ListNestedAttribute{
		Optional:   true,
		Validators: []validator.List{listvalidator.SizeAtMost(2)},
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Required: true},
			"kind": schema.StringAttribute{Optional: true, Validators: []validator.String{stringvalidator.OneOf("x", "y")}},
		}},
	},
	"single": schema.SingleNestedAttribute{
		Optional:   true,
		Validators: []validator.Object{objectvalidator.ConflictsWith(path.MatchRoot("b"))},
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Required: true},
		},
	},
	"payload": schema.DynamicAttribute{Optional: true},
}}

var (
	itemType   = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"id": tftypes.String, "kind": tftypes.String}}
	singleType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"id": tftypes.String}}
	configType = tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"name": tftypes.String, "a": tftypes.String, "b": tftypes.String,
		"items": tftypes.List{ElementType: itemType}, "single": singleType, "payload": tftypes.DynamicPseudoType,
	}}
)

func str(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

var nullStr = tftypes.NewValue(tftypes.String, nil)

func nestedItem(id, kind tftypes.Value) tftypes.Value {
	return tftypes.NewValue(itemType, map[string]tftypes.Value{"id": id, "kind": kind})
}

// actionConfig is a valid configuration with the given values replaced.
func actionConfig(overrides map[string]tftypes.Value) tfsdk.Config {
	vals := map[string]tftypes.Value{
		"name":    str("abc"),
		"a":       str("set"),
		"b":       nullStr,
		"items":   tftypes.NewValue(tftypes.List{ElementType: itemType}, nil),
		"single":  tftypes.NewValue(singleType, nil),
		"payload": tftypes.NewValue(tftypes.DynamicPseudoType, nil),
	}
	for k, v := range overrides {
		vals[k] = v
	}
	return tfsdk.Config{Raw: tftypes.NewValue(configType, vals), Schema: testActionSchema}
}

func TestRevalidateAction(t *testing.T) {
	items := func(vs ...tftypes.Value) tftypes.Value {
		return tftypes.NewValue(tftypes.List{ElementType: itemType}, vs)
	}
	cases := map[string]struct {
		overrides map[string]tftypes.Value
		want      string // a substring of the only error; empty for none
	}{
		"valid": {},
		"valid nested": {overrides: map[string]tftypes.Value{
			"items":  items(nestedItem(str("1"), str("x")), nestedItem(str("2"), nullStr)),
			"single": tftypes.NewValue(singleType, map[string]tftypes.Value{"id": str("s")}),
		}},
		"required null":           {overrides: map[string]tftypes.Value{"name": nullStr}, want: "Missing Configuration for Required Attribute"},
		"attribute validator":     {overrides: map[string]tftypes.Value{"name": str("ab")}, want: "string length must be at least 3"},
		"exactly one of, neither": {overrides: map[string]tftypes.Value{"a": nullStr}, want: "Exactly one of these attributes must be configured"},
		"exactly one of, both":    {overrides: map[string]tftypes.Value{"b": str("also")}, want: "Invalid Attribute Combination"},
		"validate config":         {overrides: map[string]tftypes.Value{"name": str("forbidden")}, want: "ValidateConfig ran"},
		"list validator": {overrides: map[string]tftypes.Value{
			"items": items(nestedItem(str("1"), nullStr), nestedItem(str("2"), nullStr), nestedItem(str("3"), nullStr)),
		}, want: "list must contain at most 2 elements"},
		"nested validator": {overrides: map[string]tftypes.Value{
			"items": items(nestedItem(str("1"), str("z"))),
		}, want: "items[0].kind value must be one of"},
		"nested required null": {overrides: map[string]tftypes.Value{
			"items": items(nestedItem(nullStr, nullStr)),
		}, want: "items[0].id attribute"},
		"single nested required null": {overrides: map[string]tftypes.Value{
			"single": tftypes.NewValue(singleType, map[string]tftypes.Value{"id": nullStr}),
		}, want: "single.id attribute"},
		"object validator with siblings": {overrides: map[string]tftypes.Value{
			"a": nullStr, "b": str("b"),
			"single": tftypes.NewValue(singleType, map[string]tftypes.Value{"id": str("s")}),
		}, want: "Attribute \"b\" cannot be specified when \"single\" is specified"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			diags := tfx.RevalidateAction(context.Background(), testAction{}, actionConfig(tc.overrides))
			if tc.want == "" {
				if diags.HasError() {
					t.Fatalf("unexpected errors: %v", diags)
				}
				return
			}
			if diags.ErrorsCount() != 1 {
				t.Fatalf("got %d errors, want 1: %v", diags.ErrorsCount(), diags)
			}
			got := diags.Errors()[0].Summary() + ": " + diags.Errors()[0].Detail()
			if !strings.Contains(got, tc.want) {
				t.Errorf("error = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}

// blockAction has only blocks: a list block whose objects have a validated
// attribute and a nested block, and a single block with an object validator.
type blockAction struct{}

func (blockAction) Metadata(context.Context, action.MetadataRequest, *action.MetadataResponse) {}
func (blockAction) Schema(context.Context, action.SchemaRequest, *action.SchemaResponse)       {}
func (blockAction) Invoke(context.Context, action.InvokeRequest, *action.InvokeResponse)       {}

var blockActionSchema = schema.Schema{Blocks: map[string]schema.Block{
	"rule": schema.ListNestedBlock{
		Validators: []validator.List{listvalidator.SizeAtMost(1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"kind": schema.StringAttribute{Required: true, Validators: []validator.String{stringvalidator.OneOf("x", "y")}},
			},
			Blocks: map[string]schema.Block{
				"inner": schema.SingleNestedBlock{
					Attributes: map[string]schema.Attribute{
						"n": schema.StringAttribute{Optional: true, Validators: []validator.String{stringvalidator.LengthAtLeast(2)}},
					},
				},
			},
		},
	},
	"opts": schema.SingleNestedBlock{
		Validators: []validator.Object{objectvalidator.AlsoRequires(path.MatchRelative().AtName("b"))},
		Attributes: map[string]schema.Attribute{
			"a": schema.StringAttribute{Optional: true},
			"b": schema.StringAttribute{Optional: true},
		},
	},
}}

var (
	innerType   = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"n": tftypes.String}}
	ruleType    = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"kind": tftypes.String, "inner": innerType}}
	optsType    = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"a": tftypes.String, "b": tftypes.String}}
	blockConfig = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"rule": tftypes.List{ElementType: ruleType}, "opts": optsType}}
)

func rule(kind, inner string) tftypes.Value {
	return tftypes.NewValue(ruleType, map[string]tftypes.Value{
		"kind":  str(kind),
		"inner": tftypes.NewValue(innerType, map[string]tftypes.Value{"n": str(inner)}),
	})
}

func TestRevalidateAction_Blocks(t *testing.T) {
	rules := func(vs ...tftypes.Value) tftypes.Value {
		return tftypes.NewValue(tftypes.List{ElementType: ruleType}, vs)
	}
	opts := func(a, b tftypes.Value) tftypes.Value {
		return tftypes.NewValue(optsType, map[string]tftypes.Value{"a": a, "b": b})
	}
	cases := map[string]struct {
		rule, opts tftypes.Value
		want       string
	}{
		"valid":                  {rule: rules(rule("x", "ok")), opts: opts(str("a"), str("b"))},
		"block list validator":   {rule: rules(rule("x", "ok"), rule("y", "ok")), opts: tftypes.NewValue(optsType, nil), want: "list must contain at most 1 elements"},
		"block attribute":        {rule: rules(rule("z", "ok")), opts: tftypes.NewValue(optsType, nil), want: "rule[0].kind value must be one of"},
		"nested block attribute": {rule: rules(rule("x", "n")), opts: tftypes.NewValue(optsType, nil), want: "rule[0].inner.n string length must be at least 2"},
		"block object validator": {rule: rules(), opts: opts(str("a"), nullStr), want: "opts.b"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			config := tfsdk.Config{
				Raw:    tftypes.NewValue(blockConfig, map[string]tftypes.Value{"rule": tc.rule, "opts": tc.opts}),
				Schema: blockActionSchema,
			}
			diags := tfx.RevalidateAction(context.Background(), blockAction{}, config)
			if tc.want == "" {
				if diags.HasError() {
					t.Fatalf("unexpected errors: %v", diags)
				}
				return
			}
			if diags.ErrorsCount() != 1 {
				t.Fatalf("got %d errors, want 1: %v", diags.ErrorsCount(), diags)
			}
			got := diags.Errors()[0].Summary() + ": " + diags.Errors()[0].Detail()
			if !strings.Contains(got, tc.want) {
				t.Errorf("error = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}
