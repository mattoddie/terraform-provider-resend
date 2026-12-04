package tfx

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// LowercaseEqualType is a string type whose values are equal ignoring case,
// for email-like attributes the API lower-cases. Model fields must be
// tfx.LowercaseEqualValue.
type LowercaseEqualType struct {
	basetypes.StringType
}

var (
	_ basetypes.StringTypable                    = LowercaseEqualType{}
	_ basetypes.StringValuableWithSemanticEquals = LowercaseEqualValue{}
)

func (t LowercaseEqualType) Equal(o attr.Type) bool {
	other, ok := o.(LowercaseEqualType)
	return ok && t.StringType.Equal(other.StringType)
}

func (t LowercaseEqualType) String() string { return "tfx.LowercaseEqualType" }

func (t LowercaseEqualType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return LowercaseEqualValue{StringValue: in}, nil
}

func (t LowercaseEqualType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	v, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	sv, ok := v.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", v)
	}
	return LowercaseEqualValue{StringValue: sv}, nil
}

func (t LowercaseEqualType) ValueType(context.Context) attr.Value { return LowercaseEqualValue{} }

// LowercaseEqualValue is the value of a LowercaseEqualType attribute.
type LowercaseEqualValue struct {
	basetypes.StringValue
}

// NewLowercaseEqualValue returns a known LowercaseEqualValue.
func NewLowercaseEqualValue(s string) LowercaseEqualValue {
	return LowercaseEqualValue{StringValue: basetypes.NewStringValue(s)}
}

// NewLowercaseEqualNull returns a null LowercaseEqualValue.
func NewLowercaseEqualNull() LowercaseEqualValue {
	return LowercaseEqualValue{StringValue: basetypes.NewStringNull()}
}

// NewLowercaseEqualUnknown returns an unknown LowercaseEqualValue.
func NewLowercaseEqualUnknown() LowercaseEqualValue {
	return LowercaseEqualValue{StringValue: basetypes.NewStringUnknown()}
}

func (v LowercaseEqualValue) Equal(o attr.Value) bool {
	other, ok := o.(LowercaseEqualValue)
	return ok && v.StringValue.Equal(other.StringValue)
}

func (v LowercaseEqualValue) Type(context.Context) attr.Type { return LowercaseEqualType{} }

// StringSemanticEquals reports whether the two values are equal ignoring case.
func (v LowercaseEqualValue) StringSemanticEquals(_ context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	other, ok := newValuable.(LowercaseEqualValue)
	if !ok {
		diags.AddError("Semantic equality check error",
			fmt.Sprintf("Expected value type %T but got %T. This is a bug in the provider.", v, newValuable))
		return false, diags
	}
	return strings.EqualFold(v.ValueString(), other.ValueString()), diags
}
