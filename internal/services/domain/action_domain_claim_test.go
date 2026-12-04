package domain_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// TestAccDomainClaimAction_basic invokes resend_domain_claim from an
// action_trigger, which needs Terraform 1.14. A real claim needs a domain
// verified by a second team, so it runs against the fake only.
func TestAccDomainClaimAction_basic(t *testing.T) {
	acctest.SkipIfReal(t, "a claim needs a domain verified by a second Resend team")
	name := acctest.TestDomain(t)
	// Nothing destroys the placeholder domain the claim creates; other tests
	// count the fake's domains.
	t.Cleanup(func() {
		id, _, ok := acctest.Fake().Collection(fakeresend.DomainsCollection).Find(func(d map[string]any) bool {
			return d["name"] == name
		})
		if ok {
			acctest.Fake().Delete(fakeresend.DomainsCollection, id)
		}
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config: triggerConfig("action.resend_domain_claim.test") + `
action "resend_domain_claim" "test" {
  config {
    name           = "` + name + `"
    region         = "eu-west-1"
    open_tracking  = true
    click_tracking = false
  }
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests(http.MethodPost, "/domains/claim", 1),
					expectRequests(http.MethodPost, "/domains/[^/]+/claim/verify", 1),
					acctest.CheckFunc(func() error { return checkClaimBody(name) }),
				},
			},
		},
	})
}

// checkClaimBody checks the body of the claim request the fake recorded: the
// configured settings, including an explicit false, reach the API.
func checkClaimBody(name string) error {
	for _, r := range acctest.Fake().Requests() {
		if r.Method != http.MethodPost || r.Path != "/domains/claim" {
			continue
		}
		var body map[string]any
		if err := json.Unmarshal(r.Body, &body); err != nil {
			return err
		}
		if body["name"] != name || body["region"] != "eu-west-1" || body["open_tracking"] != true || body["click_tracking"] != false {
			return fmt.Errorf("claim request body = %v", body)
		}
		return nil
	}
	return fmt.Errorf("no claim request recorded")
}
