package account_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func seedGrant(name string) string {
	return acctest.Fake().Seed(fakeresend.OAuthGrantsCollection, map[string]any{
		"client_id": "client-" + name, "scopes": []any{"emails:send", "domains:read"},
		"created_at": "2026-12-01 10:00:00.000000+00", "revoked_at": nil, "revoked_reason": nil,
		"client": map[string]any{"name": name, "logo_uri": nil},
	})
}

func TestAccOAuthGrants_listAndRevoke(t *testing.T) {
	acctest.SkipIfReal(t, "revokes a grant seeded in the fake")
	older := seedGrant("Older App")
	newer := seedGrant("Newer App")
	const ds = "data.resend_oauth_grants.all"
	actionCase(t,
		resource.TestStep{
			Config: `data "resend_oauth_grants" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("grants"), knownvalue.ListExact([]knownvalue.Check{
					knownvalue.ObjectExact(map[string]knownvalue.Check{
						"id": str(newer), "client_id": str("client-Newer App"),
						"client":     knownvalue.ObjectExact(map[string]knownvalue.Check{"name": str("Newer App"), "logo_uri": knownvalue.Null()}),
						"scopes":     knownvalue.ListExact([]knownvalue.Check{str("emails:send"), str("domains:read")}),
						"created_at": str("2026-12-01 10:00:00.000000+00"), "revoked_at": knownvalue.Null(), "revoked_reason": knownvalue.Null(),
					}),
					knownvalue.ObjectPartial(map[string]knownvalue.Check{"id": str(older)}),
				})),
			},
		},
		resource.TestStep{
			Config: trigger("revoke", "action.resend_oauth_grant_revoke.older") + fmt.Sprintf(`
action "resend_oauth_grant_revoke" "older" {
  config {
    grant_id = %q
  }
}

`, older),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					for _, r := range acctest.Fake().Requests() {
						if r.Method == "DELETE" && r.Path == "/oauth/grants/"+older {
							return nil
						}
					}
					return fmt.Errorf("no DELETE /oauth/grants/%s", older)
				}),
			},
		},
		// Terraform 1.14 may run the action after reading data sources in the
		// same apply, so read the grants again in a step of their own.
		resource.TestStep{
			Config: `data "resend_oauth_grants" "all" {}`,
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("grants").AtSliceIndex(0).AtMapKey("revoked_at"), knownvalue.Null()),
				statecheck.ExpectKnownValue(ds, tfjsonpath.New("grants").AtSliceIndex(1).AtMapKey("revoked_at"), knownvalue.NotNull()),
			},
		},
	)
}
