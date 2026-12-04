package webhook_test

import (
	"errors"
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

const hookAddr = "resend_webhook.test"

// importIgnore lists the attributes an import leaves null: the trigger is
// configuration only.
var importIgnore = []string{"rotate_signing_secret_trigger"}

var secretPattern = regexp.MustCompile(`^whsec_\S+`)

func TestAccWebhook_basic(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.delivered", "email.bounced"]`, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("endpoint"), knownvalue.StringExact(endpoint)),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("events"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("email.delivered"), knownvalue.StringExact("email.bounced"),
					})),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("enabled"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("rotate_signing_secret_trigger"), knownvalue.Null()),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("signing_secret"), knownvalue.StringRegexp(secretPattern)),
					statecheck.ExpectSensitiveValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccWebhook_identity checks the resource identity and import by
// identity, which need Terraform 1.12.
func TestAccWebhook_identity(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(hookAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(hookAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    hookAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccWebhook_update(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	moved := endpointFor(t, "/moved")
	update := []plancheck.PlanCheck{plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionUpdate)}
	empty := []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	sameID, sameSecret := statecheck.CompareValue(compare.ValuesSame()), statecheck.CompareValue(compare.ValuesSame())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(hookAddr, tfjsonpath.New("id")),
					sameSecret.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
			{
				// Each attribute changes in place and keeps the signing secret.
				Config:           webhookConfig(moved, `["email.sent"]`, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: update, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("endpoint"), knownvalue.StringExact(moved)),
					sameID.AddStateValue(hookAddr, tfjsonpath.New("id")),
					sameSecret.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
			{
				Config:           webhookConfig(moved, `["email.sent", "email.complained"]`, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: update, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("events"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("email.sent"), knownvalue.StringExact("email.complained"),
					})),
					sameID.AddStateValue(hookAddr, tfjsonpath.New("id")),
					sameSecret.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
			{
				Config:           webhookConfig(moved, `["email.sent", "email.complained"]`, "  enabled = false"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: update, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("enabled"), knownvalue.Bool(false)),
					sameID.AddStateValue(hookAddr, tfjsonpath.New("id")),
					sameSecret.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
		},
	})
}

// TestAccWebhook_disable checks that enabled maps to the API status: a
// webhook created disabled, and one disabled and enabled again.
func TestAccWebhook_disable(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	events := `["email.sent"]`
	update := []plancheck.PlanCheck{plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionUpdate)}
	enabled := func(want bool) resource.TestStep {
		extra := ""
		if !want {
			extra = "  enabled = false"
		}
		return resource.TestStep{
			Config: webhookConfig(endpoint, events, extra) + `
data "resend_webhook" "read" {
  id = resend_webhook.test.id
}
`,
			ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("enabled"), knownvalue.Bool(want)),
				statecheck.ExpectKnownValue("data.resend_webhook.read", tfjsonpath.New("enabled"), knownvalue.Bool(want)),
			},
		}
	}
	reenable := enabled(true)
	reenable.ConfigPlanChecks.PreApply = update
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// Created disabled: the API has no status on create, so the
			// provider updates the new webhook.
			enabled(false),
			reenable,
			{
				Config: webhookConfig(endpoint, events, "  enabled = false"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             update,
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccWebhook_driftedStatus checks that a webhook disabled outside
// Terraform is planned back to enabled.
func TestAccWebhook_driftedStatus(t *testing.T) {
	acctest.SkipIfReal(t, "disables the webhook directly in the fake")
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: webhookConfig(endpoint, `["email.sent"]`, "")},
			{
				PreConfig: func() {
					c := acctest.Fake().Collection(fakeresend.WebhooksCollection)
					id := fakeWebhookID(t, endpoint)
					h, _ := c.Get(id)
					h["status"] = "disabled"
					c.Put(id, h)
				},
				Config: webhookConfig(endpoint, `["email.sent"]`, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("enabled"), knownvalue.Bool(true)),
				},
			},
		},
	})
}

