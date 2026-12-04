package broadcast_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func actionCase(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps:                    steps,
	})
}

// afterData reads the broadcast, in the step after an action runs: Terraform
// 1.14 can read a data source before an action in the same apply has run.
const afterData = `
data "resend_broadcast" "after" {
  id = resend_broadcast.test.id
}
`

const afterAddr = "data.resend_broadcast.after"

// TestAccBroadcast_sendAction sends a draft broadcast with the
// resend_broadcast_send action, which needs Terraform 1.14.
func TestAccBroadcast_sendAction(t *testing.T) {
	acctest.SkipIfReal(t, "sends a real broadcast to the segment")
	c := newConfig(t)
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{
			Config: c.broadcast(name, "Hello", ""),
			ConfigStateChecks: []statecheck.StateCheck{
				attr(broadcastAddr, "status", str("draft")),
			},
		},
		resource.TestStep{
			PreConfig: resetRequests,
			Config:    c.sentConfig(name, "Hello"),
			ConfigStateChecks: []statecheck.StateCheck{
				expectRequests("POST", "/broadcasts/[^/]+/send", 1),
				acctest.CheckFunc(func() error {
					_, b, _ := fakeBroadcast(name)
					if b["scheduled_at"] != nil {
						return fmt.Errorf("scheduled_at = %v, want a broadcast sent at once", b["scheduled_at"])
					}
					return nil
				}),
			},
		},
		resource.TestStep{
			PreConfig: resetRequests,
			Config:    c.sentConfig(name, "Hello") + afterData,
			ConfigStateChecks: []statecheck.StateCheck{
				expectRequests("POST", "/broadcasts/[^/]+/send", 0),
				attr(afterAddr, "status", str("sent")),
			},
		},
	)
}

// TestAccBroadcast_sendActionScheduled schedules a broadcast, and cancels it
// again with resend_broadcast_cancel.
func TestAccBroadcast_sendActionScheduled(t *testing.T) {
	acctest.SkipIfReal(t, "sends a real broadcast to the segment")
	c := newConfig(t)
	name := acctest.RandomName(t)
	schedule := c.broadcast(name, "Hello", "") + trigger("schedule", "action.resend_broadcast_send.test") + `
action "resend_broadcast_send" "test" {
  config {
    broadcast_id = resend_broadcast.test.id
    scheduled_at = "in 1 hour"
  }
}
`
	cancel := schedule + trigger("cancel", "action.resend_broadcast_cancel.test") + `
action "resend_broadcast_cancel" "test" {
  config {
    broadcast_id = resend_broadcast.test.id
  }
}
`
	actionCase(t,
		resource.TestStep{Config: c.broadcast(name, "Hello", "")},
		resource.TestStep{
			Config: schedule,
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					_, b, _ := fakeBroadcast(name)
					if b["scheduled_at"] != "in 1 hour" {
						return fmt.Errorf("scheduled_at = %v, want the value passed through as it is", b["scheduled_at"])
					}
					return nil
				}),
			},
		},
		resource.TestStep{
			Config: schedule + afterData,
			ConfigStateChecks: []statecheck.StateCheck{
				attr(afterAddr, "status", str("queued")),
			},
		},
		resource.TestStep{
			PreConfig: resetRequests,
			Config:    cancel,
			ConfigStateChecks: []statecheck.StateCheck{
				expectRequests("POST", "/broadcasts/[^/]+/cancel", 1),
			},
		},
		resource.TestStep{
			Config: cancel + afterData,
			ConfigStateChecks: []statecheck.StateCheck{
				attr(afterAddr, "status", str("draft")),
			},
		},
	)
}

func TestAccBroadcastSendAction_missing(t *testing.T) {
	actionCase(t, resource.TestStep{
		Config: trigger("send", "action.resend_broadcast_send.test") + `
action "resend_broadcast_send" "test" {
  config {
    broadcast_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  }
}
`,
		ExpectError: regexp.MustCompile(`Sending broadcast`),
	})
}

func TestAccBroadcastCancelAction_missing(t *testing.T) {
	actionCase(t, resource.TestStep{
		Config: trigger("cancel", "action.resend_broadcast_cancel.test") + `
action "resend_broadcast_cancel" "test" {
  config {
    broadcast_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  }
}
`,
		ExpectError: regexp.MustCompile(`Canceling broadcast`),
	})
}

// TestAccBroadcastCancelAction_notScheduled checks that canceling a draft is
// an error, which the action reports.
func TestAccBroadcastCancelAction_notScheduled(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{Config: c.broadcast(name, "Hello", "")},
		resource.TestStep{
			Config: c.broadcast(name, "Hello", "") + trigger("cancel", "action.resend_broadcast_cancel.test") + `
action "resend_broadcast_cancel" "test" {
  config {
    broadcast_id = resend_broadcast.test.id
  }
}
`,
			ExpectError: regexp.MustCompile(`Canceling broadcast`),
		},
	)
}

// TestAccBroadcastSendAction_notDraft checks that sending a broadcast twice is
// an error.
func TestAccBroadcastSendAction_notDraft(t *testing.T) {
	acctest.SkipIfReal(t, "sends a real broadcast to the segment")
	c := newConfig(t)
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{Config: c.sentConfig(name, "Hello")},
		resource.TestStep{
			Config:      c.sentConfig(name, "Hello") + trigger("again", "action.resend_broadcast_send.test"),
			ExpectError: regexp.MustCompile(`Sending broadcast`),
		},
	)
}

// TestAccBroadcastDuplicateAction_basic duplicates a broadcast that was sent
// with the resend_broadcast_duplicate action. The action reports the new ID
// only in its progress message, so the test looks for the copy in the fake, or
// in the list of broadcasts against the real API.
func TestAccBroadcastDuplicateAction_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	duplicate := c.broadcast(name, "Hello", "") + trigger("copy", "action.resend_broadcast_duplicate.test") + `
action "resend_broadcast_duplicate" "test" {
  config {
    broadcast_id = resend_broadcast.test.id
  }
}

data "resend_broadcasts" "all" {
  depends_on = [terraform_data.copy]
}
`
	copyName := name + " (copy)"
	actionCase(t,
		resource.TestStep{Config: c.broadcast(name, "Hello", "")},
		resource.TestStep{
			PreConfig: resetRequests,
			Config:    duplicate,
			ConfigStateChecks: []statecheck.StateCheck{
				expectRequests("POST", "/broadcasts/[^/]+/duplicate", 1),
				acctest.CheckFunc(func() error {
					if !acctest.UsingFake() {
						return nil
					}
					n := 0
					for _, o := range acctest.Fake().Collection(fakeresend.BroadcastsCollection).List() {
						if o["name"] == copyName {
							n++
							if o["status"] != "draft" || o["subject"] != "Hello" {
								return fmt.Errorf("the copy is %v, want a draft with the same subject", o)
							}
						}
					}
					if n != 1 {
						return fmt.Errorf("%d copies of the broadcast, want 1", n)
					}
					return nil
				}),
			},
		},
	)
}

func TestAccBroadcastDuplicateAction_missing(t *testing.T) {
	actionCase(t, resource.TestStep{
		Config: trigger("copy", "action.resend_broadcast_duplicate.test") + `
action "resend_broadcast_duplicate" "test" {
  config {
    broadcast_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  }
}
`,
		ExpectError: regexp.MustCompile(`Duplicating broadcast`),
	})
}
