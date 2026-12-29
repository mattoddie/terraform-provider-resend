package automation

import (
	"encoding/json"
	"testing"
)

// FuzzCanonicalSteps checks that putting steps in canonical form keeps their
// meaning. If it did not, Terraform would plan changes that are not real.
func FuzzCanonicalSteps(f *testing.F) {
	for _, s := range []string{
		"", "null", "[]", "[null]", "{}", `[{"key":"a","type":"delay"}]`,
		`[{"key":"a","type":"delay","config":null,"id":"x"}]`,
		`[{"key":"a","type":"delay","config":{"n":1.50,"big":12345678901234567890,"e":1e999999999,"z":-0.0}}]`,
		`[{"key":"<&>\u2028","type":"x","config":{"l":[1,"a",true,null,{"b":{}}]}}]`,
		`[{"key":1,"type":null}]`, `[{"key":"a","key":"b","type":"x"}] trailing`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := canonicalSteps(json.RawMessage(raw))
		if err != nil {
			return
		}
		again, err := canonicalSteps(json.RawMessage(got))
		if err != nil {
			t.Fatalf("canonical form %q of %q is unreadable: %v", got, raw, err)
		}
		if again != got {
			t.Errorf("canonical form of %q is not stable: %q, then %q", raw, got, again)
		}
		// Steps without a string key and type never compare as equal.
		steps, _ := decodeLoose(raw)
		for _, s := range steps {
			if !sameString(s["key"], s["key"]) || !sameString(s["type"], s["type"]) {
				return
			}
		}
		if !stepsEquivalent(raw, got) || !stepsEquivalent(got, raw) {
			t.Errorf("canonical form %q does not mean the same as %q", got, raw)
		}
	})
}
