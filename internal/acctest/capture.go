package acctest

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
)

// Captured holds a string attribute that a step's Capture check reads from
// state, for a later step's checks (Value) to compare against: a query step
// cannot refer to managed resources, so its checks name IDs this way.
type Captured struct{ value string }

// Capture is a state check that stores the string attribute attr of the
// resource at addr in c.
func Capture(addr, attr string, c *Captured) statecheck.StateCheck {
	return captureCheck{addr: addr, attr: attr, into: c}
}

type captureCheck struct {
	addr, attr string
	into       *Captured
}

func (c captureCheck) CheckState(_ context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	if req.State == nil || req.State.Values == nil || req.State.Values.RootModule == nil {
		resp.Error = fmt.Errorf("capturing %s.%s: no state", c.addr, c.attr)
		return
	}
	for _, r := range req.State.Values.RootModule.Resources {
		if r.Address != c.addr {
			continue
		}
		v, ok := r.AttributeValues[c.attr].(string)
		if !ok {
			resp.Error = fmt.Errorf("capturing %s.%s: not a string: %v", c.addr, c.attr, r.AttributeValues[c.attr])
			return
		}
		c.into.value = v
		return
	}
	resp.Error = fmt.Errorf("capturing %s.%s: resource not in state", c.addr, c.attr)
}

// Value is a known-value check that a string equals the captured value, as
// it is when the check runs.
func (c *Captured) Value() knownvalue.Check { return capturedCheck{c} }

type capturedCheck struct{ c *Captured }

func (k capturedCheck) CheckValue(v any) error {
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("expected a string, got %T", v)
	}
	if s != k.c.value {
		return fmt.Errorf("expected value %q for the captured check, got %q", k.c.value, s)
	}
	return nil
}

func (k capturedCheck) String() string { return k.c.value }
