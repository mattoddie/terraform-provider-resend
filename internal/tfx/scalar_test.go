package tfx_test

import (
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestScalarToAPI(t *testing.T) {
	for _, tc := range []struct {
		in     attr.Value
		want   any
		wantOK bool
	}{
		{types.StringValue("x"), "x", true},
		{types.NumberValue(big.NewFloat(1.5)), 1.5, true},
		{types.BoolValue(true), nil, false},
		{types.StringNull(), nil, false},
		{types.NumberUnknown(), nil, false},
		{nil, nil, false},
	} {
		got, ok := tfx.ScalarToAPI(tc.in)
		if got != tc.want || ok != tc.wantOK {
			t.Errorf("ScalarToAPI(%v) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}

func TestScalarFromAPI_KeepsEquivalentPrior(t *testing.T) {
	prior := types.NumberValue(big.NewFloat(2))
	if got := tfx.ScalarFromAPI(tfx.ScalarNumber, 2.0, prior); got != prior {
		t.Errorf("got %v, want the prior value kept", got)
	}
	if got := tfx.ScalarFromAPI(tfx.ScalarString, 2.5, nil); !got.Equal(types.StringValue("2.5")) {
		t.Errorf("got %v, want \"2.5\"", got)
	}
	if got := tfx.ScalarFromAPI(tfx.ScalarNumber, "abc", nil); got != nil {
		t.Errorf("got %v, want nil", got)
	}
}
