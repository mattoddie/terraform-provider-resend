package contact_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccContactDataSource_basic(t *testing.T) {
	email, prefix := testEmail(t), propertyPrefix(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_contact.by_id", "data.resend_contact.by_email"} {
		for _, attr := range []string{"id", "email", "first_name", "last_name", "unsubscribed", "properties", "created_at"} {
			if attr == "email" && ds == "data.resend_contact.by_email" {
				continue
			}
			checks = append(checks, statecheck.CompareValuePairs(contactAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
	}
	checks = append(checks, statecheck.ExpectKnownValue("data.resend_contact.by_id", tfjsonpath.New("properties"),
		knownvalue.ObjectExact(map[string]knownvalue.Check{prefix + "_city": str("Oslo"), prefix + "_age": num("7")})))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: propertiesConfig(prefix) + contactConfig(email, `
  first_name = "Ada"
  properties = {
    (resend_contact_property.city.key) = "Oslo"
    (resend_contact_property.age.key)  = 7
  }`) + `
data "resend_contact" "by_id" {
  id = resend_contact.test.id
}

data "resend_contact" "by_email" {
  email = "` + strings.ToUpper(email) + `"

  depends_on = [resend_contact.test]
}
`,
				ConfigStateChecks: append(checks,
					// The email is looked up in any case, and kept as written.
					statecheck.ExpectKnownValue("data.resend_contact.by_email", tfjsonpath.New("email"), str(strings.ToUpper(email)))),
			},
		},
	})
}

func TestAccContactDataSource_errors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_contact" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config:      `data "resend_contact" "missing" { email = "tfacc-nobody@example.com" }`,
				ExpectError: regexp.MustCompile(`No Resend contact has the email`),
			},
			{
				Config:      `data "resend_contact" "missing" { id = "` + missingID + `" }`,
				ExpectError: regexp.MustCompile(`No Resend contact has the ID`),
			},
		},
	})
}

func TestAccContactsDataSource_basic(t *testing.T) {
	inSegment, other, segName := testEmail(t), testEmail(t), acctest.RandomName(t)
	item := func(email string) knownvalue.Check {
		return knownvalue.ObjectExact(map[string]knownvalue.Check{
			"id":           knownvalue.NotNull(),
			"email":        str(email),
			"first_name":   knownvalue.Null(),
			"last_name":    knownvalue.Null(),
			"unsubscribed": knownvalue.Bool(false),
			"created_at":   knownvalue.NotNull(),
		})
	}
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue("data.resend_contacts.segment", tfjsonpath.New("contacts"),
			knownvalue.ListExact([]knownvalue.Check{item(inSegment)})),
		statecheck.ExpectKnownValue("data.resend_contacts.all", tfjsonpath.New("contacts"), knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		// Newest first.
		checks = append(checks, statecheck.ExpectKnownValue("data.resend_contacts.all", tfjsonpath.New("contacts"),
			knownvalue.ListExact([]knownvalue.Check{item(other), item(inSegment)})))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: segmentConfig("s", segName) + `
resource "resend_contact" "in" {
  email = "` + inSegment + `"
}

resource "resend_contact" "other" {
  email      = "` + other + `"
  depends_on = [resend_contact.in]
}

resource "resend_contact_segment" "in" {
  contact_id = resend_contact.in.id
  segment_id = resend_segment.s.id
}

data "resend_contacts" "segment" {
  segment_id = resend_segment.s.id
  depends_on = [resend_contact_segment.in, resend_contact.other]
}

data "resend_contacts" "all" {
  depends_on = [resend_contact_segment.in, resend_contact.other]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}
