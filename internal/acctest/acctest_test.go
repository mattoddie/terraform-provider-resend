package acctest_test

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/provider"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func TestMain(m *testing.M) { acctest.Main(m) }

// TestHarness_ProviderReachesFake configures the provider from Main's
// environment, as an empty provider block would, and checks its requests
// reach the fake and pass its auth and User-Agent checks.
func TestHarness_ProviderReachesFake(t *testing.T) {
	acctest.PreCheck(t)
	acctest.SkipIfReal(t, "checks the fake wiring")

	if !acctest.UsingFake() || acctest.Fake() == nil {
		t.Fatal("UsingFake must stay true after Main set RESEND_API_KEY for the fake")
	}
	if got := os.Getenv("RESEND_BASE_URL"); got != acctest.Fake().URL() {
		t.Errorf("RESEND_BASE_URL = %q, want the fake's URL %q", got, acctest.Fake().URL())
	}

	ctx := context.Background()
	p := provider.New("test")()
	var schemaResp fwprovider.SchemaResponse
	p.Schema(ctx, fwprovider.SchemaRequest{}, &schemaResp)
	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	attrs := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		attrs[name] = tftypes.NewValue(typ, nil)
	}
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, attrs)}
	var resp fwprovider.ConfigureResponse
	p.Configure(ctx, fwprovider.ConfigureRequest{Config: config, TerraformVersion: "1.17.2"}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Configure: %v", resp.Diagnostics)
	}
	c := resp.ResourceData.(*clients.Clients)

	acctest.Fake().ResetRequests()
	// No routes are registered, so the catch-all 404 shows the checks passed.
	err := c.X.Do(ctx, http.MethodGet, "harness-check", nil, nil)
	if !resendx.IsNotFound(err) {
		t.Fatalf("request to the fake: got %v, want a 404", err)
	}
	reqs := acctest.Fake().Requests()
	if len(reqs) != 1 {
		t.Fatalf("fake recorded %d requests, want 1", len(reqs))
	}
	if got := reqs[0].Header.Get("Authorization"); got != "Bearer "+fakeresend.APIKey {
		t.Errorf("Authorization = %q", got)
	}
	if ua := reqs[0].Header.Get("User-Agent"); !strings.HasPrefix(ua, "terraform-provider-resend/test ") {
		t.Errorf("User-Agent = %q", ua)
	}

	// The fake's 429s carry retry-after: 0, so the provider's transport
	// retries them straight away and the caller never sees them.
	acctest.Fake().RateLimitEvery(2)
	t.Cleanup(func() { acctest.Fake().RateLimitEvery(0) })
	acctest.Fake().ResetRequests()
	for range 3 {
		if err := c.X.Do(ctx, http.MethodGet, "harness-check", nil, nil); !resendx.IsNotFound(err) {
			t.Fatalf("with rate limiting: got %v, want a 404 after retries", err)
		}
	}
	if n := len(acctest.Fake().Requests()); n != 5 {
		t.Errorf("fake saw %d requests, want 5 (3 calls, 2 retried 429s)", n)
	}
}

func TestRandomName(t *testing.T) {
	re := regexp.MustCompile(`^tfacc-[a-z0-9]{8}$`)
	a, b := acctest.RandomName(t), acctest.RandomName(t)
	if !re.MatchString(a) || !re.MatchString(b) || a == b {
		t.Errorf("RandomName gave %q and %q", a, b)
	}
	if !acctest.Sweepable(a) || acctest.Sweepable("production") {
		t.Error("Sweepable must accept tfacc- names only")
	}
}

func TestTestDomain_Fake(t *testing.T) {
	acctest.SkipIfReal(t, "the real API uses RESEND_TEST_DOMAIN")
	if d := acctest.TestDomain(t); !regexp.MustCompile(`^tfacc-[a-z0-9]{8}\.example\.com$`).MatchString(d) {
		t.Errorf("TestDomain = %q", d)
	}
}

// TestActionsAndListsChecks checks action and list tests skip on OpenTofu
// (by provider host or CLI name) and below Terraform 1.14.
func TestActionsAndListsChecks(t *testing.T) {
	cases := []struct {
		name, host, cliPath string
		below114, skip      bool
	}{
		{name: "terraform 1.14"},
		{name: "terraform 1.13", below114: true, skip: true},
		{name: "opentofu by host", host: "registry.opentofu.org", skip: true},
		{name: "opentofu by path", cliPath: "/usr/local/bin/tofu", skip: true},
		{name: "terraform path", cliPath: "/usr/local/bin/terraform", host: "registry.terraform.io"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TF_ACC_PROVIDER_HOST", tc.host)
			t.Setenv("TF_ACC_TERRAFORM_PATH", tc.cliPath)
			req := tfversion.CheckTerraformVersionRequest{TerraformVersion: tfversion.Version1_14_0}
			if tc.below114 {
				req.TerraformVersion = tfversion.Version1_13_0
			}
			skip := ""
			for _, check := range acctest.ActionsAndListsChecks() {
				resp := &tfversion.CheckTerraformVersionResponse{}
				check.CheckTerraformVersion(context.Background(), req, resp)
				if resp.Skip != "" {
					skip = resp.Skip
					break
				}
			}
			if got := skip != ""; got != tc.skip {
				t.Errorf("skipped = %v (%q), want %v", got, skip, tc.skip)
			}
		})
	}
}
