package automation

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func TestStepsEquivalent(t *testing.T) {
	const base = `[{"key":"a","type":"trigger","config":{"event_name":"e"}},{"key":"b","type":"delay","config":{"duration":"1 hour"}}]`
	for _, tc := range []struct {
		name string
		b    string
		want bool
	}{
		{"same", base, true},
		{"key order and spacing", `[ {"type":"trigger", "config":{"event_name":"e"}, "key":"a"}, {"config":{"duration":"1 hour"},"type":"delay","key":"b"} ]`, true},
		{"server id ignored", `[{"id":"s1","key":"a","type":"trigger","config":{"event_name":"e"}},{"id":"s2","key":"b","type":"delay","config":{"duration":"1 hour"}}]`, true},
		{"null config key ignored", `[{"key":"a","type":"trigger","config":{"event_name":"e","filter":null}},{"key":"b","type":"delay","config":{"duration":"1 hour"}}]`, true},
		{"step order matters", `[{"key":"b","type":"delay","config":{"duration":"1 hour"}},{"key":"a","type":"trigger","config":{"event_name":"e"}}]`, false},
		{"config value differs", `[{"key":"a","type":"trigger","config":{"event_name":"e"}},{"key":"b","type":"delay","config":{"duration":"2 hours"}}]`, false},
		{"extra config key", `[{"key":"a","type":"trigger","config":{"event_name":"e","x":1}},{"key":"b","type":"delay","config":{"duration":"1 hour"}}]`, false},
		{"type differs", `[{"key":"a","type":"trigger","config":{"event_name":"e"}},{"key":"b","type":"wait_for_event","config":{"duration":"1 hour"}}]`, false},
		{"fewer steps", `[{"key":"a","type":"trigger","config":{"event_name":"e"}}]`, false},
		{"not JSON", `[`, false},
	} {
		if got := stepsEquivalent(base, tc.b); got != tc.want {
			t.Errorf("%s: stepsEquivalent = %v, want %v", tc.name, got, tc.want)
		}
		if got := stepsEquivalent(tc.b, base); got != tc.want {
			t.Errorf("%s (reversed): stepsEquivalent = %v, want %v", tc.name, got, tc.want)
		}
	}
	// A missing or null config is an empty one.
	if !stepsEquivalent(`[{"key":"d","type":"contact_delete"}]`, `[{"key":"d","type":"contact_delete","config":{}}]`) ||
		!stepsEquivalent(`[{"key":"d","type":"contact_delete","config":null}]`, `[{"key":"d","type":"contact_delete","config":{}}]`) {
		t.Error("a missing or null config should equal an empty one")
	}
	if !stepsEquivalent(`[{"key":"d","type":"delay","config":{"seconds":60}}]`, `[{"key":"d","type":"delay","config":{"seconds":60.0}}]`) {
		t.Error("60 and 60.0 should be equal")
	}
}

