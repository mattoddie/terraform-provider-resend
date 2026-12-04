package apikey_test

import (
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

const keyAddr = "resend_api_key.test"

// importIgnore lists the attributes the API never returns, so an import
// leaves them null; see their descriptions.
var importIgnore = []string{"token", "permission"}

func TestAccAPIKey_basic(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("permission"), knownvalue.StringExact("full_access")),
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("domain_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("token"), knownvalue.StringRegexp(regexp.MustCompile(`^re_\S+`))),
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("last_used_at"), knownvalue.Null()),
					statecheck.ExpectSensitiveValue(keyAddr, tfjsonpath.New("token")),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccAPIKey_identity checks the resource identity and import by identity,
// which need Terraform 1.12.
func TestAccAPIKey_identity(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(keyAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(keyAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    keyAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccAPIKey_update(t *testing.T) {
	name := acctest.RandomName(t)
	renamed := name + "-renamed"
	domain := acctest.TestDomain(t)
	domainCfg := `
resource "resend_domain" "test" {
  name = "` + domain + `"
}
`
	update := []plancheck.PlanCheck{plancheck.ExpectResourceAction(keyAddr, plancheck.ResourceActionUpdate)}
	replace := []plancheck.PlanCheck{plancheck.ExpectResourceAction(keyAddr, plancheck.ResourceActionReplace)}
	empty := []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	sameID, sameToken := statecheck.CompareValue(compare.ValuesSame()), statecheck.CompareValue(compare.ValuesSame())
	diffID := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainCfg + keyConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(keyAddr, tfjsonpath.New("id")),
					sameToken.AddStateValue(keyAddr, tfjsonpath.New("token")),
				},
			},
			{
				// Renaming is an in-place update and keeps the token.
				Config:           domainCfg + keyConfig(renamed, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: update, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("name"), knownvalue.StringExact(renamed)),
					sameID.AddStateValue(keyAddr, tfjsonpath.New("id")),
					sameToken.AddStateValue(keyAddr, tfjsonpath.New("token")),
				},
			},
			{
				Config:           domainCfg + keyConfig(renamed, `  permission = "sending_access"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replace, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("permission"), knownvalue.StringExact("sending_access")),
					diffID.AddStateValue(keyAddr, tfjsonpath.New("id")),
				},
			},
			{
				Config: domainCfg + keyConfig(renamed, `
  permission = "sending_access"
  domain_id  = resend_domain.test.id
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replace, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(keyAddr, tfjsonpath.New("domain_id"), "resend_domain.test", tfjsonpath.New("id"), compare.ValuesSame()),
				},
			},
			{
				Config:           domainCfg + keyConfig(renamed, `  permission = "sending_access"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replace, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("domain_id"), knownvalue.Null()),
				},
			},
			{
				Config:           domainCfg + keyConfig(renamed, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replace, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("permission"), knownvalue.StringExact("full_access")),
				},
			},
		},
	})
}

// TestAccAPIKey_lastUsedAtRefreshes checks that last_used_at, which changes
// outside Terraform, is refreshed without making the plan non-empty.
func TestAccAPIKey_lastUsedAtRefreshes(t *testing.T) {
	acctest.SkipIfReal(t, "marks the key as used through the fake")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, ""),
			},
			{
				PreConfig: func() {
					if !acctest.Fake().MarkAPIKeyUsed(fakeKeyID(t, name)) {
						t.Fatal("key vanished from the fake")
					}
				},
				Config: keyConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("last_used_at"), knownvalue.NotNull()),
				},
			},
		},
	})
}

func TestAccAPIKey_import(t *testing.T) {
	name := acctest.RandomName(t)
	tokenNull := func(states []*terraform.InstanceState) error {
		for _, s := range states {
			if tok, ok := s.Attributes["token"]; ok && tok != "" {
				return errTokenAfterImport
			}
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		// Import blocks need Terraform 1.5.
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, ""),
			},
			{
				ResourceName:            keyAddr,
				ImportState:             true,
				ImportStateKind:         resource.ImportCommandWithID,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: importIgnore,
				ImportStateCheck:        tokenNull,
			},
			{
				ResourceName:    keyAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
		},
	})
}

func TestAccAPIKey_generateConfig(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, ""),
			},
			{
				ResourceName:    keyAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccAPIKey_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the key behind Terraform's back through the fake")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, ""),
			},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.APIKeysCollection, fakeKeyID(t, name)) {
						t.Fatalf("key %s not found in the fake", name)
					}
				},
				Config: keyConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(keyAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestAccAPIKey_domainIDRequiresSendingAccess(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      keyConfig(name, `  domain_id = "d91cd9bd-1176-453e-8fc1-35364d380206"`),
				ExpectError: regexp.MustCompile(`(?s)domain_id.*sending_access`),
			},
			{
				Config: keyConfig(name, `
  permission = "full_access"
  domain_id  = "d91cd9bd-1176-453e-8fc1-35364d380206"
`),
				ExpectError: regexp.MustCompile(`(?s)domain_id.*sending_access`),
			},
			{
				Config:      keyConfig(name, `  permission = "admin"`),
				ExpectError: regexp.MustCompile(`(?s)permission.*full_access`),
			},
		},
	})
}

// TestAccAPIKey_importThenConfigure checks that after an import, which leaves
// permission null, configuring it records it in state without replacing the
// key, and that the token stays null.
func TestAccAPIKey_importThenConfigure(t *testing.T) {
	acctest.SkipIfReal(t, "creates the key to import directly in the fake")
	name := acctest.RandomName(t)
	cfg := keyConfig(name, `  permission = "sending_access"`)
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					id = acctest.Fake().Collection(fakeresend.APIKeysCollection).Create(map[string]any{
						"name": name, "permission": "sending_access", "domain_id": "", "token": "re_imported",
						"created_at": "2026-01-02T03:04:05.000000+00:00", "last_used_at": nil,
					})
				},
				Config:             cfg,
				ResourceName:       keyAddr,
				ImportState:        true,
				ImportStateKind:    resource.ImportCommandWithID,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return id, nil },
				ImportStatePersist: true,
			},
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(keyAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("permission"), knownvalue.StringExact("sending_access")),
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("token"), knownvalue.Null()),
				},
			},
		},
	})
}
