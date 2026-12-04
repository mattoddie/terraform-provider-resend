package apikey_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

// TestAccAPIKeyEphemeral_basic opens the ephemeral key, surfaces its token
// through the echo provider, and checks that the key was deleted when the run
// ended.
func TestAccAPIKeyEphemeral_basic(t *testing.T) {
	name := acctest.RandomName(t)
	factories := map[string]func() (tfprotov6.ProviderServer, error){
		"echo": echoprovider.NewProviderServer(),
	}
	for k, v := range acctest.ProtoV6ProviderFactories {
		factories[k] = v
	}
	cfg := fmt.Sprintf(`
ephemeral "resend_api_key" "test" {
  name = %q
}

provider "echo" {
  data = ephemeral.resend_api_key.test
}

resource "echo" "key" {}
`, name)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: factories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_10_0)},
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					if acctest.UsingFake() {
						acctest.Fake().ResetRequests()
					}
				},
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("echo.key", tfjsonpath.New("data").AtMapKey("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue("echo.key", tfjsonpath.New("data").AtMapKey("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue("echo.key", tfjsonpath.New("data").AtMapKey("permission"), knownvalue.StringExact("full_access")),
					statecheck.ExpectKnownValue("echo.key", tfjsonpath.New("data").AtMapKey("token"), knownvalue.StringRegexp(tokenPattern)),
					acctest.CheckFunc(func() error {
						if !acctest.UsingFake() {
							return nil
						}
						created, deleted := requestCount("POST", "/api-keys"), 0
						for _, r := range acctest.Fake().Requests() {
							if r.Method == "DELETE" && strings.HasPrefix(r.Path, "/api-keys/") {
								deleted++
							}
						}
						if created == 0 || created != deleted {
							return fmt.Errorf("%d keys created, %d deleted; want equal and non-zero", created, deleted)
						}
						if n := len(acctest.Fake().Collection("api-keys").List()); n != 0 {
							return fmt.Errorf("%d keys left in the fake after the run, want 0", n)
						}
						return nil
					}),
				},
			},
		},
	})
}
