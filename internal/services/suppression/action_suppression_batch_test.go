package suppression_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

// actionConfig is a terraform_data "trigger" (named after key, so changing
// key replaces it) that invokes an action of the given type with the given
// config body after it is created.
func actionConfig(key, typ, body string) string {
	return fmt.Sprintf(`
resource "terraform_data" "trigger" {
  triggers_replace = %q

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.%[2]s.test]
    }
  }
}

action %[2]q "test" {
  config {
%[3]s
  }
}
`, key, typ, body)
}

// hcl renders strings as an HCL list.
func hcl(values []string) string {
	b, _ := json.Marshal(values)
	return string(b)
}

// suppressed reports whether the API under test has a suppression for email.
func suppressed(email string) (bool, error) {
	c, err := acctest.Clients()
	if err != nil {
		return false, err
	}
	_, err = c.SDK.Suppressions.GetWithContext(context.Background(), email)
	if resendx.IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// expectSuppressed is a state check that each address is suppressed (or not,
// with want false).
func expectSuppressed(want bool, emails ...string) statecheck.StateCheck {
	return acctest.CheckFunc(func() error {
		for _, e := range emails {
			got, err := suppressed(e)
			if err != nil {
				return fmt.Errorf("reading suppression %s: %w", e, err)
			}
			if got != want {
				return fmt.Errorf("suppression of %s: %v, want %v", e, got, want)
			}
		}
		return nil
	})
}

// unsuppress removes the addresses' suppressions, for CheckDestroy.
func unsuppress(emails ...string) func(*terraform.State) error {
	return func(*terraform.State) error {
		c, err := acctest.Clients()
		if err != nil {
			return err
		}
		for _, e := range emails {
			if _, err := c.SDK.Suppressions.RemoveWithContext(context.Background(), e); err != nil && !resendx.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}

// batchRequests is a state check that the fake recorded want POSTs to path
// since the last ResetRequests; it passes against the real API.
func batchRequests(path string, want int) statecheck.StateCheck {
	return acctest.CheckFunc(func() error {
		if !acctest.UsingFake() {
			return nil
		}
		got := 0
		for _, r := range acctest.Fake().Requests() {
			if r.Method == http.MethodPost && r.Path == path {
				got++
			}
		}
		if got != want {
			return fmt.Errorf("POST %s: %d requests, want %d", path, got, want)
		}
		return nil
	})
}

func resetRequests() {
	if acctest.UsingFake() {
		acctest.Fake().ResetRequests()
	}
}

func TestAccSuppressionBatchAddAction_basic(t *testing.T) {
	a, b := testEmail(t), testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				// Resend lower-cases addresses.
				Config: actionConfig("add", "resend_suppression_batch_add", "    emails = "+hcl([]string{a, strings.ToUpper(b)})),
				ConfigStateChecks: []statecheck.StateCheck{
					batchRequests("/suppressions/batch/add", 1),
					expectSuppressed(true, a, b),
				},
			},
		},
		CheckDestroy: unsuppress(a, b),
	})
}

// TestAccSuppressionBatchAddAction_chunks sends 150 addresses in two requests.
func TestAccSuppressionBatchAddAction_chunks(t *testing.T) {
	acctest.SkipIfReal(t, "suppresses 150 addresses and counts requests to the fake")
	prefix := strings.ToLower(acctest.RandomName(t))
	emails := make([]string, 150)
	for i := range emails {
		emails[i] = fmt.Sprintf("%s-%03d@example.com", prefix, i)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config:    actionConfig("add", "resend_suppression_batch_add", "    emails = "+hcl(emails)),
				ConfigStateChecks: []statecheck.StateCheck{
					batchRequests("/suppressions/batch/add", 2),
					expectSuppressed(true, emails...),
				},
			},
		},
		CheckDestroy: unsuppress(emails...),
	})
}

