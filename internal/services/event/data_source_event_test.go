package event_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccEventDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_event.by_id", "data.resend_event.by_name"} {
		for _, attr := range []string{"id", "name", "schema", "created_at"} {
			checks = append(checks, statecheck.CompareValuePairs(eventAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: eventConfig(name, schemaPlan) + `
data "resend_event" "by_id" {
  id = resend_event.test.id
}

data "resend_event" "by_name" {
  name = resend_event.test.name
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccEventDataSource_errors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_event" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config:      `data "resend_event" "missing" { name = "tfacc-does-not-exist" }`,
				ExpectError: regexp.MustCompile(`No Resend event has the name`),
			},
			{
				Config:      `data "resend_event" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend event has the ID`),
			},
		},
	})
}

func TestAccEventsDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	const ds = "data.resend_events.all"
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("events"), knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("events"), knownvalue.ListExact([]knownvalue.Check{
			knownvalue.ObjectExact(map[string]knownvalue.Check{
				"id":         knownvalue.NotNull(),
				"name":       str(name),
				"schema":     knownvalue.MapSizeExact(2),
				"created_at": knownvalue.NotNull(),
			}),
		})))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: eventConfig(name, schemaPlan) + `
data "resend_events" "all" {
  depends_on = [resend_event.test]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}
