package broadcast_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

const broadcastAddr = "resend_broadcast.test"

var (
	updateAction = []plancheck.PlanCheck{plancheck.ExpectResourceAction(broadcastAddr, plancheck.ResourceActionUpdate)}
	replaceAct   = []plancheck.PlanCheck{plancheck.ExpectResourceAction(broadcastAddr, plancheck.ResourceActionDestroyBeforeCreate)}
	emptyPlan    = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func attr(addr, name string, want knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(addr, tfjsonpath.New(name), want)
}

func TestAccBroadcast_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.broadcast(name, "Hello", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "id", knownvalue.NotNull()),
					attr(broadcastAddr, "name", str(name)),
					attr(broadcastAddr, "subject", str("Hello")),
					attr(broadcastAddr, "from", str(c.from)),
					attr(broadcastAddr, "status", str("draft")),
					attr(broadcastAddr, "created_at", knownvalue.NotNull()),
					attr(broadcastAddr, "reply_to", knownvalue.Null()),
					attr(broadcastAddr, "preview_text", knownvalue.Null()),
					attr(broadcastAddr, "html", knownvalue.Null()),
					attr(broadcastAddr, "text", knownvalue.Null()),
					attr(broadcastAddr, "topic_id", knownvalue.Null()),
					statecheck.CompareValuePairs(broadcastAddr, tfjsonpath.New("segment_id"), "resend_segment.seg", tfjsonpath.New("id"), compare.ValuesSame()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// TestAccBroadcast_content creates a broadcast with every optional argument.
func TestAccBroadcast_content(t *testing.T) {
	c := newConfig(t)
	name, topic := acctest.RandomName(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.broadcast(name, "Hello", fullArgs) + topicConfig(topic),
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "reply_to", knownvalue.ListExact([]knownvalue.Check{str("a@example.com"), str("b@example.com")})),
					attr(broadcastAddr, "preview_text", str("Preview")),
					attr(broadcastAddr, "html", str("<p>Hi</p>")),
					attr(broadcastAddr, "text", str("Hi")),
					attr(broadcastAddr, "topic_id", knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// fullArgs sets every optional argument; it needs topicConfig.
const fullArgs = `  reply_to     = ["a@example.com", "b@example.com"]
  preview_text = "Preview"
  html         = "<p>Hi</p>"
  text         = "Hi"
  topic_id     = resend_topic.t.id`

func topicConfig(name string) string {
	return fmt.Sprintf(`
resource "resend_topic" "t" {
  name                 = %q
  default_subscription = "opt_in"
}
`, name)
}

func TestAccBroadcast_identity(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: c.broadcast(name, "Hello", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(broadcastAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(broadcastAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    broadcastAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// TestAccBroadcast_update changes every argument that can change in place,
// then clears the optional ones (except text, which is kept), all in place.
func TestAccBroadcast_update(t *testing.T) {
	c := newConfig(t)
	name, renamed, topic := acctest.RandomName(t), acctest.RandomName(t), acctest.RandomName(t)
	other := c
	other.from = "Other <news@example.org>"
	sameID := statecheck.CompareValue(compare.ValuesSame())
	sameCreated := statecheck.CompareValue(compare.ValuesSame())
	steps := []resource.TestStep{
		{
			Config: c.broadcast(name, "Hello", ""),
			ConfigStateChecks: []statecheck.StateCheck{
				sameID.AddStateValue(broadcastAddr, tfjsonpath.New("id")),
				sameCreated.AddStateValue(broadcastAddr, tfjsonpath.New("created_at")),
			},
		},
		{
			Config:           c.broadcast(renamed, "Hello again", fullArgs) + topicConfig(topic),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: []statecheck.StateCheck{
				sameID.AddStateValue(broadcastAddr, tfjsonpath.New("id")),
				sameCreated.AddStateValue(broadcastAddr, tfjsonpath.New("created_at")),
				attr(broadcastAddr, "name", str(renamed)),
				attr(broadcastAddr, "subject", str("Hello again")),
				attr(broadcastAddr, "reply_to", knownvalue.ListExact([]knownvalue.Check{str("a@example.com"), str("b@example.com")})),
				attr(broadcastAddr, "preview_text", str("Preview")),
				attr(broadcastAddr, "html", str("<p>Hi</p>")),
				attr(broadcastAddr, "text", str("Hi")),
				attr(broadcastAddr, "topic_id", knownvalue.NotNull()),
				attr(broadcastAddr, "status", str("draft")),
			},
		},
		{
			// Changing the others, the sender and the lists' contents.
			Config: c.broadcast(renamed, "Hello again", `  reply_to     = ["c@example.com"]
  preview_text = "Other"
  html         = "<p>Bye</p>"
  text         = "Bye"
  topic_id     = resend_topic.t.id`) + topicConfig(topic),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: []statecheck.StateCheck{
				attr(broadcastAddr, "reply_to", knownvalue.ListExact([]knownvalue.Check{str("c@example.com")})),
				attr(broadcastAddr, "html", str("<p>Bye</p>")),
			},
		},
		{
			// Removing the optional arguments clears them, in place.
			Config:           c.broadcast(renamed, "Hello again", "") + topicConfig(topic),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: []statecheck.StateCheck{
				sameID.AddStateValue(broadcastAddr, tfjsonpath.New("id")),
				attr(broadcastAddr, "reply_to", knownvalue.Null()),
				attr(broadcastAddr, "preview_text", knownvalue.Null()),
				attr(broadcastAddr, "html", knownvalue.Null()),
				// text is kept when it is no longer configured.
				attr(broadcastAddr, "text", str("Bye")),
				attr(broadcastAddr, "topic_id", knownvalue.Null()),
			},
		},
	}
	if acctest.UsingFake() {
		// Another sender needs another verified domain against the real API.
		steps = append(steps, resource.TestStep{
			// The sender changes in place too.
			Config:           other.broadcast(renamed, "Hello again", "") + topicConfig(topic),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
		})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

// TestAccBroadcast_emptyReplyTo checks that reply_to = [], as from an empty
// variable, is kept although Resend returns no reply-to addresses.
func TestAccBroadcast_emptyReplyTo(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	empty := attr(broadcastAddr, "reply_to", knownvalue.ListExact([]knownvalue.Check{}))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            c.broadcast(name, "Hello", `  reply_to = []`),
				ConfigPlanChecks:  resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{empty},
			},
			{
				Config:           c.broadcast(name, "Hello", `  reply_to = ["a@example.com"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "reply_to", knownvalue.ListExact([]knownvalue.Check{str("a@example.com")})),
				},
			},
			{
				Config:            c.broadcast(name, "Hello", `  reply_to = []`),
				ConfigPlanChecks:  resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{empty},
			},
		},
	})
}

// TestAccBroadcast_updateSegment moves a draft to another segment in place.
func TestAccBroadcast_updateSegment(t *testing.T) {
	c := newConfig(t)
	name, other := acctest.RandomName(t), acctest.RandomName(t)
	moved := fmt.Sprintf(`
resource "resend_segment" "other" {
  name = %q
}

resource "resend_broadcast" "test" {
  segment_id = resend_segment.other.id
  from       = %q
  name       = %q
  subject    = "Hello"
}
`, other, c.from, name) + c.segmentOnly()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: c.broadcast(name, "Hello", "")},
			{
				Config:           moved,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(broadcastAddr, tfjsonpath.New("segment_id"), "resend_segment.other", tfjsonpath.New("id"), compare.ValuesSame()),
				},
			},
		},
	})
}

func TestAccBroadcast_validation(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      c.broadcast(name, "", ""),
				ExpectError: regexp.MustCompile(`Attribute subject string length must be at least 1`),
			},
			{
				Config:      c.base(`  subject = "x"`),
				ExpectError: regexp.MustCompile(`The argument "from" is required`),
			},
			{
				Config:      c.broadcast(name, "x", `  html = ""`),
				ExpectError: regexp.MustCompile(`Attribute html string length must be at least 1`),
			},
			{
				Config:      c.broadcast(name, "x", `  reply_to = [""]`),
				ExpectError: regexp.MustCompile(`(?s)reply_to.*string length must be at least 1`),
			},
		},
	})
}

func TestAccBroadcast_import(t *testing.T) {
	c := newConfig(t)
	name, topic := acctest.RandomName(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: c.broadcast(name, "Hello", fullArgs) + topicConfig(topic)},
			{
				ResourceName:      broadcastAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    broadcastAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportPlanChecks: resource.ImportPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:    broadcastAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "d91cd9bd-1176-453e-8fc1-35364d380206",
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccBroadcast_generateConfig(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: c.broadcast(name, "Hello", "")},
			{
				ResourceName:    broadcastAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccBroadcast_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the broadcast behind Terraform's back through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: c.broadcast(name, "Hello", "")},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.BroadcastsCollection, fakeBroadcastID(t, name)) {
						t.Fatalf("broadcast %s not found in the fake", name)
					}
				},
				Config: c.broadcast(name, "Hello", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(broadcastAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccBroadcast_createReadBackFails checks that when reading a new
// broadcast back fails, the apply errors, the broadcast is saved to state and
// tainted, and the next apply replaces it: the account ends with one
// broadcast, not two.
func TestAccBroadcast_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	cfg := c.broadcast(name, "Hello", "")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext("GET", "/broadcasts/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new broadcast`),
			},
			{
				PreConfig: func() {
					if n := countBroadcasts(name); n != 1 {
						t.Fatalf("%d broadcasts after the failed create, want the 1 that was created", n)
					}
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAct},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countBroadcasts(name); n != 1 {
							return fmt.Errorf("%d broadcasts with the name, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccBroadcast_updateReadBackFails checks that when reading a broadcast
// back after an update fails, the apply errors but state holds the new
// subject, so the next plan is empty.
func TestAccBroadcast_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: c.broadcast(name, "Hello", "")},
			{
				PreConfig: func() {
					// The refresh before the apply reads the broadcast too;
					// fail the read that follows the update.
					acctest.Fake().FailAfter("PATCH", "/broadcasts/", "GET", "/broadcasts/", 422, nil, failBody)
				},
				Config:      c.broadcast(name, "Changed", ""),
				ExpectError: regexp.MustCompile(`Reading broadcast after update`),
			},
			{
				Config:           c.broadcast(name, "Changed", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "subject", str("Changed")),
				},
			},
		},
	})
}

// TestAccBroadcast_generatedText checks that a text that Resend generates from
// html is not a change: the plan is empty on a draft, when html changes the
// text follows it, and the plan is empty on a broadcast that was sent.
func TestAccBroadcast_generatedText(t *testing.T) {
	acctest.SkipIfReal(t, "turns on text generation in the fake")
	acctest.Fake().GenerateBroadcastText(true)
	t.Cleanup(func() { acctest.Fake().GenerateBroadcastText(false) })
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config:           c.sentHTMLConfig(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				// After the send, with a generated text in state.
				Config:           c.sentHTMLConfig(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "status", str("sent")),
				},
			},
		},
	})
}

// TestAccBroadcast_generatedTextDraft is TestAccBroadcast_generatedText for a
// draft, whose html changes.
func TestAccBroadcast_generatedTextDraft(t *testing.T) {
	acctest.SkipIfReal(t, "turns on text generation in the fake")
	acctest.Fake().GenerateBroadcastText(true)
	t.Cleanup(func() { acctest.Fake().GenerateBroadcastText(false) })
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.broadcast(name, "Hello", `  html = "<p>One</p>"`),
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "text", str("One")),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				Config:           c.broadcast(name, "Hello", `  html = "<p>One</p>"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
			},
			{
				Config:           c.broadcast(name, "Hello", `  html = "<p>Two</p>"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "text", str("Two")),
				},
			},
			{
				// A text of your own wins, and is kept when removed.
				Config:           c.broadcast(name, "Hello", "  html = \"<p>Two</p>\"\n  text = \"Mine\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "text", str("Mine")),
				},
			},
		},
	})
}

