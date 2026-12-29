package inbox_test

import (
	"fmt"
	"regexp"
	"strings"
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

const labelAddr = "resend_inbox_label.test"

// twoInboxesConfig is two inboxes, "test" and "other", at the given addresses.
func twoInboxesConfig(address, otherAddress string) string {
	return inboxConfig(address, "") + fmt.Sprintf(`
resource "resend_inbox" "other" {
  email_address = %q
}
`, otherAddress)
}

// labelConfig is twoInboxesConfig and a resend_inbox_label "test" on the
// inbox named by on, with extra arguments.
func labelConfig(address, otherAddress, on, name, extra string) string {
	return twoInboxesConfig(address, otherAddress) + fmt.Sprintf(`
resource "resend_inbox_label" "test" {
  inbox_id = resend_inbox.%s.id
  name     = %q
%s
}
`, on, name, extra)
}

// labelImportID is the import ID of resend_inbox_label.test.
func labelImportID(s *terraform.State) (string, error) {
	a := s.RootModule().Resources[labelAddr].Primary.Attributes
	return a["inbox_id"] + "/" + a["id"], nil
}

// labelCount returns how many labels in the fake have the name.
func labelCount(name string) int {
	n := 0
	for _, l := range acctest.Fake().Collection(fakeresend.InboxLabelsCollection).List() {
		if l["name"] == name {
			n++
		}
	}
	return n
}

func fakeLabelID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.InboxLabelsCollection).Find(func(o map[string]any) bool { return o["name"] == name })
	if !ok {
		t.Fatalf("label %s not found in the fake", name)
	}
	return id
}

var hexColor = knownvalue.StringRegexp(regexp.MustCompile(`^#[0-9A-F]{6}$`))

func TestAccInboxLabel_basic(t *testing.T) {
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	name := acctest.RandomName(t)
	cfg := labelConfig(a, b, "test", name, "")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(labelAddr, tfjsonpath.New("inbox_id"), inboxAddr, tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("name"), str(name)),
					// Resend picks a color.
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("color"), hexColor),
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

func TestAccInboxLabel_identity(t *testing.T) {
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	cfg := labelConfig(a, b, "test", acctest.RandomName(t), "")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(labelAddr, map[string]knownvalue.Check{
						"inbox_id": knownvalue.NotNull(),
						"label_id": knownvalue.NotNull(),
					}),
					statecheck.ExpectIdentityValueMatchesState(labelAddr, tfjsonpath.New("inbox_id")),
					statecheck.ExpectIdentityValueMatchesStateAtPath(labelAddr, tfjsonpath.New("label_id"), tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    labelAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccInboxLabel_update(t *testing.T) {
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	name, renamed := acctest.RandomName(t), acctest.RandomName(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	differentID := statecheck.CompareValue(compare.ValuesDiffer())
	update := func(cfg string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			Config:           cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction(labelAddr), PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: append([]statecheck.StateCheck{
				sameID.AddStateValue(labelAddr, tfjsonpath.New("id")),
			}, checks...),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: labelConfig(a, b, "test", name, `  color = "#112233"`),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(labelAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("color"), str("#112233")),
				},
			},
			update(labelConfig(a, b, "test", renamed, `  color = "#112233"`),
				statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("name"), str(renamed))),
			update(labelConfig(a, b, "test", renamed, `  color = "#AABBCC"`),
				statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("color"), str("#AABBCC"))),
			{
				// Removing the color keeps it.
				PreConfig:        resetRequests,
				Config:           labelConfig(a, b, "test", renamed, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("color"), str("#AABBCC")),
					expectRequests("PATCH", "/inboxes/[^/]+/labels/[^/]+", 0),
				},
			},
			{
				// A label cannot move to another inbox.
				Config:           labelConfig(a, b, "other", renamed, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction(labelAddr), PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(labelAddr, tfjsonpath.New("id")),
					statecheck.CompareValuePairs(labelAddr, tfjsonpath.New("inbox_id"), "resend_inbox.other", tfjsonpath.New("id"), compare.ValuesSame()),
				},
			},
		},
	})
}

// TestAccInboxLabel_mixedCaseColor checks that a color Resend upper-cases is
// kept as written, with an empty plan, and that a change of case alone makes
// no request.
func TestAccInboxLabel_mixedCaseColor(t *testing.T) {
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: labelConfig(a, b, "test", name, `  color = "#aabbcc"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("color"), str("#aabbcc")),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				PreConfig:        resetRequests,
				Config:           labelConfig(a, b, "test", name, `  color = "#AABBCC"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction(labelAddr), PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("color"), str("#AABBCC")),
					expectRequests("PATCH", "/inboxes/[^/]+/labels/[^/]+", 0),
				},
			},
		},
	})
}

