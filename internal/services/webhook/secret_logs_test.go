package webhook_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

// TestAccWebhook_signingSecretNotInLogs runs a create, a rotation and a
// destroy with debug logging switched on, and checks that neither the first
// nor the rotated signing secret appears in any log. The provider runs
// in-process, so TF_LOG_PATH collects both Terraform's own log and the
// provider's tflog output. Terraform core at TRACE logs more of its own state
// handling; that is not under the provider's control and is out of scope.
func TestAccWebhook_signingSecretNotInLogs(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "terraform.log")
	t.Setenv("TF_LOG", "DEBUG")
	t.Setenv("TF_LOG_PATH", logPath)
	// The framework's and the provider's own loggers, at the most verbose level.
	t.Setenv("TF_LOG_SDK_FRAMEWORK", "TRACE")
	t.Setenv("TF_LOG_PROVIDER", "TRACE")

	endpoint := endpointFor(t, "/hooks")
	var first, rotated string
	capture := func(into *string) resource.TestCheckFunc {
		return resource.TestCheckResourceAttrWith(hookAddr, "signing_secret", func(v string) error {
			*into = v
			return nil
		})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, `  rotate_signing_secret_trigger = "v1"`),
				Check:  capture(&first),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(hookAddr, tfjsonpath.New("signing_secret"), knownvalue.StringRegexp(secretPattern)),
				},
			},
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, `  rotate_signing_secret_trigger = "v2"`),
				Check:  capture(&rotated),
			},
		},
	})
	if first == "" || rotated == "" || first == rotated {
		t.Fatalf("the test did not read two different secrets (%q, %q)", first, rotated)
	}

	data, err := os.ReadFile(logPath) //nolint:gosec // G304: the test's own log file under t.TempDir()
	if err != nil {
		t.Fatalf("reading the log: %v", err)
	}
	log := string(data)
	// Guard against a vacuous pass: the log must show the provider at work.
	for _, want := range []string{"resend_webhook", "ApplyResourceChange"} {
		if !strings.Contains(log, want) {
			t.Fatalf("the log (%d bytes) lacks %q, so it proves nothing about leaks", len(log), want)
		}
	}
	for name, secret := range map[string]string{"first": first, "rotated": rotated} {
		if strings.Contains(log, secret) {
			t.Errorf("the %s signing secret appears in the debug log", name)
		}
		if strings.Contains(log, strings.TrimPrefix(secret, "whsec_")) {
			t.Errorf("the %s signing secret's secret part appears in the debug log", name)
		}
	}
}
