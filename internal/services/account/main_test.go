package account_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestMain(m *testing.M) { acctest.Main(m) }

func dataCase(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func actionCase(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps:                    steps,
	})
}

// trigger is a terraform_data resource that invokes the given action after it
// is created.
func trigger(resourceName, action string) string {
	return fmt.Sprintf(`
resource "terraform_data" %q {
  input = %q

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [%s]
    }
  }
}
`, resourceName, resourceName, action)
}

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func num(n int64) knownvalue.Check { return knownvalue.Int64Exact(n) }
