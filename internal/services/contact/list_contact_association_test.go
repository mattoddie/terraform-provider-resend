package contact_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// membershipsConfig is a contact in segments "a" and "b", with a third
// segment "other" it is not in.
func membershipsConfig(email, a, b, other string) string {
	return contactConfig(email, "") + segmentConfig("a", a) + segmentConfig("b", b) + segmentConfig("other", other) + `
resource "resend_contact_segment" "a" {
  contact_id = resend_contact.test.id
  segment_id = resend_segment.a.id
}

resource "resend_contact_segment" "b" {
  contact_id = resend_contact.test.id
  segment_id = resend_segment.b.id
}
`
}

// queryConfig is a list block of the given type and name whose config sets
// one argument.
func queryConfig(typ, name, arg, value string, includeResource bool) string {
	return fmt.Sprintf(`
provider "resend" {}

list %q %q {
  provider         = resend
  include_resource = %t

  config {
    %s = %q
  }
}
`, typ, name, includeResource, arg, value)
}

func TestAccContactSegmentListResource_basic(t *testing.T) {
	email := testEmail(t)
	a, b, other := acctest.RandomName(t), acctest.RandomName(t), acctest.RandomName(t)
	var contactID, segmentA acctest.Captured
	const list = "resend_contact_segment.memberships"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: membershipsConfig(email, a, b, other),
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.Capture(contactAddr, "id", &contactID),
					acctest.Capture("resend_segment.a", "id", &segmentA),
				},
			},
			{
				// By email: the provider looks up the contact's ID.
				Query:  true,
				Config: queryConfig("resend_contact_segment", "memberships", "contact_id", email, true),
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLength(list, 2),
					querycheck.ExpectIdentity(list, map[string]knownvalue.Check{
						"contact_id": contactID.Value(),
						"segment_id": segmentA.Value(),
					}),
					querycheck.ExpectResourceKnownValues(list, byDisplayName(a), []querycheck.KnownValueCheck{
						{Path: tfjsonpath.New("contact_id"), KnownValue: contactID.Value()},
						{Path: tfjsonpath.New("segment_id"), KnownValue: segmentA.Value()},
						{Path: tfjsonpath.New("id"), KnownValue: knownvalue.StringRegexp(regexp.MustCompile(`^[^/]+/[^/]+$`))},
					}),
					querycheck.ExpectResourceDisplayName(list, byDisplayName(b), str(b)),
				},
			},
		},
	})
}

// TestAccContactSegmentListResource_limit lists a contact given by ID, with
// a limit. The memberships are put straight into the fake so the query can
// name the contact's ID.
func TestAccContactSegmentListResource_limit(t *testing.T) {
	acctest.SkipIfReal(t, "seeds the contact and segments through the fake")
	f := acctest.Fake()
	cid := f.Collection(fakeresend.ContactsCollection).Create(map[string]any{
		"email": testEmail(t), "first_name": nil, "last_name": nil, "unsubscribed": false, "properties": map[string]any{}, "created_at": "now",
	})
	t.Cleanup(func() { f.Delete(fakeresend.ContactsCollection, cid) })
	for range 3 {
		sid := f.Collection(fakeresend.SegmentsCollection).Create(map[string]any{"name": acctest.RandomName(t), "filter": nil, "created_at": "now"})
		f.Collection(fakeresend.ContactSegmentsCollection).Put(fakeresend.MembershipID(cid, sid),
			map[string]any{"contact_id": cid, "segment_id": sid, "created_at": "now"})
		t.Cleanup(func() {
			f.Delete(fakeresend.SegmentsCollection, sid)
			f.Delete(fakeresend.ContactSegmentsCollection, fakeresend.MembershipID(cid, sid))
		})
	}
	const list = "resend_contact_segment.some"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_contact_segment" "some" {
  provider = resend
  limit    = 2

  config {
    contact_id = "` + cid + `"
  }
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLength(list, 2),
					querycheck.ExpectIdentity(list, map[string]knownvalue.Check{
						"contact_id": str(cid),
						"segment_id": knownvalue.NotNull(),
					}),
				},
			},
		},
	})
}

func TestAccContactSegmentListResource_missingContact(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Query:       true,
				Config:      queryConfig("resend_contact_segment", "none", "contact_id", missingID, false),
				ExpectError: regexp.MustCompile(`Listing the contact's segments`),
			},
		},
	})
}

func TestAccContactTopicSubscriptionListResource_basic(t *testing.T) {
	email, in, out := testEmail(t), acctest.RandomName(t), acctest.RandomName(t)
	var contactID, topicIn acctest.Captured
	const list = "resend_contact_topic_subscription.subs"
	cfg := contactConfig(email, "") + topicConfig("in", in, "opt_out") + topicConfig("out", out, "opt_in") + `
resource "resend_contact_topic_subscription" "in" {
  contact_id   = resend_contact.test.id
  topic_id     = resend_topic.in.id
  subscription = "opt_in"
}

resource "resend_contact_topic_subscription" "out" {
  contact_id   = resend_contact.test.id
  topic_id     = resend_topic.out.id
  subscription = "opt_out"
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.Capture(contactAddr, "id", &contactID),
					acctest.Capture("resend_topic.in", "id", &topicIn),
				},
			},
			{
				Query:  true,
				Config: queryConfig("resend_contact_topic_subscription", "subs", "contact_id", email, true),
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLengthAtLeast(list, 2),
					querycheck.ExpectIdentity(list, map[string]knownvalue.Check{
						"contact_id": contactID.Value(),
						"topic_id":   topicIn.Value(),
					}),
					querycheck.ExpectResourceKnownValues(list, byDisplayName(in), []querycheck.KnownValueCheck{
						{Path: tfjsonpath.New("contact_id"), KnownValue: contactID.Value()},
						{Path: tfjsonpath.New("topic_id"), KnownValue: topicIn.Value()},
						{Path: tfjsonpath.New("subscription"), KnownValue: str("opt_in")},
					}),
					querycheck.ExpectResourceKnownValues(list, byDisplayName(out), []querycheck.KnownValueCheck{
						{Path: tfjsonpath.New("subscription"), KnownValue: str("opt_out")},
					}),
				},
			},
		},
	})
}