func TestAccInboxLabel_validation(t *testing.T) {
	cfg := func(extra string) string {
		return `
resource "resend_inbox_label" "test" {
  inbox_id = "x"
` + extra + `
}
`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg(`name = "  "`), ExpectError: regexp.MustCompile(`(?s)must\s+not\s+be\s+blank`)},
			{Config: cfg(`name = "` + strings.Repeat("n", 65) + `"`), ExpectError: regexp.MustCompile(`(?s)length\s+must\s+be\s+between\s+1\s+and\s+64`)},
			{Config: cfg("name = \"x\"\ncolor = \"red\""), ExpectError: regexp.MustCompile(`(?s)must\s+be\s+a\s+#RRGGBB\s+hex\s+color`)},
		},
	})
}

// TestAccInboxLabel_duplicateName checks that a label whose name another
// label of the inbox has, in any case, is refused by Resend.
func TestAccInboxLabel_duplicateName(t *testing.T) {
	acctest.SkipIfReal(t, "relies on the fake's duplicate rule")
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: labelConfig(a, b, "test", name, "") + fmt.Sprintf(`
resource "resend_inbox_label" "twin" {
  inbox_id   = resend_inbox.test.id
  name       = %q
  depends_on = [resend_inbox_label.test]
}
`, strings.ToUpper(name)),
				ExpectError: regexp.MustCompile(`Creating inbox label`),
			},
		},
	})
}

func TestAccInboxLabel_import(t *testing.T) {
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	cfg := labelConfig(a, b, "test", acctest.RandomName(t), `  color = "#112233"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:      labelAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateIdFunc: labelImportID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      labelAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: labelImportID,
			},
			{
				// The inbox can be given by address.
				ResourceName:    labelAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return strings.ToUpper(a) + "/" + s.RootModule().Resources[labelAddr].Primary.Attributes["id"], nil
				},
				ImportStateVerify: true,
			},
			{
				ResourceName:    labelAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "no-slash",
				ExpectError:     regexp.MustCompile(`Invalid import ID`),
			},
			{
				ResourceName:    labelAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[labelAddr].Primary.Attributes["inbox_id"] + "/" + missingID, nil
				},
				ExpectError: regexp.MustCompile(`Cannot import non-existent remote object`),
			},
			{
				ResourceName:    labelAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "nobody-" + a + "/" + missingID,
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccInboxLabel_generateConfig(t *testing.T) {
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: labelConfig(a, b, "test", acctest.RandomName(t), "")},
			{
				ResourceName:      labelAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: labelImportID,
				GenerateConfig:    true,
			},
		},
	})
}

// TestAccInboxLabel_disappears checks that a label removed outside Terraform
// is created again, and so is one whose inbox is gone.
func TestAccInboxLabel_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes objects behind Terraform's back through the fake")
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	name := acctest.RandomName(t)
	cfg := labelConfig(a, b, "test", name, "")
	create := resource.ConfigPlanChecks{
		PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(labelAddr, plancheck.ResourceActionCreate)},
		PostApplyPostRefresh: emptyPlan,
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.InboxLabelsCollection, fakeLabelID(t, name)) {
						t.Fatalf("label %s not found in the fake", name)
					}
				},
				Config:           cfg,
				ConfigPlanChecks: create,
			},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.InboxesCollection, fakeInboxID(t, a)) {
						t.Fatalf("inbox %s not found in the fake", a)
					}
				},
				Config:           cfg,
				ConfigPlanChecks: create,
			},
		},
	})
}

// TestAccInboxLabel_createReadBackFails checks that when reading a new label
// back fails, the apply errors, the label is saved to state and tainted, and
// the next apply replaces it: the inbox ends with one label of the name.
func TestAccInboxLabel_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	name := acctest.RandomName(t)
	cfg := labelConfig(a, b, "test", name, "")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			// The inboxes come first: created alongside the label, one of
			// them could be read back after its POST and take the failure.
			{Config: twoInboxesConfig(a, b)},
			{
				PreConfig: func() {
					acctest.Fake().FailAfter("POST", "/inboxes/", "GET", "/inboxes/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new inbox label`),
			},
			{
				PreConfig: func() {
					if n := labelCount(name); n != 1 {
						t.Fatalf("%d labels after the failed create, want the 1 that was created", n)
					}
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction(labelAddr)},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := labelCount(name); n != 1 {
							return fmt.Errorf("%d labels named %s, want 1", n, name)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccInboxLabel_updateReadBackFails checks that when reading a label back
// after an update fails, the apply errors but state holds the new values.
func TestAccInboxLabel_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	domain := testDomain(t)
	a, b := testAddress(t, domain), testAddress(t, domain)
	name, renamed := acctest.RandomName(t), acctest.RandomName(t)
	after := labelConfig(a, b, "test", renamed, `  color = "#445566"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: labelConfig(a, b, "test", name, `  color = "#112233"`)},
			{
				PreConfig: func() {
					acctest.Fake().FailAfter("PATCH", "/inboxes/", "GET", "/inboxes/", 422, nil, failBody)
				},
				Config:      after,
				ExpectError: regexp.MustCompile(`Reading inbox label after update`),
			},
			{
				Config:           after,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("name"), str(renamed)),
					statecheck.ExpectKnownValue(labelAddr, tfjsonpath.New("color"), str("#445566")),
				},
			},
		},
	})
}
