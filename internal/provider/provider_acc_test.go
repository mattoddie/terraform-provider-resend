package provider_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestMain(m *testing.M) { acctest.Main(m) }

// TestAccProvider_Smoke checks the provider configures from the environment
// Main set up and a plan/apply/destroy cycle succeeds.
func TestAccProvider_Smoke(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "resend" {}

resource "terraform_data" "smoke" {
  input = "ok"
}
`,
			},
		},
	})
}
