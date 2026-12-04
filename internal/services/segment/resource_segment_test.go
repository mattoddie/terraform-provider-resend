package segment_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

const segmentAddr = "resend_segment.test"

var (
	updateAction  = []plancheck.PlanCheck{plancheck.ExpectResourceAction(segmentAddr, plancheck.ResourceActionUpdate)}
	replaceAction = []plancheck.PlanCheck{plancheck.ExpectResourceAction(segmentAddr, plancheck.ResourceActionDestroyBeforeCreate)}
	emptyPlan     = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

// filterArg is a filter argument holding the given JSON text as written,
// so that its key order is kept (jsonencode would sort the keys).
func filterArg(json string) string {
	return fmt.Sprintf("  filter = %q", json)
}

const (
	filterA        = `{"operator":"and","conditions":[{"field":"plan","value":"pro"}]}`
	filterAReorder = `{ "conditions": [ { "value": "pro", "field": "plan" } ], "operator": "and" }`
	filterB        = `{"operator":"or","conditions":[{"field":"plan","value":"team"}]}`
)

func TestAccSegment_basic(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: segmentConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(segmentAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(segmentAddr, tfjsonpath.New("name"), str(name)),
					statecheck.ExpectKnownValue(segmentAddr, tfjsonpath.New("filter"), knownvalue.Null()),
					statecheck.ExpectKnownValue(segmentAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

func TestAccSegment_filter(t *testing.T) {
	acctest.SkipIfReal(t, "uses a made-up filter; Resend does not document the filter conditions")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: segmentConfig(name, filterArg(filterA)),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(segmentAddr, tfjsonpath.New("filter"), str(filterA)),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// TestAccSegment_filterKeyOrder checks that a filter that differs only in key
// order and spacing, from the API (which returns the keys sorted) or in the
// configuration, gives an empty plan.
func TestAccSegment_filterKeyOrder(t *testing.T) {
	acctest.SkipIfReal(t, "uses a made-up filter; Resend does not document the filter conditions")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:           segmentConfig(name, filterArg(filterA)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				Config: segmentConfig(name, filterArg(filterAReorder)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             emptyPlan,
					PostApplyPostRefresh: emptyPlan,
				},
			},
		},
	})
}

func TestAccSegment_identity(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: segmentConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(segmentAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(segmentAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    segmentAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccSegment_update(t *testing.T) {
	name, renamed := acctest.RandomName(t), acctest.RandomName(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            segmentConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(segmentAddr, tfjsonpath.New("id"))},
			},
			{
				Config:           segmentConfig(renamed, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(segmentAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(segmentAddr, tfjsonpath.New("name"), str(renamed)),
				},
			},
		},
	})
}

// TestAccSegment_updateFilter checks that adding, changing and removing a
// filter replace the segment, since Resend cannot change a segment's filter.
func TestAccSegment_updateFilter(t *testing.T) {
	acctest.SkipIfReal(t, "uses a made-up filter; Resend does not document the filter conditions")
	name := acctest.RandomName(t)
	replaceStep := func(cfg string, want knownvalue.Check) resource.TestStep {
		return resource.TestStep{
			Config:           cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(segmentAddr, tfjsonpath.New("filter"), want),
			},
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: segmentConfig(name, "")},
			replaceStep(segmentConfig(name, filterArg(filterA)), str(filterA)),
			replaceStep(segmentConfig(name, filterArg(filterB)), str(filterB)),
			replaceStep(segmentConfig(name, ""), knownvalue.Null()),
		},
	})
}

func TestAccSegment_validation(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      segmentConfig(name, filterArg(`{"a":`)),
				ExpectError: regexp.MustCompile(`Invalid JSON String Value`),
			},
			{
				Config:      segmentConfig(name, filterArg(`[1, 2]`)),
				ExpectError: regexp.MustCompile(`must be a JSON object`),
			},
			{
				Config:      segmentConfig(name, `  filter = jsonencode({})`),
				ExpectError: regexp.MustCompile(`(?s)Empty filter.*omit filter\s+to\s+have\s+none`),
			},
			{
				Config:      segmentConfig(name, filterArg(`null`)),
				ExpectError: regexp.MustCompile(`(?s)Empty filter.*omit filter\s+to\s+have\s+none`),
			},
			{
				Config:      segmentConfig("", ""),
				ExpectError: regexp.MustCompile(`Attribute name string length must be at least 1`),
			},
		},
	})
}

func TestAccSegment_import(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: segmentConfig(name, "")},
			{
				ResourceName:      segmentAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    segmentAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				ResourceName:    segmentAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "d91cd9bd-1176-453e-8fc1-35364d380206",
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

// TestAccSegment_importFilter checks that an imported segment's filter is read
// from the API, and that the plan is empty when the configuration has the
// same filter with its keys in another order.
func TestAccSegment_importFilter(t *testing.T) {
	acctest.SkipIfReal(t, "uses a made-up filter; Resend does not document the filter conditions")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: segmentConfig(name, filterArg(filterA))},
			{
				ResourceName:    segmentAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportPlanChecks: resource.ImportPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestAccSegment_generateConfig(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: segmentConfig(name, "")},
			{
				ResourceName:    segmentAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccSegment_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the segment behind Terraform's back through the fake")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: segmentConfig(name, "")},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.SegmentsCollection, fakeSegmentID(t, name)) {
						t.Fatalf("segment %s not found in the fake", name)
					}
				},
				Config: segmentConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(segmentAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccSegment_createReadBackFails checks that when reading a new segment
// back fails, the apply errors, the segment is saved to state and tainted,
// and the next apply replaces it: the account ends with one segment, not two.
func TestAccSegment_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name := acctest.RandomName(t)
	cfg := segmentConfig(name, "")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext("GET", "/segments/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new segment`),
			},
			{
				PreConfig: func() {
					if n := countSegments(name); n != 1 {
						t.Fatalf("%d segments after the failed create, want the 1 that was created", n)
					}
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countSegments(name); n != 1 {
							return fmt.Errorf("%d segments with the name, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccSegment_updateReadBackFails checks that when reading a segment back
// after an update fails, the apply errors but state holds the new name, so
// the next plan is empty.
func TestAccSegment_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name, renamed := acctest.RandomName(t), acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: segmentConfig(name, "")},
			{
				PreConfig: func() {
					// The refresh before the apply reads the segment too; fail
					// the read that follows the update.
					acctest.Fake().FailAfter("PATCH", "/segments/", "GET", "/segments/", 422, nil, failBody)
				},
				Config:      segmentConfig(renamed, ""),
				ExpectError: regexp.MustCompile(`Reading segment after update`),
			},
			{
				Config:           segmentConfig(renamed, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(segmentAddr, tfjsonpath.New("name"), str(renamed)),
				},
			},
		},
	})
}
