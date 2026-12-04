package segment

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestFilterValue(t *testing.T) {
	prior := jsontypes.NewNormalizedValue(`{ "b": 1, "a": 2 }`)
	for _, tc := range []struct {
		name     string
		raw      string
		prior    jsontypes.Normalized
		want     jsontypes.Normalized
		warnings int
	}{
		{"absent", ``, jsontypes.NewNormalizedNull(), jsontypes.NewNormalizedNull(), 0},
		{"null", `null`, prior, jsontypes.NewNormalizedNull(), 0},
		{"empty object", `{}`, jsontypes.NewNormalizedNull(), jsontypes.NewNormalizedNull(), 0},
		{"compacted", `{ "a": 2,  "b": 1 }`, jsontypes.NewNormalizedNull(), jsontypes.NewNormalizedValue(`{"a":2,"b":1}`), 0},
		{"equivalent prior kept", `{"a":2,"b":1}`, prior, prior, 0},
		{"different prior replaced", `{"a":3}`, prior, jsontypes.NewNormalizedValue(`{"a":3}`), 0},
		{"invalid JSON warns", `{"a":`, prior, jsontypes.NewNormalizedNull(), 1},
	} {
		var diags diag.Diagnostics
		got := filterValue(json.RawMessage(tc.raw), tc.prior, &diags)
		if !got.Equal(tc.want) || diags.WarningsCount() != tc.warnings || diags.HasError() {
			t.Errorf("%s: got %v (diags %v), want %v with %d warnings", tc.name, got, diags, tc.want, tc.warnings)
		}
	}
}
