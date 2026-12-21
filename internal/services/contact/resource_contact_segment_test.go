package contact_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"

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

const membershipAddr = "resend_contact_segment.test"

// membershipConfig is a contact, segments "a" and "b", and a
// resend_contact_segment "test" putting the contact in the given one.
func membershipConfig(email, segA, segB, which string) string {
	return contactConfig(email, "") + segmentConfig("a", segA) + segmentConfig("b", segB) + `
resource "resend_contact_segment" "test" {
  contact_id = resend_contact.test.id
  segment_id = resend_segment.` + which + `.id
}
`
}

// membershipImportID is the import ID of resend_contact_segment.test.
func membershipImportID(s *terraform.State) (string, error) {
	a := s.RootModule().Resources[membershipAddr].Primary.Attributes
	return a["contact_id"] + "/" + a["segment_id"], nil
}

func TestAccContactSegment_basic(t *testing.T) {
	email, segA, segB := testEmail(t), acctest.RandomName(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: membershipConfig(email, segA, segB, "a"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(membershipAddr, tfjsonpath.New("contact_id"), contactAddr, tfjsonpath.New("id"), sameValue),
					statecheck.CompareValuePairs(membershipAddr, tfjsonpath.New("segment_id"), "resend_segment.a", tfjsonpath.New("id"), sameValue),
					statecheck.ExpectKnownValue(membershipAddr, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^[^/]+/[^/]+$`))),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				// Moving to another segment replaces the membership.
				Config: membershipConfig(email, segA, segB, "b"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(membershipAddr, plancheck.ResourceActionDestroyBeforeCreate)},
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(membershipAddr, tfjsonpath.New("segment_id"), "resend_segment.b", tfjsonpath.New("id"), sameValue),
					expectRequests("DELETE", "/contacts/[^/]+/segments/[^/]+", 1),
				},
				PreConfig: resetRequests,
			},
		},
	})
}

func TestAccContactSegment_identity(t *testing.T) {
	email, segA, segB := testEmail(t), acctest.RandomName(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: membershipConfig(email, segA, segB, "a"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(membershipAddr, map[string]knownvalue.Check{
						"contact_id": knownvalue.NotNull(),
						"segment_id": knownvalue.NotNull(),
					}),
					statecheck.ExpectIdentityValueMatchesState(membershipAddr, tfjsonpath.New("contact_id")),
					statecheck.ExpectIdentityValueMatchesState(membershipAddr, tfjsonpath.New("segment_id")),
				},
			},
			{
				ResourceName:    membershipAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccContactSegment_import(t *testing.T) {
	email, segA, segB := testEmail(t), acctest.RandomName(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: membershipConfig(email, segA, segB, "a")},
			{
				ResourceName:      membershipAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateIdFunc: membershipImportID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      membershipAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: membershipImportID,
			},
			{
				// The contact can be given by email.
				ResourceName:    membershipAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					a := s.RootModule().Resources[membershipAddr].Primary.Attributes
					return strings.ToUpper(email) + "/" + a["segment_id"], nil
				},
				ImportStateVerify: true,
			},
			{
				ResourceName:    membershipAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "no-slash",
				ExpectError:     regexp.MustCompile(`Invalid import ID`),
			},
			{
				ResourceName:    membershipAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					a := s.RootModule().Resources[membershipAddr].Primary.Attributes
					return a["contact_id"] + "/" + missingID, nil
				},
				ExpectError: regexp.MustCompile(`Cannot import non-existent remote object`),
			},
		},
	})
}

// TestAccContactSegment_importBySpecialEmail checks that an import ID's
// contact email is escaped in the lookup path.
func TestAccContactSegment_importBySpecialEmail(t *testing.T) {
	acctest.SkipIfReal(t, "uses addresses the real API may refuse")
	for name, char := range specialLocalParts {
		if char == "/" {
			continue // Separates the import ID's parts.
		}
		t.Run(name, func(t *testing.T) {
			email, segA, segB := acctest.RandomName(t)+char+"x@example.com", acctest.RandomName(t), acctest.RandomName(t)
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: membershipConfig(email, segA, segB, "a")},
					{
						ResourceName:    membershipAddr,
						ImportState:     true,
						ImportStateKind: resource.ImportCommandWithID,
						ImportStateIdFunc: func(s *terraform.State) (string, error) {
							a := s.RootModule().Resources[membershipAddr].Primary.Attributes
							return email + "/" + a["segment_id"], nil
						},
						ImportStateVerify: true,
					},
				},
			})
		})
	}
}

func TestAccContactSegment_generateConfig(t *testing.T) {
	email, segA, segB := testEmail(t), acctest.RandomName(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: membershipConfig(email, segA, segB, "a")},
			{
				ResourceName:      membershipAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: membershipImportID,
				GenerateConfig:    true,
			},
		},
	})
}

// TestAccContactSegment_disappears checks that a membership removed outside
// Terraform is added again.
func TestAccContactSegment_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "removes the membership behind Terraform's back through the fake")
	email, segA, segB := testEmail(t), acctest.RandomName(t), acctest.RandomName(t)
	cfg := membershipConfig(email, segA, segB, "a")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					mid := fakeresend.MembershipID(fakeContactID(t, email), fakeIDByName(t, fakeresend.SegmentsCollection, segA))
					if !acctest.Fake().Delete(fakeresend.ContactSegmentsCollection, mid) {
						t.Fatalf("membership %s not found in the fake", mid)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(membershipAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: emptyPlan,
				},
			},
		},
	})
}

// TestAccContactSegment_refusesExisting checks that creating a membership
// that already exists fails with an import hint and leaves it in place.
func TestAccContactSegment_refusesExisting(t *testing.T) {
	acctest.SkipIfReal(t, "adds the membership behind Terraform's back through the fake")
	email, segA, segB := testEmail(t), acctest.RandomName(t), acctest.RandomName(t)
	base := contactConfig(email, "") + segmentConfig("a", segA) + segmentConfig("b", segB)
	var mid string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: base},
			{
				PreConfig: func() {
					cid, sid := fakeContactID(t, email), fakeIDByName(t, fakeresend.SegmentsCollection, segA)
					mid = fakeresend.MembershipID(cid, sid)
					acctest.Fake().Collection(fakeresend.ContactSegmentsCollection).Put(mid, map[string]any{
						"contact_id": cid, "segment_id": sid, "created_at": "2026-01-01 00:00:00+00",
					})
				},
				Config:      membershipConfig(email, segA, segB, "a"),
				ExpectError: regexp.MustCompile(`(?s)already\s+in\s+segment.*terraform\s+import\s+resend_contact_segment`),
			},
			{
				// Nothing was adopted: the membership is still there.
				Config: base,
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if _, ok := acctest.Fake().Collection(fakeresend.ContactSegmentsCollection).Get(mid); !ok {
							return errors.New("the existing membership was removed")
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccContactAssociations_emailAsContactID checks both association
// resources reject an email address as contact_id at validate time: importing
// would resolve it to the ID and plan a replacement.
func TestAccContactAssociations_emailAsContactID(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "resend_contact_segment" "test" {
  contact_id = "someone@example.com"
  segment_id = "00000000-0000-0000-0000-000000000000"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`not\s+its\s+email\s+address`),
			},
			{
				Config: `
resource "resend_contact_topic_subscription" "test" {
  contact_id   = "someone@example.com"
  topic_id     = "00000000-0000-0000-0000-000000000000"
  subscription = "opt_in"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`not\s+its\s+email\s+address`),
			},
		},
	})
}