func TestAccWebhook_rotateSecret(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	moved := endpointFor(t, "/moved")
	update := []plancheck.PlanCheck{plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionUpdate)}
	empty := []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	sameID := statecheck.CompareValue(compare.ValuesSame())
	// Each rotation yields a secret that differs from the one before it.
	rotatedOnce, rotatedTwice := statecheck.CompareValue(compare.ValuesDiffer()), statecheck.CompareValue(compare.ValuesDiffer())
	// The secret rotated in step 3 is still there after step 4.
	kept := statecheck.CompareValue(compare.ValuesSame())
	events := `["email.sent"]`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Setting the trigger on create does not rotate the new secret.
				PreConfig: resetRequests,
				Config:    webhookConfig(endpoint, events, `  rotate_signing_secret_trigger = "v1"`),
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("POST", "/webhooks/[^/]+/signing-secret/rotate", 0),
					sameID.AddStateValue(hookAddr, tfjsonpath.New("id")),
					rotatedOnce.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
			{
				PreConfig: resetRequests,
				Config:    webhookConfig(endpoint, events, `  rotate_signing_secret_trigger = "v2"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(hookAddr, tfjsonpath.New("signing_secret")),
					},
					PostApplyPostRefresh: empty,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("POST", "/webhooks/[^/]+/signing-secret/rotate", 1),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("rotate_signing_secret_trigger"), knownvalue.StringExact("v2")),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("signing_secret"), knownvalue.StringRegexp(secretPattern)),
					sameID.AddStateValue(hookAddr, tfjsonpath.New("id")),
					rotatedOnce.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
					rotatedTwice.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
			{
				// Rotating in the same apply as other changes: one update and
				// one rotation, and the new secret is in state.
				PreConfig: resetRequests,
				Config:    webhookConfig(moved, `["email.sent", "email.bounced"]`, "  enabled = false\n  rotate_signing_secret_trigger = \"v3\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             update,
					PostApplyPostRefresh: empty,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("PATCH", "/webhooks/[^/]+", 1),
					expectRequests("POST", "/webhooks/[^/]+/signing-secret/rotate", 1),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("endpoint"), knownvalue.StringExact(moved)),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("enabled"), knownvalue.Bool(false)),
					sameID.AddStateValue(hookAddr, tfjsonpath.New("id")),
					rotatedTwice.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
					kept.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
			{
				// Without a trigger change the secret stays put.
				PreConfig: resetRequests,
				Config:    webhookConfig(moved, `["email.sent"]`, "  enabled = false\n  rotate_signing_secret_trigger = \"v3\""),
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("POST", "/webhooks/[^/]+/signing-secret/rotate", 0),
					kept.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
		},
	})
}

// failBody is the response of a rejected PATCH; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`

// TestAccWebhook_createDisableFails checks that when the PATCH that disables
// a new webhook fails, the apply errors, the webhook is saved to state (as
// enabled, which it is) and tainted, and the next apply replaces it: the
// account ends with one webhook, not two.
func TestAccWebhook_createDisableFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	endpoint := endpointFor(t, "/hooks")
	cfg := webhookConfig(endpoint, `["email.sent"]`, "  enabled = false")
	count := func() int {
		n := 0
		for _, h := range acctest.Fake().Collection(fakeresend.WebhooksCollection).List() {
			if h["endpoint"] == endpoint {
				n++
			}
		}
		return n
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext("PATCH", "/webhooks/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Disabling the new webhook`),
			},
			{
				PreConfig: func() {
					if n := count(); n != 1 {
						t.Fatalf("%d webhooks after the failed create, want the 1 that was created", n)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("enabled"), knownvalue.Bool(false)),
					acctest.CheckFunc(func() error {
						if n := count(); n != 1 {
							return fmt.Errorf("%d webhooks with the endpoint, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccWebhook_updateRotateFails checks that when the rotation in an update
// fails, the other changes are saved, the old trigger and secret are kept,
// and the next apply rotates, once, without repeating the other changes.
func TestAccWebhook_updateRotateFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	endpoint := endpointFor(t, "/hooks")
	moved := endpointFor(t, "/moved")
	cfg2 := webhookConfig(moved, `["email.sent"]`, `  rotate_signing_secret_trigger = "v2"`)
	rotated := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, `  rotate_signing_secret_trigger = "v1"`),
				ConfigStateChecks: []statecheck.StateCheck{
					rotated.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
			{
				PreConfig: func() {
					acctest.Fake().FailNext("POST", "/webhooks/", 422, nil, failBody)
				},
				Config:      cfg2,
				ExpectError: regexp.MustCompile(`Rotating webhook signing secret`),
			},
			{
				PreConfig: func() {
					h, _ := acctest.Fake().Collection(fakeresend.WebhooksCollection).Get(fakeWebhookID(t, moved))
					if h["endpoint"] != moved {
						t.Fatal("the endpoint change was not made")
					}
					resetRequests()
				},
				Config: cfg2,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(hookAddr, tfjsonpath.New("signing_secret")),
					},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					// The endpoint was saved by the failed apply, so only
					// the rotation is left to do.
					expectRequests("PATCH", "/webhooks/[^/]+", 0),
					expectRequests("POST", "/webhooks/[^/]+/signing-secret/rotate", 1),
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("rotate_signing_secret_trigger"), knownvalue.StringExact("v2")),
					rotated.AddStateValue(hookAddr, tfjsonpath.New("signing_secret")),
				},
			},
		},
	})
}

func TestAccWebhook_import(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		// Import blocks need Terraform 1.5.
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, ""),
			},
			{
				ResourceName:            hookAddr,
				ImportState:             true,
				ImportStateKind:         resource.ImportCommandWithID,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: importIgnore,
			},
			{
				ResourceName:    hookAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
		},
	})
}

