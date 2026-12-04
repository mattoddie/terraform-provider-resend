package template_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestMain(m *testing.M) { acctest.Main(m) }

func init() {
	acctest.AddSweeper("resend_template", sweepTemplates)
}

// sweepTemplates deletes templates left behind by failed acceptance tests,
// recognised by their name starting with prefix.
func sweepTemplates(ctx context.Context, c *clients.Clients, prefix string) error {
	templates, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]*resend.TemplateListItem, bool, error) {
		resp, err := c.SDK.Templates.ListWithContext(ctx, opts)
		if err != nil {
			return nil, false, err
		}
		return resp.Data, resp.HasMore, nil
	}, func(t *resend.TemplateListItem) string { return t.Id })
	if err != nil {
		return fmt.Errorf("listing templates: %w", err)
	}
	for _, t := range templates {
		if !strings.HasPrefix(t.Name, prefix) {
			continue
		}
		if _, err := c.SDK.Templates.RemoveWithContext(ctx, t.Id); err != nil {
			return fmt.Errorf("deleting template %s (%s): %w", t.Name, t.Id, err)
		}
	}
	return nil
}

var htmlSet = regexp.MustCompile(`(?m)^\s*html\s*=`)

const defaultHTML = "<p>Hello {{{NAME}}}</p>"

// templateConfig is a resend_template "test" with the given name, whose alias
// is the same, and extra arguments. The HTML declares a NAME variable unless
// extra declares variables itself.
func templateConfig(name, extra string) string {
	if !strings.Contains(extra, "variables") {
		extra += `
  variables = [{ key = "NAME", type = "string", fallback_value = "friend" }]`
	}
	html := ""
	if !htmlSet.MatchString(extra) {
		html = "  html = \"" + defaultHTML + "\"\n"
	}
	return fmt.Sprintf(`
resource "resend_template" "test" {
  name  = %q
  alias = %q
%s%s
}
`, name, name, html, extra)
}

// triggerConfig is a terraform_data "trigger" that invokes the given action
// after it is created.
func triggerConfig(action string) string {
	return fmt.Sprintf(`
resource "terraform_data" "trigger" {
  input = "trigger"

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [%s]
    }
  }
}
`, action)
}

// requestCount counts the requests the fake recorded, since its last
// ResetRequests, with the given method and a path matching pathPattern.
func requestCount(method, pathPattern string) int {
	re := regexp.MustCompile("^" + pathPattern + "$")
	n := 0
	for _, r := range acctest.Fake().Requests() {
		if r.Method == method && re.MatchString(r.Path) {
			n++
		}
	}
	return n
}

// resetRequests clears the fake's recorded requests; it does nothing against
// the real API. Use it as a step's PreConfig before counting requests.
func resetRequests() {
	if acctest.UsingFake() {
		acctest.Fake().ResetRequests()
	}
}

// expectRequests is a state check that the fake recorded want requests with
// the given method and path pattern (see requestCount). It passes against
// the real API.
func expectRequests(method, pathPattern string, want int) statecheck.StateCheck {
	return acctest.CheckFunc(func() error {
		if !acctest.UsingFake() {
			return nil
		}
		if got := requestCount(method, pathPattern); got != want {
			return fmt.Errorf("%s %s: %d requests, want %d", method, pathPattern, got, want)
		}
		return nil
	})
}

// fakeTemplateID returns the ID of the template with the given name in the
// fake.
func fakeTemplateID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.TemplatesCollection).Find(func(o map[string]any) bool { return o["name"] == name })
	if !ok {
		t.Fatalf("template %s not found in the fake", name)
	}
	return id
}

// failBody is the response of a rejected request; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
