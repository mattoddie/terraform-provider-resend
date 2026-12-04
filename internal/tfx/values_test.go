package tfx_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestStringOrNull(t *testing.T) {
	if !tfx.StringOrNull("").IsNull() {
		t.Error(`"" should be null`)
	}
	if v := tfx.StringOrNull("x"); v.IsNull() || v.ValueString() != "x" {
		t.Errorf("got %v", v)
	}
}

func TestKnownBoolPointer(t *testing.T) {
	if tfx.KnownBoolPointer(types.BoolNull()) != nil || tfx.KnownBoolPointer(types.BoolUnknown()) != nil {
		t.Error("null and unknown must give nil")
	}
	if p := tfx.KnownBoolPointer(types.BoolValue(false)); p == nil || *p {
		t.Errorf("false: got %v", p)
	}
}

func TestFullyKnown(t *testing.T) {
	known := types.MapValueMust(types.StringType, map[string]attr.Value{"a": types.StringValue("x")})
	partial := types.MapValueMust(types.StringType, map[string]attr.Value{"a": types.StringUnknown()})
	for name, tc := range map[string]struct {
		m    types.Map
		want bool
	}{
		"known":           {known, true},
		"null":            {types.MapNull(types.StringType), true},
		"unknown":         {types.MapUnknown(types.StringType), false},
		"unknown element": {partial, false},
	} {
		if got := tfx.FullyKnown(tc.m); got != tc.want {
			t.Errorf("%s: FullyKnown = %v, want %v", name, got, tc.want)
		}
	}
}

func TestSetIdentityID(t *testing.T) {
	ctx := context.Background()
	var diags diag.Diagnostics
	tfx.SetIdentityID(ctx, nil, "x", &diags) // no identity support: no-op
	s := tfx.IDIdentitySchema("The ID of the object.")
	ident := &tfsdk.ResourceIdentity{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	tfx.SetIdentityID(ctx, ident, "abc", &diags)
	var got types.String
	diags.Append(ident.GetAttribute(ctx, path.Root("id"), &got)...)
	if diags.HasError() || got.ValueString() != "abc" {
		t.Fatalf("id = %v, diags %v", got, diags)
	}
}