// TestAccWebhook_importThenRotate checks that an import reads the webhook's
// signing_secret, and that setting the trigger on an imported webhook
// rotates it.
func TestAccWebhook_importThenRotate(t *testing.T) {
	acctest.SkipIfReal(t, "creates the webhook to import directly in the fake")
	endpoint := endpointFor(t, "/hooks")
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					id = acctest.Fake().Collection(fakeresend.WebhooksCollection).Create(map[string]any{
						"endpoint": endpoint, "events": []string{"email.sent"}, "status": "enabled",
						"signing_secret": "whsec_old", "created_at": "2026-01-02T03:04:05.000000+00:00",
					})
				},
				Config:             webhookConfig(endpoint, `["email.sent"]`, ""),
				ResourceName:       hookAddr,
				ImportState:        true,
				ImportStateKind:    resource.ImportCommandWithID,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return id, nil },
				ImportStatePersist: true,
			},
			{
				// No change to configure: nothing to do, the secret is the one
				// Resend holds.
				Config:           webhookConfig(endpoint, `["email.sent"]`, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("signing_secret"), knownvalue.StringExact("whsec_old")),
				},
			},
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, `  rotate_signing_secret_trigger = "now"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("signing_secret"), knownvalue.StringRegexp(secretPattern)),
				},
				Check: resource.TestCheckResourceAttrWith(hookAddr, "signing_secret", func(v string) error {
					if v == "whsec_old" {
						return errors.New("signing_secret was not rotated")
					}
					return nil
				}),
			},
		},
	})
}

// TestAccWebhook_secretRotatedOutside checks that a secret rotated outside
// Terraform is read back on refresh, so state never keeps a stale secret.
func TestAccWebhook_secretRotatedOutside(t *testing.T) {
	acctest.SkipIfReal(t, "rotates the secret directly in the fake")
	endpoint := endpointFor(t, "/hooks")
	cfg := webhookConfig(endpoint, `["email.sent"]`, "")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					c := acctest.Fake().Collection(fakeresend.WebhooksCollection)
					id := fakeWebhookID(t, endpoint)
					h, _ := c.Get(id)
					h["signing_secret"] = "whsec_rotated_elsewhere"
					c.Put(id, h)
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("signing_secret"), knownvalue.StringExact("whsec_rotated_elsewhere")),
				},
			},
		},
	})
}

func TestAccWebhook_generateConfig(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, ""),
			},
			{
				ResourceName:    hookAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccWebhook_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the webhook behind Terraform's back through the fake")
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, ""),
			},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.WebhooksCollection, fakeWebhookID(t, endpoint)) {
						t.Fatalf("webhook %s not found in the fake", endpoint)
					}
				},
				Config: webhookConfig(endpoint, `["email.sent"]`, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(hookAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestAccWebhook_validation(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      webhookConfig("http://example.com/hooks", `["email.sent"]`, ""),
				ExpectError: regexp.MustCompile(`(?s)endpoint.*https`),
			},
			{
				Config:      webhookConfig("https://", `["email.sent"]`, ""),
				ExpectError: regexp.MustCompile(`(?s)endpoint.*host`),
			},
			{
				Config:      webhookConfig(endpoint, `[]`, ""),
				ExpectError: regexp.MustCompile(`(?s)events.*at least 1`),
			},
		},
	})
}

// TestAccWebhook_unknownEventSentAsIs checks that an event name the provider
// does not know is sent as it is (the warning itself is covered by
// TestKnownEventsValidator). The real API rejects such names, so this runs
// against the fake.
func TestAccWebhook_unknownEventSentAsIs(t *testing.T) {
	acctest.SkipIfReal(t, "the real API rejects event names it does not know")
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config:    webhookConfig(endpoint, `["email.sent", "email.invented"]`, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("events"), knownvalue.SetExact([]knownvalue.Check{
						knownvalue.StringExact("email.sent"), knownvalue.StringExact("email.invented"),
					})),
					acctest.CheckFunc(func() error {
						for _, r := range acctest.Fake().Requests() {
							if r.Method == "POST" && r.Path == "/webhooks" {
								if !regexp.MustCompile(`"email\.invented"`).Match(r.Body) {
									return errors.New("the create request did not carry the unknown event")
								}
								return nil
							}
						}
						return errors.New("no create request recorded")
					}),
				},
			},
		},
	})
}
