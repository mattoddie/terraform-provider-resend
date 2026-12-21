// Package automation implements Resend automations, workflows of steps that
// an event starts: the resend_automation resource, the resend_automation,
// resend_automations and resend_automation_runs data sources, the
// resend_automation list resource and the resend_automation_stop,
// resend_automation_duplicate and resend_automation_run_cancel actions.
package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// stepTypes are the step types Resend documents.
var stepTypes = []string{
	resend.AutomationStepTypeTrigger, resend.AutomationStepTypeSendEmail, resend.AutomationStepTypeDelay,
	resend.AutomationStepTypeWaitForEvent, resend.AutomationStepTypeCondition, resend.AutomationStepTypeContactUpdate,
	resend.AutomationStepTypeContactDelete, resend.AutomationStepTypeAddToSegment,
}

// maxSteps is the most steps an automation may have.
const maxSteps = 150

// defaultConnection is the type of a connection that has none.
const defaultConnection = resend.AutomationConnectionTypeDefault

// automationModel is the model of the resend_automation resource and data
// source.
type automationModel struct {
	ID          types.String         `tfsdk:"id"`
	Name        types.String         `tfsdk:"name"`
	Enabled     types.Bool           `tfsdk:"enabled"`
	Steps       jsontypes.Normalized `tfsdk:"steps"`
	Connections jsontypes.Normalized `tfsdk:"connections"`
	CreatedAt   types.String         `tfsdk:"created_at"`
}

// setFromAPI copies what the API returns for an automation, keeping m's steps
// and connections as written when they mean the same as the API's.
func (m *automationModel) setFromAPI(a resendx.Automation, diags *diag.Diagnostics) {
	m.ID = types.StringValue(a.ID)
	m.Name = types.StringValue(a.Name)
	m.Enabled = enabledFromStatus(a, diags)
	m.Steps = graphValue("steps", a.Steps, m.Steps, canonicalSteps, stepsEquivalent, diags)
	m.Connections = graphValue("connections", a.Connections, m.Connections, canonicalConnections, connectionsEquivalent, diags)
	m.CreatedAt = types.StringValue(a.CreatedAt)
}

// setAfterWrite is setFromAPI for the read-back after a create or update:
// name, enabled, steps and connections stay as planned, as Terraform
// requires. If the read-back means something else, a warning says so and the
// next refresh shows it as drift.
func (m *automationModel) setAfterWrite(a resendx.Automation, diags *diag.Diagnostics) {
	plannedName, plannedEnabled := m.Name, m.Enabled
	plannedSteps, plannedConnections := m.Steps, m.Connections
	m.setFromAPI(a, diags)
	if known(plannedName) && !m.Name.Equal(plannedName) {
		diags.AddAttributeWarning(path.Root("name"), "Automation name read back differently",
			fmt.Sprintf("Resend accepted the automation's name %q but returns %q. The configured name is kept in "+
				"state; the next plan shows the difference.", plannedName.ValueString(), m.Name.ValueString()))
		m.Name = plannedName
	}
	if known(plannedEnabled) && !m.Enabled.Equal(plannedEnabled) {
		diags.AddAttributeWarning(path.Root("enabled"), "Automation status read back differently",
			fmt.Sprintf("Resend accepted enabled = %t but reports the automation as %s. The configured value is "+
				"kept in state; the next plan shows the difference.", plannedEnabled.ValueBool(), a.Status))
		m.Enabled = plannedEnabled
	}
	for _, v := range []struct {
		attr          string
		planned, read jsontypes.Normalized
	}{{"steps", plannedSteps, m.Steps}, {"connections", plannedConnections, m.Connections}} {
		if !v.read.Equal(v.planned) {
			diags.AddAttributeWarning(path.Root(v.attr), "Automation "+v.attr+" read back differently",
				fmt.Sprintf("Resend accepted the automation's %s but returns them differently:\n\n%s\n\nThe configured "+
					"value is kept in state; the next plan shows the difference. If Resend fills in defaults, add them "+
					"to the configuration.", v.attr, v.read.ValueString()))
		}
	}
	m.Steps, m.Connections = plannedSteps, plannedConnections
}

// known reports whether v is neither null nor unknown.
func known(v attr.Value) bool { return !v.IsNull() && !v.IsUnknown() }