// sentConfig is a broadcast that the resend_broadcast_send action sends as
// soon as it is created.
func (c testConfig) sentConfig(name, subject string) string {
	return c.broadcast(name, subject, "") + trigger("send", "action.resend_broadcast_send.test") + `
action "resend_broadcast_send" "test" {
  config {
    broadcast_id = resend_broadcast.test.id
  }
}
`
}

// TestAccBroadcast_changeAfterSendErrors checks that a broadcast that was sent
// shows its status without planning anything while the configuration is
// unchanged, and that planning a change to it is an error.
func TestAccBroadcast_changeAfterSendErrors(t *testing.T) {
	acctest.SkipIfReal(t, "sends a real broadcast to the segment")
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config:           c.sentConfig(name, "Hello"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				// Unchanged: the status is read, and nothing is planned.
				Config:           c.sentConfig(name, "Hello"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					attr(broadcastAddr, "status", str("sent")),
				},
			},
			{
				Config:      c.sentConfig(name, "Changed"),
				ExpectError: regexp.MustCompile(`(?s)Broadcast\s+\S+\s+has\s+status\s+sent;\s+only\s+drafts\s+can\s+be\s+changed\.\s+Remove\s+it\s+from\s+configuration\s+or\s+use\s+resend_broadcast_duplicate\.`),
			},
		},
	})
}

