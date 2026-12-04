package tfx

import (
	"context"
	"math/big"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// Kinds of scalar value the Resend API types its contact properties with.
const (
	ScalarString = "string"
	ScalarNumber = "number"
)

// ScalarFromAPI converts an API scalar (JSON string or number) to a value of
// kind ScalarString or ScalarNumber. A known prior (plan or state, or nil) of
// the same kind and meaning is kept, so 0.1 reads back as written, not as the
// nearest double. Wrong kinds are converted where possible (a number string
// for a number); otherwise, or for nil api, it returns nil.
func ScalarFromAPI(kind string, api any, prior attr.Value) attr.Value {
	switch kind {
	case ScalarNumber:
		var f float64
		switch v := api.(type) {
		case float64:
			f = v
		case string:
			parsed, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return nil
			}
			f = parsed
		default:
			return nil
		}
		if n, ok := prior.(basetypes.NumberValue); ok && !n.IsNull() && !n.IsUnknown() {
			if pf, _ := n.ValueBigFloat().Float64(); pf == f {
				return prior
			}
		}
		// Shortest decimal that round-trips, so 0.1 is not 0.1000000000000000055.
		bf, _, err := big.ParseFloat(strconv.FormatFloat(f, 'f', -1, 64), 10, 512, big.ToNearestEven)
		if err != nil {
			return nil
		}
		return types.NumberValue(bf)
	default:
		switch v := api.(type) {
		case string:
			return types.StringValue(v)
		case float64:
			return types.StringValue(strconv.FormatFloat(v, 'f', -1, 64))
		}
		return nil
	}
}

// ScalarToAPI converts a known string or number value to a string or
// float64. ok is false for anything else, including null and unknown.
func ScalarToAPI(v attr.Value) (out any, ok bool) {
	if v == nil || v.IsNull() || v.IsUnknown() {
		return nil, false
	}
	switch v := v.(type) {
	case basetypes.StringValue:
		return v.ValueString(), true
	case basetypes.NumberValue:
		f, _ := v.ValueBigFloat().Float64()
		return f, true
	}
	return nil, false
}

// DescribeKind names the kind of a value for an error message: "a bool", "a
// list", "an object", or "a <type>".
func DescribeKind(v attr.Value) string {
	switch v.(type) {
	case basetypes.BoolValue:
		return "a bool"
	case basetypes.ListValue, basetypes.TupleValue, basetypes.SetValue:
		return "a list"
	case basetypes.ObjectValue, basetypes.MapValue:
		return "an object"
	}
	return "a " + v.Type(context.Background()).String()
}
