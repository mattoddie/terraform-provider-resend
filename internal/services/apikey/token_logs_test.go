package apikey_test

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

var tokenPattern = regexp.MustCompile(`^re_\S+`)

// TestAccAPIKey_tokenNotInLogs runs a create, an update and a destroy with
// debug logging and checks the token appears in no log. The provider runs
// in-process, so TF_LOG_PATH collects Terraform's log and the provider's
// tflog output. Terraform core TRACE logging is out of the provider's control.
func TestAccAPIKey_tokenNotInLogs(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "terraform.log")
	t.Setenv("TF_LOG", "DEBUG")
	t.Setenv("TF_LOG_PATH", logPath)
	// The framework's and the provider's own loggers, at the most verbose level.
	t.Setenv("TF_LOG_SDK_FRAMEWORK", "TRACE")
	t.Setenv("TF_LOG_PROVIDER", "TRACE")

	name := acctest.RandomName(t)
	var token string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, ""),
				Check: resource.TestCheckResourceAttrWith(keyAddr, "token", func(v string) error {
					token = v
					return nil
				}),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(keyAddr, tfjsonpath.New("token"), knownvalue.StringRegexp(tokenPattern)),
				},
			},
			{
				Config: keyConfig(name+"-renamed", ""),
			},
		},
	})
	if token == "" {
		t.Fatal("the test never read the token from state")
	}

	data, err := os.ReadFile(logPath) //nolint:gosec // G304: the test's own log file under t.TempDir()
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	log := string(data)
	// Guard against a vacuous pass: the log must show the provider at work.
	for _, want := range []string{"resend_api_key", "ApplyResourceChange"} {
		if !strings.Contains(log, want) {
			t.Fatalf("the log (%d bytes) lacks %q, so it proves nothing about leaks", len(log), want)
		}
	}
	if strings.Contains(log, token) {
		t.Errorf("the token appears in the debug log")
	}
	if strings.Contains(log, strings.TrimPrefix(token, "re_")) {
		t.Errorf("the token's secret part appears in the debug log")
	}
}

// TestAccAPIKeyEphemeral_tokenNotInLogs does the same for the ephemeral
// resource.
func TestAccAPIKeyEphemeral_tokenNotInLogs(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "terraform.log")
	t.Setenv("TF_LOG", "DEBUG")
	t.Setenv("TF_LOG_PATH", logPath)
	t.Setenv("TF_LOG_SDK_FRAMEWORK", "TRACE")
	t.Setenv("TF_LOG_PROVIDER", "TRACE")

	factories := map[string]func() (tfprotov6.ProviderServer, error){"echo": echoprovider.NewProviderServer()}
	for k, v := range acctest.ProtoV6ProviderFactories {
		factories[k] = v
	}
	var token string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: factories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_10_0)},
		Steps: []resource.TestStep{
			{
				Config: `
ephemeral "resend_api_key" "test" {
  name = "` + acctest.RandomName(t) + `"
}

provider "echo" {
  data = ephemeral.resend_api_key.test
}

resource "echo" "key" {}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					captureString{addr: "echo.key", path: tfjsonpath.New("data").AtMapKey("token"), into: &token},
				},
			},
		},
	})
	if token == "" {
		t.Fatal("the test never read the token")
	}
	data, err := os.ReadFile(logPath) //nolint:gosec // G304: the test's own log file under t.TempDir()
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	log := string(data)
	for _, want := range []string{"resend_api_key", "OpenEphemeralResource"} {
		if !strings.Contains(log, want) {
			t.Fatalf("the log (%d bytes) lacks %q, so it proves nothing about leaks", len(log), want)
		}
	}
	if strings.Contains(log, token) || strings.Contains(log, strings.TrimPrefix(token, "re_")) {
		t.Errorf("the ephemeral token appears in the debug log")
	}
}

// captureString is a state check that stores a string attribute.
type captureString struct {
	addr string
	path tfjsonpath.Path
	into *string
}

func (c captureString) CheckState(ctx context.Context, req statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	for _, r := range req.State.Values.RootModule.Resources {
		if r.Address != c.addr {
			continue
		}
		v, err := tfjsonpath.Traverse(r.AttributeValues, c.path)
		if err != nil {
			resp.Error = err
			return
		}
		s, ok := v.(string)
		if !ok {
			resp.Error = fmt.Errorf("%s is %T, want a string", c.path, v)
			return
		}
		*c.into = s
		return
	}
	resp.Error = fmt.Errorf("%s not in state", c.addr)
}
