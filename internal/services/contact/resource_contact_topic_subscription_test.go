package contact_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

const subscriptionAddr = "resend_contact_topic_subscription.test"

var sameValue = compare.ValuesSame()

// subscriptionConfig is a contact, a topic "t" with the given default, and a
// resend_contact_topic_subscription "test" with the given subscription. With
// keep false the subscription resource is left out (so it is destroyed) but
// the contact and topic stay.
func subscriptionConfig(email, topic, defaultSubscription, subscription string, keep bool) string {
	cfg := contactConfig(email, "") + topicConfig("t", topic, defaultSubscription)
	if keep {
		cfg += `
resource "resend_contact_topic_subscription" "test" {
  contact_id   = resend_contact.test.id
  topic_id     = resend_topic.t.id
  subscription = "` + subscription + `"
}
`
	}
	return cfg
}

func subscriptionImportID(s *terraform.State) (string, error) {
	a := s.RootModule().Resources[subscriptionAddr].Primary.Attributes
	return a["contact_id"] + "/" + a["topic_id"], nil
}

func TestAccContactTopicSubscription_basic(t *testing.T) {
	email, topic := testEmail(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: subscriptionConfig(email, topic, "opt_in", "opt_out", true),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(subscriptionAddr, tfjsonpath.New("contact_id"), contactAddr, tfjsonpath.New("id"), sameValue),
					statecheck.CompareValuePairs(subscriptionAddr, tfjsonpath.New("topic_id"), "resend_topic.t", tfjsonpath.New("id"), sameValue),
					statecheck.ExpectKnownValue(subscriptionAddr, tfjsonpath.New("subscription"), str("opt_out")),
					statecheck.ExpectKnownValue(subscriptionAddr, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^[^/]+/[^/]+$`))),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

func TestAccContactTopicSubscription_update(t *testing.T) {
	email, topic := testEmail(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: subscriptionConfig(email, topic, "opt_in", "opt_out", true)},
			{
				Config: subscriptionConfig(email, topic, "opt_in", "opt_in", true),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(subscriptionAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(subscriptionAddr, tfjsonpath.New("subscription"), str("opt_in")),
				},
			},
			{
				// Another topic replaces the subscription.
				Config: contactConfig(email, "") + topicConfig("t", topic, "opt_in") + topicConfig("u", topic+"u", "opt_out") + `
resource "resend_contact_topic_subscription" "test" {
  contact_id   = resend_contact.test.id
  topic_id     = resend_topic.u.id
  subscription = "opt_in"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(subscriptionAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
			},
		},
	})
}

func TestAccContactTopicSubscription_validation(t *testing.T) {
	email, topic := testEmail(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      subscriptionConfig(email, topic, "opt_in", "maybe", true),
				ExpectError: regexp.MustCompile(`subscription value must be one of`),
			},
		},
	})
}

// TestAccContactTopicSubscription_destroyRestoresDefault checks that destroy
// restores the topic's default_subscription as read at destroy time: against
// the fake the default is changed behind Terraform's back first.
func TestAccContactTopicSubscription_destroyRestoresDefault(t *testing.T) {
	email, topic := testEmail(t), acctest.RandomName(t)
	// The topic ignores changes to default_subscription, so that the one made
	// in the fake does not plan its replacement.
	topicCfg := fmt.Sprintf(`
resource "resend_topic" "t" {
  name                 = %q
  default_subscription = "opt_in"

  lifecycle {
    ignore_changes = [default_subscription]
  }
}
`, topic)
	subscription := `
resource "resend_contact_topic_subscription" "test" {
  contact_id   = resend_contact.test.id
  topic_id     = resend_topic.t.id
  subscription = "opt_out"
}
`
	restored := "opt_in"
	if acctest.UsingFake() {
		restored = "opt_out"
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: contactConfig(email, "") + topicCfg + subscription,
				ConfigStateChecks: []statecheck.StateCheck{
					expectContactSubscription(email, "opt_out"),
				},
			},
			{
				PreConfig: func() {
					resetRequests()
					if acctest.UsingFake() {
						acctest.Fake().Patch(fakeresend.TopicsCollection, fakeIDByName(t, fakeresend.TopicsCollection, topic),
							map[string]any{"default_subscription": "opt_out"})
					}
				},
				Config: contactConfig(email, "") + topicCfg,
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("PATCH", "/contacts/[^/]+/topics", 1),
					expectContactSubscription(email, restored),
				},
			},
		},
	})
}

