package contact_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck/queryfilter"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func byDisplayName(name string) queryfilter.QueryFilter {
	return queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `$`)))
}

func TestAccContactListResource_basic(t *testing.T) {
	email := testEmail(t)
	const list = "resend_contact.all"
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceKnownValues(list, byDisplayName(email), []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("email"), KnownValue: str(email)},
			{Path: tfjsonpath.New("first_name"), KnownValue: str("Ada")},
			{Path: tfjsonpath.New("unsubscribed"), KnownValue: knownvalue.Bool(false)},
		}),
	}
	if acctest.UsingFake() {
		checks = append(checks, querycheck.ExpectLength(list, 1))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: contactConfig(email, `  first_name = "Ada"`)},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_contact" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}

// TestAccContactListResource_segment lists the contacts of one segment. A
// query cannot refer to managed resources, so the segment and contacts are
// put straight into the fake.
func TestAccContactListResource_segment(t *testing.T) {
	acctest.SkipIfReal(t, "seeds the segment and contacts through the fake")
	in, out := testEmail(t), testEmail(t)
	f := acctest.Fake()
	segmentID := f.Collection(fakeresend.SegmentsCollection).Create(map[string]any{"name": acctest.RandomName(t), "filter": nil, "created_at": "now"})
	var inID string
	for _, email := range []string{in, out} {
		id := f.Collection(fakeresend.ContactsCollection).Create(map[string]any{
			"email": email, "first_name": nil, "last_name": nil, "unsubscribed": false, "properties": map[string]any{}, "created_at": "now",
		})
		if email == in {
			inID = id
		}
	}
	f.Collection(fakeresend.ContactSegmentsCollection).Put(fakeresend.MembershipID(inID, segmentID),
		map[string]any{"contact_id": inID, "segment_id": segmentID, "created_at": "now"})
	t.Cleanup(func() {
		f.Delete(fakeresend.SegmentsCollection, segmentID)
		for _, email := range []string{in, out} {
			f.Delete(fakeresend.ContactsCollection, fakeContactID(t, email))
		}
		f.Delete(fakeresend.ContactSegmentsCollection, fakeresend.MembershipID(inID, segmentID))
	})

	const list = "resend_contact.segment"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_contact" "segment" {
  provider = resend

  config {
    segment_id = "` + segmentID + `"
  }
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLength(list, 1),
					querycheck.ExpectIdentity(list, map[string]knownvalue.Check{"id": str(inID)}),
				},
			},
		},
	})
}
