package tfx

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// DynamicObject converts a dynamic object or map value to a JSON object (see
// JSONValue). Null is nil. what names the value in errors ("the payload").
func DynamicObject(ctx context.Context, v types.Dynamic, what string) (map[string]any, error) {
	if v.IsNull() || v.IsUnderlyingValueNull() {
		return nil, nil
	}
	if v.IsUnknown() || v.IsUnderlyingValueUnknown() {
		return nil, fmt.Errorf("%s is not known", what)
	}
	tf, err := v.UnderlyingValue().ToTerraformValue(ctx)
	if err != nil {
		return nil, err
	}
	if !IsObjectType(tf.Type()) {
		return nil, fmt.Errorf("%s must be an object (or a map), not %s", what, tf.Type())
	}
	out, err := JSONValue(tf)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", what, err)
	}
	return out.(map[string]any), nil
}

// IsObjectType reports whether t is an object or a map type.
func IsObjectType(t tftypes.Type) bool {
	return t.Is(tftypes.Object{}) || t.Is(tftypes.Map{})
}

// JSONValue converts a known Terraform value to JSON: objects and maps to
// objects, lists, sets and tuples to arrays, numbers to exact json.Number.
// Null is nil.
func JSONValue(v tftypes.Value) (any, error) {
	if !v.IsFullyKnown() {
		return nil, fmt.Errorf("the value is not known")
	}
	if v.IsNull() {
		return nil, nil
	}
	t := v.Type()
	switch {
	case t.Is(tftypes.String):
		var s string
		err := v.As(&s)
		return s, err
	case t.Is(tftypes.Bool):
		var b bool
		err := v.As(&b)
		return b, err
	case t.Is(tftypes.Number):
		f := new(big.Float)
		if err := v.As(&f); err != nil {
			return nil, err
		}
		if f.IsInt() {
			return json.Number(f.Text('f', 0)), nil
		}
		return json.Number(f.Text('g', -1)), nil
	case IsObjectType(t):
		var m map[string]tftypes.Value
		if err := v.As(&m); err != nil {
			return nil, err
		}
		out := make(map[string]any, len(m))
		for k, e := range m {
			ev, err := JSONValue(e)
			if err != nil {
				return nil, err
			}
			out[k] = ev
		}
		return out, nil
	case t.Is(tftypes.List{}), t.Is(tftypes.Set{}), t.Is(tftypes.Tuple{}):
		var l []tftypes.Value
		if err := v.As(&l); err != nil {
			return nil, err
		}
		out := make([]any, len(l))
		for i, e := range l {
			ev, err := JSONValue(e)
			if err != nil {
				return nil, err
			}
			out[i] = ev
		}
		return out, nil
	}
	return nil, fmt.Errorf("unsupported value of type %s", t)
}