func TestAccContactTopicSubscription_identity(t *testing.T) {
	email, topic := testEmail(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: subscriptionConfig(email, topic, "opt_in", "opt_out", true),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(subscriptionAddr, map[string]knownvalue.Check{
						"contact_id": knownvalue.NotNull(),
						"topic_id":   knownvalue.NotNull(),
					}),
					statecheck.ExpectIdentityValueMatchesState(subscriptionAddr, tfjsonpath.New("contact_id")),
					statecheck.ExpectIdentityValueMatchesState(subscriptionAddr, tfjsonpath.New("topic_id")),
				},
			},
			{
				ResourceName:    subscriptionAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccContactTopicSubscription_import(t *testing.T) {
	email, topic := testEmail(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: subscriptionConfig(email, topic, "opt_in", "opt_out", true)},
			{
				ResourceName:      subscriptionAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateIdFunc: subscriptionImportID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      subscriptionAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: subscriptionImportID,
			},
			{
				ResourceName:    subscriptionAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "a/b/c",
				ExpectError:     regexp.MustCompile(`Invalid import ID`),
			},
		},
	})
}

func TestAccContactTopicSubscription_generateConfig(t *testing.T) {
	email, topic := testEmail(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: subscriptionConfig(email, topic, "opt_in", "opt_out", true)},
			{
				ResourceName:      subscriptionAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: subscriptionImportID,
				GenerateConfig:    true,
			},
		},
	})
}

func TestAccContactTopicSubscription_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "removes the subscription behind Terraform's back through the fake")
	email, topic := testEmail(t), acctest.RandomName(t)
	cfg := subscriptionConfig(email, topic, "opt_in", "opt_out", true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					mid := fakeresend.MembershipID(fakeContactID(t, email), fakeIDByName(t, fakeresend.TopicsCollection, topic))
					if !acctest.Fake().Delete(fakeresend.ContactTopicsCollection, mid) {
						t.Fatalf("subscription %s not found in the fake", mid)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(subscriptionAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: emptyPlan,
				},
			},
		},
	})
}

// TestAccContactTopicSubscription_dashboardEdit checks that a subscription
// changed outside Terraform shows up as drift and is set back.
func TestAccContactTopicSubscription_dashboardEdit(t *testing.T) {
	acctest.SkipIfReal(t, "edits the subscription directly in the fake")
	email, topic := testEmail(t), acctest.RandomName(t)
	cfg := subscriptionConfig(email, topic, "opt_in", "opt_out", true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					mid := fakeresend.MembershipID(fakeContactID(t, email), fakeIDByName(t, fakeresend.TopicsCollection, topic))
					acctest.Fake().Patch(fakeresend.ContactTopicsCollection, mid, map[string]any{"subscription": "opt_in"})
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(subscriptionAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{expectContactSubscription(email, "opt_out")},
			},
		},
	})
}

// TestAccContactTopicSubscription_createReadBackFails checks that when reading
// a new subscription back fails, the apply errors, and state is saved and
// tainted, so the next apply sets the subscription again.
func TestAccContactTopicSubscription_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	email, topic := testEmail(t), acctest.RandomName(t)
	cfg := subscriptionConfig(email, topic, "opt_in", "opt_out", true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailAfter("PATCH", "/contacts/", "GET", "/contacts/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new topic subscription`),
			},
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(subscriptionAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{expectContactSubscription(email, "opt_out")},
			},
		},
	})
}

// TestAccContactTopicSubscription_updateReadBackFails checks that when reading
// a subscription back after an update fails, the apply errors but state
// holds the new value, so the next plan is empty.
func TestAccContactTopicSubscription_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	email, topic := testEmail(t), acctest.RandomName(t)
	after := subscriptionConfig(email, topic, "opt_in", "opt_in", true)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: subscriptionConfig(email, topic, "opt_in", "opt_out", true)},
			{
				PreConfig: func() {
					acctest.Fake().FailAfter("PATCH", "/contacts/", "GET", "/contacts/", 422, nil, failBody)
				},
				Config:      after,
				ExpectError: regexp.MustCompile(`Reading topic subscription after update`),
			},
			{
				Config:           after,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(subscriptionAddr, tfjsonpath.New("subscription"), str("opt_in")),
				},
			},
		},
	})
}

// expectContactSubscription is a state check that the contact with the given
// email is subscribed to the test's one topic as want, read from the API.
func expectContactSubscription(email, want string) statecheck.StateCheck {
	return acctest.CheckFunc(func() error {
		c, err := acctest.Clients()
		if err != nil {
			return err
		}
		resp, err := c.SDK.Contacts.Topics.ListWithContext(context.Background(), email)
		if err != nil {
			return fmt.Errorf("listing the contact's topics: %w", err)
		}
		if len(resp.Data) != 1 || resp.Data[0].Subscription != want {
			return fmt.Errorf("contact topics = %+v, want one with subscription %s", resp.Data, want)
		}
		return nil
	})
}
