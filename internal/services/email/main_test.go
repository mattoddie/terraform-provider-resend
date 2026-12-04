package email_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func TestMain(m *testing.M) { acctest.Main(m) }

func actionCase(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps:                    steps,
	})
}

func dataCase(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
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

// action is an action block of the given type and name with the given config
// body.
func action(typ, name, body string) string {
	return fmt.Sprintf(`
action %q %q {
  config {
%s
  }
}
`, typ, name, body)
}

// posts returns the recorded requests with the given method and path.
func posts(method, path string) []fakeresend.RecordedRequest {
	var out []fakeresend.RecordedRequest
	for _, r := range acctest.Fake().Requests() {
		if r.Method == method && r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

// sha256Hex is the default idempotency key of a request body.
func sha256Hex(body []byte) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(string(body))))
	return hex.EncodeToString(sum[:])
}

func resetRequests() { acctest.Fake().ResetRequests() }
