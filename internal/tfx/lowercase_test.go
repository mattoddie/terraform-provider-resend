package tfx_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestLowercaseEqual_SemanticEquality(t *testing.T) {
	ctx := context.Background()
	eq, d := tfx.NewLowercaseEqualValue("A@B.com").StringSemanticEquals(ctx, tfx.NewLowercaseEqualValue("a@b.com"))
	if d.HasError() || !eq {
		t.Fatalf("A@B.com should equal a@b.com (eq=%v diags=%v)", eq, d)
	}
	eq, _ = tfx.NewLowercaseEqualValue("a@b.com").StringSemanticEquals(ctx, tfx.NewLowercaseEqualValue("c@b.com"))
	if eq {
		t.Fatal("different addresses must not be equal")
	}
}

func TestLowercaseEqual_TypeRoundTrip(t *testing.T) {
	ctx := context.Background()
	var typ attr.Type = tfx.LowercaseEqualType{}
	v, err := typ.ValueFromTerraform(ctx, tftypes.NewValue(tftypes.String, "X@Y.z"))
	if err != nil {
		t.Fatal(err)
	}
	lv, ok := v.(tfx.LowercaseEqualValue)
	if !ok || lv.ValueString() != "X@Y.z" {
		t.Fatalf("got %T %v", v, v)
	}
	if !lv.Type(ctx).Equal(typ) || lv.Equal(basetypes.NewStringValue("X@Y.z")) {
		t.Fatal("type/equality should distinguish custom from plain strings")
	}
	null, err := typ.ValueFromTerraform(ctx, tftypes.NewValue(tftypes.String, nil))
	if err != nil || !null.IsNull() {
		t.Fatalf("null: %v %v", null, err)
	}
}

type lcModel struct {
	Email tfx.LowercaseEqualValue `tfsdk:"email"`
}

func TestLowercaseEqual_AsSchemaCustomType(t *testing.T) {
	ctx := context.Background()
	s := schema.Schema{Attributes: map[string]schema.Attribute{
		"email": schema.StringAttribute{Optional: true, CustomType: tfx.LowercaseEqualType{}},
	}}
	typ := s.Type().TerraformType(ctx)
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(typ, nil)}
	if d := st.Set(ctx, &lcModel{Email: tfx.NewLowercaseEqualValue("A@B.com")}); d.HasError() {
		t.Fatal(d)
	}
	var got lcModel
	if d := st.Get(ctx, &got); d.HasError() {
		t.Fatal(d)
	}
	if got.Email.ValueString() != "A@B.com" {
		t.Fatalf("got %q", got.Email.ValueString())
	}

	// The framework uses semantic equality to keep prior state when the API
	// returns a differently-cased value.
	var diags diag.Diagnostics
	newV, d := basetypes.StringValuableWithSemanticEquals(got.Email).StringSemanticEquals(ctx, tfx.NewLowercaseEqualValue("a@b.com"))
	diags.Append(d...)
	if diags.HasError() || !newV {
		t.Fatalf("semantic equality failed: %v", diags)
	}
	attrType := s.Attributes["email"].GetType()
	if _, ok := attrType.(basetypes.StringTypable); !ok || !attrType.Equal(tfx.LowercaseEqualType{}) {
		t.Fatalf("schema attribute type = %T", attrType)
	}
}