// TestAccSuppressionBatchAddAction_failure stops at a rejected request.
func TestAccSuppressionBatchAddAction_failure(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure into the fake")
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext(http.MethodPost, "/suppressions/batch/add", http.StatusUnprocessableEntity, nil, failBody)
				},
				Config:      actionConfig("add", "resend_suppression_batch_add", "    emails = "+hcl([]string{email})),
				ExpectError: regexp.MustCompile(`(?s)Suppressing addresses \(request 1 of 1.*Rejected for the test`),
			},
		},
		CheckDestroy: unsuppress(email),
	})
}

func TestAccSuppressionBatchRemoveAction_emails(t *testing.T) {
	a, b, never := testEmail(t), testEmail(t), testEmail(t)
	add := actionConfig("add", "resend_suppression_batch_add", "    emails = "+hcl([]string{a, b}))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config:            add,
				ConfigStateChecks: []statecheck.StateCheck{expectSuppressed(true, a, b)},
			},
			{
				// An address that is not suppressed is skipped, not an error.
				PreConfig: resetRequests,
				Config:    actionConfig("remove", "resend_suppression_batch_remove", "    emails = "+hcl([]string{strings.ToUpper(a), never})),
				ConfigStateChecks: []statecheck.StateCheck{
					batchRequests("/suppressions/batch/remove", 1),
					expectSuppressed(false, a, never),
					expectSuppressed(true, b),
				},
			},
		},
		CheckDestroy: unsuppress(a, b),
	})
}

// TestAccSuppressionBatchRemoveAction_ids removes by suppression ID; the
// suppressions are put straight into the fake so the config can name them.
func TestAccSuppressionBatchRemoveAction_ids(t *testing.T) {
	acctest.SkipIfReal(t, "seeds suppressions through the fake")
	a, b := testEmail(t), testEmail(t)
	var ids []string
	for _, e := range []string{a, b} {
		ids = append(ids, acctest.Fake().Collection(fakeresend.SuppressionsCollection).Create(map[string]any{
			"email": e, "origin": "bounce", "source_id": nil, "created_at": "now",
		}))
	}
	// The version check can skip the test before CheckDestroy runs, so
	// remove the seeded suppressions however the test ends.
	t.Cleanup(func() {
		for _, id := range ids {
			acctest.Fake().Delete(fakeresend.SuppressionsCollection, id)
		}
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: actionConfig("remove", "resend_suppression_batch_remove", "    ids = "+hcl(ids[:1])),
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if countSuppressions(a) != 0 || countSuppressions(b) != 1 {
							return fmt.Errorf("suppressions of %s: %d, of %s: %d; want 0 and 1", a, countSuppressions(a), b, countSuppressions(b))
						}
						return nil
					}),
				},
			},
		},
		CheckDestroy: unsuppress(a, b),
	})
}

func TestAccSuppressionBatchActions_invalid(t *testing.T) {
	email := testEmail(t)
	for name, tc := range map[string]struct{ typ, body, want string }{
		"bad email":    {"resend_suppression_batch_add", `    emails = ["nope"]`, `must be an email address`},
		"empty":        {"resend_suppression_batch_add", `    emails = []`, `(?s)set must contain at least 1`},
		"both":         {"resend_suppression_batch_remove", `    emails = ["` + email + `"]` + "\n" + `    ids = ["d91cd9bd-1176-453e-8fc1-35364d380206"]`, `(?s)Invalid Attribute Combination`},
		"neither":      {"resend_suppression_batch_remove", ``, `Missing Attribute Configuration`},
		"bad id":       {"resend_suppression_batch_remove", `    ids = ["abc"]`, `must be a suppression ID`},
		"remove email": {"resend_suppression_batch_remove", `    emails = ["nope"]`, `must be an email address`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
				Steps: []resource.TestStep{
					{
						Config:      actionConfig("x", tc.typ, tc.body),
						ExpectError: regexp.MustCompile(tc.want),
					},
				},
			})
		})
	}
}