// status maps enabled to the API's status.
func status(enabled types.Bool) string {
	if enabled.ValueBool() {
		return resend.AutomationStatusEnabled
	}
	return resend.AutomationStatusDisabled
}

// graphValue returns prior when it is known and means the same as the API's
// raw steps or connections, otherwise the API's in canonical form. An
// unreadable API value keeps prior with a warning.
func graphValue(
	attr string, raw json.RawMessage, prior jsontypes.Normalized,
	canonical func(json.RawMessage) (string, error), equivalent func(a, b string) bool,
	diags *diag.Diagnostics,
) jsontypes.Normalized {
	api, err := canonical(raw)
	if err != nil {
		diags.AddAttributeWarning(path.Root(attr), "Unreadable automation "+attr,
			fmt.Sprintf("Resend returned automation %s that the provider cannot read (%v); the previous value is kept.", attr, err))
		if prior.IsUnknown() {
			return jsontypes.NewNormalizedNull()
		}
		return prior
	}
	if !prior.IsNull() && !prior.IsUnknown() && equivalent(prior.ValueString(), api) {
		return prior
	}
	return jsontypes.NewNormalizedValue(api)
}

// decodeArray decodes a JSON array of objects, keeping numbers exact.
func decodeArray(raw []byte) ([]map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("no value")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var items []map[string]any
	if err := dec.Decode(&items); err != nil {
		return nil, err
	}
	if items == nil {
		return nil, fmt.Errorf("null instead of an array")
	}
	return items, nil
}

// marshal encodes v compactly with sorted keys, as Terraform's jsonencode
// does.
func marshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

// canonicalSteps keeps a step's key, type and config (as the SDK's
// AutomationStepResponse), dropping anything else the API adds.
func canonicalSteps(raw json.RawMessage) (string, error) {
	steps, err := decodeArray(raw)
	if err != nil {
		return "", err
	}
	out := make([]map[string]any, len(steps))
	for i, s := range steps {
		step := map[string]any{"key": s["key"], "type": s["type"]}
		if c, ok := s["config"]; ok {
			step["config"] = c
		}
		out[i] = step
	}
	return marshal(out)
}

// canonicalConnections keeps from, to and type (as the SDK's
// AutomationConnection), leaving out a default type as it is usually written.
func canonicalConnections(raw json.RawMessage) (string, error) {
	conns, err := decodeArray(raw)
	if err != nil {
		return "", err
	}
	out := make([]map[string]any, len(conns))
	for i, c := range conns {
		conn := map[string]any{"from": c["from"], "to": c["to"]}
		if t, ok := c["type"].(string); ok && t != "" && t != defaultConnection {
			conn["type"] = t
		}
		out[i] = conn
	}
	return marshal(out)
}

// decodeLoose decodes a JSON array of objects for comparison, keeping
// numbers as json.Number for jsonEqual.
func decodeLoose(s string) ([]map[string]any, bool) {
	items, err := decodeArray([]byte(s))
	return items, err == nil
}

// stepsEquivalent reports whether two step arrays mean the same automation:
// in order, comparing only key, type and config. A missing or null config
// equals an empty one, and a top-level config key null on one side and
// missing on the other is no difference, so API defaults filled in as null
// plan no change.
func stepsEquivalent(a, b string) bool {
	as, okA := decodeLoose(a)
	bs, okB := decodeLoose(b)
	if !okA || !okB || len(as) != len(bs) {
		return false
	}
	for i := range as {
		if !sameString(as[i]["key"], bs[i]["key"]) || !sameString(as[i]["type"], bs[i]["type"]) ||
			!configEquivalent(as[i]["config"], bs[i]["config"]) {
			return false
		}
	}
	return true
}

// sameString reports whether a and b are equal strings.
func sameString(a, b any) bool {
	as, okA := a.(string)
	bs, okB := b.(string)
	return okA && okB && as == bs
}

