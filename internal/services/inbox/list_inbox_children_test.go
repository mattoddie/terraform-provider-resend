package inbox_test

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck/queryfilter"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func byName(name string) queryfilter.QueryFilter {
	return queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `$`)))
}

func TestAccInboxLabelListResource_basic(t *testing.T) {
	domain := testDomain(t)
	address, other := testAddress(t, domain), testAddress(t, domain)
	urgent, later := acctest.RandomName(t), acctest.RandomName(t)
	var inboxID, urgentID acctest.Captured
	const list = "resend_inbox_label.labels"
	cfg := inboxConfig(address, "") + `
resource "resend_inbox" "other" {
  email_address = "` + other + `"
}

resource "resend_inbox_label" "urgent" {
  inbox_id = resend_inbox.test.id
  name     = "` + urgent + `"
  color    = "#ff0000"
}

resource "resend_inbox_label" "later" {
  inbox_id = resend_inbox.test.id
  name     = "` + later + `"
}

resource "resend_inbox_label" "elsewhere" {
  inbox_id = resend_inbox.other.id
  name     = "` + acctest.RandomName(t) + `"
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
					acctest.Capture(inboxAddr, "id", &inboxID),
					acctest.Capture("resend_inbox_label.urgent", "id", &urgentID),
				},
			},
			{
				// By address: the provider looks up the inbox's ID.
				Query: true,
				Config: `
provider "resend" {}

list "resend_inbox_label" "labels" {
  provider         = resend
  include_resource = true

  config {
    inbox_id = "` + address + `"
  }
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLength(list, 2),
					querycheck.ExpectIdentity(list, map[string]knownvalue.Check{
						"inbox_id": inboxID.Value(),
						"label_id": urgentID.Value(),
					}),
					querycheck.ExpectResourceKnownValues(list, byName(urgent), []querycheck.KnownValueCheck{
						{Path: tfjsonpath.New("id"), KnownValue: urgentID.Value()},
						{Path: tfjsonpath.New("inbox_id"), KnownValue: inboxID.Value()},
						{Path: tfjsonpath.New("name"), KnownValue: str(urgent)},
						{Path: tfjsonpath.New("color"), KnownValue: str("#FF0000")},
						{Path: tfjsonpath.New("created_at"), KnownValue: knownvalue.NotNull()},
					}),
					querycheck.ExpectResourceKnownValues(list, byName(later), []querycheck.KnownValueCheck{
						{Path: tfjsonpath.New("color"), KnownValue: hexColor},
					}),
				},
			},
			{
				// Every inbox's labels, from the inboxes a list block finds.
				Query: true,
				Config: `
provider "resend" {}

list "resend_inbox" "all" {
  provider = resend
}

list "resend_inbox_label" "all" {
  provider = resend
  for_each = toset([for r in list.resend_inbox.all.data : r.identity.id])

  config {
    inbox_id = each.value
  }
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					labelsPerInbox{inboxID: &inboxID, labelID: &urgentID},
				},
			},
		},
	})
}

// labelsPerInbox checks the results of the resend_inbox_label "all" list
// block, which has one instance per inbox: the instance for inboxID lists
// labelID.
type labelsPerInbox struct {
	inboxID, labelID *acctest.Captured
}

func (c labelsPerInbox) CheckQuery(_ context.Context, req querycheck.CheckQueryRequest, resp *querycheck.CheckQueryResponse) {
	var addresses []string
	for _, r := range req.Query {
		addresses = append(addresses, r.Address)
		if c.inboxID.Value().CheckValue(r.Identity["inbox_id"]) != nil || c.labelID.Value().CheckValue(r.Identity["label_id"]) != nil {
			continue
		}
		if want := fmt.Sprintf(`list.resend_inbox_label.all[%q]`, r.Identity["inbox_id"]); r.Address != want {
			resp.Error = fmt.Errorf("label result address %s, want %s", r.Address, want)
		}
		return
	}
	resp.Error = fmt.Errorf("the label was not listed; results: %v", addresses)
}

func TestAccInboxLabelListResource_missingInbox(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_inbox_label" "none" {
  provider = resend

  config {
    inbox_id = "` + missingID + `"
  }
}
`,
				ExpectError: regexp.MustCompile(`Listing inbox labels`),
			},
		},
	})
}

func TestAccInboxAgentListResource_basic(t *testing.T) {
	address := testAddress(t, testDomain(t))
	var inboxID acctest.Captured
	const list = "resend_inbox_agent.agent"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: agentConfig(address, `
  instructions = "Be brief."
  tone         = "concise_casual"
  actions      = ["archive", "draft_reply"]`),
				ConfigStateChecks: []statecheck.StateCheck{acctest.Capture(inboxAddr, "id", &inboxID)},
			},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_inbox_agent" "agent" {
  provider         = resend
  include_resource = true

  config {
    inbox_id = "` + address + `"
  }
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectLength(list, 1),
					querycheck.ExpectIdentity(list, map[string]knownvalue.Check{"id": inboxID.Value()}),
					querycheck.ExpectResourceKnownValues(list, byName(address), []querycheck.KnownValueCheck{
						{Path: tfjsonpath.New("id"), KnownValue: inboxID.Value()},
						{Path: tfjsonpath.New("inbox_id"), KnownValue: inboxID.Value()},
						{Path: tfjsonpath.New("instructions"), KnownValue: str("Be brief.")},
						{Path: tfjsonpath.New("tone"), KnownValue: str("concise_casual")},
						{Path: tfjsonpath.New("actions"), KnownValue: knownvalue.SetExact([]knownvalue.Check{str("archive"), str("draft_reply")})},
					}),
				},
			},
		},
	})
}

// TestAccInboxAgentListResource_all lists every inbox's agent settings,
// including an inbox whose settings are unset.
func TestAccInboxAgentListResource_all(t *testing.T) {
	domain := testDomain(t)
	address, bare := testAddress(t, domain), testAddress(t, domain)
	const list = "resend_inbox_agent.all"
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 2),
		querycheck.ExpectResourceKnownValues(list, byName(bare), []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("instructions"), KnownValue: knownvalue.Null()},
			{Path: tfjsonpath.New("tone"), KnownValue: knownvalue.Null()},
			{Path: tfjsonpath.New("actions"), KnownValue: knownvalue.Null()},
		}),
		querycheck.ExpectResourceKnownValues(list, byName(address), []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("tone"), KnownValue: str("expanded_professional")},
		}),
	}
	if acctest.UsingFake() {
		checks = append(checks, querycheck.ExpectLength(list, 2))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: agentConfig(address, `  tone = "expanded_professional"`) + `
resource "resend_inbox" "bare" {
  email_address = "` + bare + `"
}
`},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_inbox_agent" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}