// TestAccBroadcast_destroyAfterSendWarns checks that destroying a broadcast
// that was sent succeeds, and leaves it in Resend, which deletes drafts only.
// The warning is checked by TestBroadcastDelete_sentWarns, since acceptance
// tests cannot see warnings.
func TestAccBroadcast_destroyAfterSendWarns(t *testing.T) {
	acctest.SkipIfReal(t, "sends a real broadcast to the segment")
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: c.sentConfig(name, "Hello")},
			{
				// The broadcast and the trigger are no longer configured.
				Config: c.segmentOnly(),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(broadcastAddr, plancheck.ResourceActionDestroy)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						_, b, ok := fakeBroadcast(name)
						if !ok || b["status"] != "sent" {
							return fmt.Errorf("the sent broadcast is %v in the fake, want it kept as sent", b)
						}
						return nil
					}),
				},
			},
		},
	})
}

// sentHTMLConfig is sentConfig for a broadcast with html and no text.
func (c testConfig) sentHTMLConfig(name string) string {
	return c.broadcast(name, "Hello", `  html = "<p>Hi</p>"`) + trigger("send", "action.resend_broadcast_send.test") + `
action "resend_broadcast_send" "test" {
  config {
    broadcast_id = resend_broadcast.test.id
  }
}
`
}
