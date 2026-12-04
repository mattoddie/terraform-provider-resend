package contactproperty

import (
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestFallbackValue(t *testing.T) {
	num := func(s string) types.Dynamic {
		f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
		if err != nil {
			t.Fatal(err)
		}
		return types.DynamicValue(types.NumberValue(f))
	}
	str := func(s string) types.Dynamic { return types.DynamicValue(types.StringValue(s)) }
	for _, tc := range []struct {
		name  string
		typ   string
		api   any
		prior types.Dynamic
		want  types.Dynamic
	}{
		{"none", "string", nil, types.DynamicNull(), types.DynamicNull()},
		{"string", "string", "friend", types.DynamicNull(), str("friend")},
		{"numeric string stays a string", "string", "007", types.DynamicNull(), str("007")},
		{"number", "number", float64(42), types.DynamicNull(), num("42")},
		{"decimal reads as written", "number", 0.1, types.DynamicNull(), num("0.1")},
		{"prior kept when equal", "number", 0.1, num("0.10"), num("0.10")},
		{"prior replaced when different", "number", 0.2, num("0.1"), num("0.2")},
		{"number as a string is converted", "number", "12.5", types.DynamicNull(), num("12.5")},
		{"unparsable number is null", "number", "abc", types.DynamicNull(), types.DynamicNull()},
		{"wrong kind for number is null", "number", true, types.DynamicNull(), types.DynamicNull()},
	} {
		got := fallbackValue(tc.typ, tc.api, tc.prior)
		if !got.Equal(tc.want) {
			t.Errorf("%s: fallbackValue(%q, %v) = %v, want %v", tc.name, tc.typ, tc.api, got, tc.want)
		}
	}
}

func TestIDPatternTellsIDsFromKeys(t *testing.T) {
	for id, want := range map[string]bool{
		"d91cd9bd-1176-453e-8fc1-35364d380206": true,
		"city":                                 false,
		"tfacc_abc12345":                       false,
	} {
		if got := idPattern.MatchString(id); got != want {
			t.Errorf("idPattern(%q) = %v, want %v", id, got, want)
		}
	}
}