func TestConnectionsEquivalent(t *testing.T) {
	const base = `[{"from":"a","to":"b"},{"from":"b","to":"c","type":"timeout"}]`
	for _, tc := range []struct {
		name string
		b    string
		want bool
	}{
		{"same", base, true},
		{"order ignored", `[{"from":"b","to":"c","type":"timeout"},{"from":"a","to":"b"}]`, true},
		{"explicit default", `[{"from":"a","to":"b","type":"default"},{"to":"c","from":"b","type":"timeout"}]`, true},
		{"type differs", `[{"from":"a","to":"b"},{"from":"b","to":"c","type":"event_received"}]`, false},
		{"edge differs", `[{"from":"a","to":"c"},{"from":"b","to":"c","type":"timeout"}]`, false},
		{"fewer", `[{"from":"a","to":"b"}]`, false},
		{"duplicate edge counts", `[{"from":"a","to":"b"},{"from":"a","to":"b"}]`, false},
	} {
		if got := connectionsEquivalent(base, tc.b); got != tc.want {
			t.Errorf("%s: connectionsEquivalent = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCanonical(t *testing.T) {
	steps, err := canonicalSteps(json.RawMessage(`[{"id":"x","type":"delay","key":"w","config":{"seconds":12345678901234567890,"a":"<b>"}}]`))
	if want := "[{\"config\":{\"a\":\"\\u003cb\\u003e\",\"seconds\":12345678901234567890},\"key\":\"w\",\"type\":\"delay\"}]"; err != nil || steps != want {
		t.Errorf("canonicalSteps = %s, %v; want %s", steps, err, want)
	}
	conns, err := canonicalConnections(json.RawMessage(`[{"from":"a","to":"b","type":"default"},{"from":"b","to":"c","type":"timeout","id":"x"}]`))
	if want := `[{"from":"a","to":"b"},{"from":"b","to":"c","type":"timeout"}]`; err != nil || conns != want {
		t.Errorf("canonicalConnections = %s, %v; want %s", conns, err, want)
	}
	if _, err := canonicalSteps(json.RawMessage(`null`)); err == nil {
		t.Error("canonicalSteps(null) should fail")
	}
}

func TestGraphValue(t *testing.T) {
	prior := jsontypes.NewNormalizedValue(`[ {"to":"b", "from":"a"} ]`)
	var diags diag.Diagnostics
	if got := graphValue("connections", json.RawMessage(`[{"from":"a","to":"b","type":"default"}]`), prior,
		canonicalConnections, connectionsEquivalent, &diags); !got.Equal(prior) || diags.HasError() {
		t.Errorf("equivalent: got %v, want prior kept", got)
	}
	want := jsontypes.NewNormalizedValue(`[{"from":"a","to":"c"}]`)
	if got := graphValue("connections", json.RawMessage(`[{"from":"a","to":"c"}]`), prior,
		canonicalConnections, connectionsEquivalent, &diags); !got.Equal(want) {
		t.Errorf("different: got %v, want %v", got, want)
	}
	if got := graphValue("connections", nil, prior, canonicalConnections, connectionsEquivalent, &diags); !got.Equal(prior) ||
		diags.WarningsCount() != 1 || diags.HasError() {
		t.Errorf("unreadable: got %v (diags %v), want prior kept with a warning", got, diags)
	}
}

func TestStepsEquivalent_numbersAndOddValues(t *testing.T) {
	if stepsEquivalent(`[{"key":"d","type":"delay","config":{"n":12345678901234567890}}]`,
		`[{"key":"d","type":"delay","config":{"n":12345678901234567891}}]`) {
		t.Error("large integers that differ should not be equal")
	}
	if !stepsEquivalent(`[{"key":"d","type":"delay","config":{"n":[1e2,{"x":0.5}]}}]`,
		`[{"key":"d","type":"delay","config":{"n":[100,{"x":0.50}]}}]`) {
		t.Error("numbers equal in value should be equal, nested too")
	}
	// A key or type that is not a string (an object, say) is never equal,
	// and does not panic.
	if stepsEquivalent(`[{"key":{"a":1},"type":"delay"}]`, `[{"key":{"a":1},"type":"delay"}]`) {
		t.Error("an object key should not compare equal")
	}
}

func TestSetAfterWrite(t *testing.T) {
	planned := jsontypes.NewNormalizedValue(`[{"key":"d","type":"delay","config":{"duration":"1 hour"}}]`)
	plannedConns := jsontypes.NewNormalizedValue(`[]`)
	for _, tc := range []struct {
		name     string
		steps    string
		warnings int
	}{
		{"equivalent", `[{"key":"d","type":"delay","config":{"duration":"1 hour","x":null}}]`, 0},
		{"server default", `[{"key":"d","type":"delay","config":{"duration":"1 hour","retries":3}}]`, 1},
	} {
		m := automationModel{Steps: planned, Connections: plannedConns}
		var diags diag.Diagnostics
		m.setAfterWrite(resendx.Automation{ID: "a", Name: "n", Status: "disabled", Steps: json.RawMessage(tc.steps),
			Connections: json.RawMessage(`[]`)}, &diags)
		if !m.Steps.Equal(planned) || !m.Connections.Equal(plannedConns) || diags.WarningsCount() != tc.warnings || diags.HasError() {
			t.Errorf("%s: steps %v, connections %v, diags %v; want the planned values and %d warnings",
				tc.name, m.Steps, m.Connections, diags, tc.warnings)
		}
	}
}

// TestSetAfterWrite_NameAndEnabled checks that a read-back whose name or
// status differs from the plan keeps the planned values, as for steps, with
// a warning, instead of failing the apply with an inconsistent result.
func TestSetAfterWrite_NameAndEnabled(t *testing.T) {
	steps := `[{"key":"d","type":"delay","config":{"duration":"1 hour"}}]`
	m := automationModel{
		Name:        types.StringValue("planned"),
		Enabled:     types.BoolValue(true),
		Steps:       jsontypes.NewNormalizedValue(steps),
		Connections: jsontypes.NewNormalizedValue(`[]`),
	}
	var diags diag.Diagnostics
	m.setAfterWrite(resendx.Automation{ID: "a", Name: "other", Status: "disabled", Steps: json.RawMessage(steps),
		Connections: json.RawMessage(`[]`)}, &diags)
	if m.Name.ValueString() != "planned" || !m.Enabled.ValueBool() {
		t.Errorf("name %v, enabled %v; want the planned values", m.Name, m.Enabled)
	}
	if diags.HasError() || diags.WarningsCount() != 2 {
		t.Errorf("diags = %v, want 2 warnings", diags)
	}

	m = automationModel{
		Name:        types.StringValue("same"),
		Enabled:     types.BoolValue(false),
		Steps:       jsontypes.NewNormalizedValue(steps),
		Connections: jsontypes.NewNormalizedValue(`[]`),
	}
	diags = nil
	m.setAfterWrite(resendx.Automation{ID: "a", Name: "same", Status: "disabled", Steps: json.RawMessage(steps),
		Connections: json.RawMessage(`[]`)}, &diags)
	if diags.WarningsCount() != 0 {
		t.Errorf("matching read-back: diags = %v, want none", diags)
	}
}

func TestJSONEqual_Numbers(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"1", "1.0", true},
		{"10", "1e1", true},
		{"100", "1E+2", true},
		{"0.1", "1e-1", true},
		{"-0", "0", true},
		{"0.0e5", "0", true},
		{"-1.50", "-15e-1", true},
		{"12345678901234567890123", "12345678901234567890123.000", true},
		{"12345678901234567890123", "12345678901234567890124", false},
		{"1", "-1", false},
		{"1", "10", false},
		// Huge exponents compare without expanding the number.
		{"1e999999999", "1e999999999", true},
		{"1e999999999", "10e999999998", true},
		{"1e999999999", "1e999999998", false},
		{"1e-999999999", "0", false},
		{"1e99999999999999999999999", "1e99999999999999999999999", true},
	} {
		if got := jsonEqual(json.Number(tc.a), json.Number(tc.b)); got != tc.want {
			t.Errorf("jsonEqual(%s, %s) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
	if jsonEqual(json.Number("1x"), json.Number("1x")) {
		t.Error("jsonEqual accepted an invalid number")
	}
}