// jsonEqual compares two decoded JSON values; numbers (json.Number) compare
// by value, exactly, so 1 equals 1.0 but large integers that differ do not.
func jsonEqual(a, b any) bool {
	switch av := a.(type) {
	case json.Number:
		bv, ok := b.(json.Number)
		if !ok {
			return false
		}
		ac, okA := canonicalNumber(av.String())
		bc, okB := canonicalNumber(bv.String())
		return okA && okB && ac == bc
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, e := range av {
			f, has := bv[k]
			if !has || !jsonEqual(e, f) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !jsonEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	case string, bool, nil:
		return a == b
	}
	return false
}

// jsonNumber matches a JSON number: sign, integer part, fraction, exponent.
var jsonNumber = regexp.MustCompile(`^(-?)(0|[1-9][0-9]*)(?:\.([0-9]+))?(?:[eE]([+-]?[0-9]+))?$`)

// canonicalNumber returns a JSON number as significant digits and the power
// of ten of the last one ("-15e-1" for -1.50), equal exactly when values are.
// Unlike big.Rat it never expands the exponent, so 1e999999999 is cheap.
func canonicalNumber(s string) (string, bool) {
	m := jsonNumber.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	sign, digits := m[1], m[2]+m[3]
	exp := new(big.Int)
	if m[4] != "" {
		if _, ok := exp.SetString(strings.TrimPrefix(m[4], "+"), 10); !ok {
			return "", false
		}
	}
	exp.Sub(exp, big.NewInt(int64(len(m[3]))))
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		return "0", true
	}
	trimmed := strings.TrimRight(digits, "0")
	exp.Add(exp, big.NewInt(int64(len(digits)-len(trimmed))))
	return sign + trimmed + "e" + exp.String(), true
}

func configEquivalent(a, b any) bool {
	am, okA := asObject(a)
	bm, okB := asObject(b)
	if !okA || !okB {
		return jsonEqual(a, b)
	}
	for k, av := range am {
		bv, has := bm[k]
		if !has {
			if av != nil {
				return false
			}
			continue
		}
		if !jsonEqual(av, bv) {
			return false
		}
	}
	for k, bv := range bm {
		if _, has := am[k]; !has && bv != nil {
			return false
		}
	}
	return true
}

// asObject returns a config as an object; null is an empty one.
func asObject(v any) (map[string]any, bool) {
	if v == nil {
		return map[string]any{}, true
	}
	m, ok := v.(map[string]any)
	return m, ok
}

// connectionsEquivalent reports whether two connection arrays have the same
// edges in any order. A missing or empty type is the default; keys other than
// from, to and type are ignored.
func connectionsEquivalent(a, b string) bool {
	as, okA := decodeLoose(a)
	bs, okB := decodeLoose(b)
	if !okA || !okB || len(as) != len(bs) {
		return false
	}
	return slices.Equal(edges(as), edges(bs))
}

// edges returns connections as sorted "from\x00to\x00type" strings.
func edges(conns []map[string]any) []string {
	out := make([]string, len(conns))
	for i, c := range conns {
		t, _ := c["type"].(string)
		if t == "" {
			t = defaultConnection
		}
		out[i] = strings.Join([]string{fmt.Sprint(c["from"]), fmt.Sprint(c["to"]), t}, "\x00")
	}
	slices.Sort(out)
	return out
}

// listAutomations returns up to max automations, newest first, with the given
// status ("" for any); max <= 0 means all. Items carry no steps or connections.
func listAutomations(ctx context.Context, c *clients.Clients, statusFilter string, max int) ([]resend.AutomationListItem, error) {
	return tfx.ListUpTo(ctx, max, func(ctx context.Context, opts *resend.ListOptions) ([]resend.AutomationListItem, bool, error) {
		o := &resend.ListAutomationsOptions{Limit: opts.Limit, After: opts.After, Before: opts.Before}
		if statusFilter != "" {
			o.Status = &statusFilter
		}
		resp, err := c.SDK.Automations.ListWithOptions(ctx, o)
		return resp.Data, resp.HasMore, err
	}, func(a resend.AutomationListItem) string { return a.Id })
}

// enabledFromStatus maps the status to enabled. An unknown status warns and
// counts as not enabled, so a new API status does not break refresh.
func enabledFromStatus(a resendx.Automation, diags *diag.Diagnostics) types.Bool {
	switch a.Status {
	case resend.AutomationStatusEnabled:
		return types.BoolValue(true)
	case resend.AutomationStatusDisabled:
	default:
		diags.AddWarning("Unexpected automation status",
			fmt.Sprintf("Resend reports the status %q for automation %s, not %q or %q. The provider treats it as not enabled.",
				a.Status, a.ID, resend.AutomationStatusEnabled, resend.AutomationStatusDisabled))
	}
	return types.BoolValue(false)
}
