// Package acctest is the acceptance-test harness. Tests run against the
// in-process fake (internal/fakeresend), or the real API only when
// RESEND_ACC_REAL=1 is set, so an exported RESEND_API_KEY never sends a test
// run to a real team by accident.
//
// Every package with acceptance tests declares
//
//	func TestMain(m *testing.M) { acctest.Main(m) }
//
// Acceptance tests must be in the external <pkg>_test package: acctest
// imports the provider, which imports every area package, so an internal
// test importing acctest would be a cycle.
package acctest

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/provider"
)

// NamePrefix starts the name of every object acceptance tests create, so
// sweepers can tell test leftovers from real objects.
const NamePrefix = "tfacc-"

// fakeRequestsPerSecond is the rate limit against the fake unless the
// package's fake setup sets RESEND_REQUESTS_PER_SECOND; the real default (10)
// would only slow the suite.
const fakeRequestsPerSecond = "1000"

// fakeClearedEnv are the provider's environment variables, cleared before
// tests against the fake.
var fakeClearedEnv = []string{"RESEND_API_KEY", "RESEND_BASE_URL", "RESEND_REQUESTS_PER_SECOND", "RESEND_MAX_RETRIES"}

// RealEnv is the environment variable that, set to "1", runs the tests
// against the real API with RESEND_API_KEY. Anything else uses the fake.
const RealEnv = "RESEND_ACC_REAL"

// ProtoV6ProviderFactories serves the provider in-process as "resend",
// configured from RESEND_API_KEY and RESEND_BASE_URL, which point at the fake
// (started on first use) unless testing the real API.
var ProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"resend": func() (tfprotov6.ProviderServer, error) {
		Fake()
		return providerserver.NewProtocol6WithError(provider.New("test")())()
	},
}

// usingFake is set once by Main before any test runs. fake is started by the
// first Fake call, under fakeMu.
var (
	mainCalled bool
	usingFake  bool

	fakeMu sync.Mutex
	fake   *fakeresend.Server
)

// Main is the TestMain for every package with acceptance tests. It uses the
// fake unless RESEND_ACC_REAL=1 is set at start. The fake starts on first need
// (Fake, PreCheck, Clients or the provider factories) and sets RESEND_API_KEY
// and RESEND_BASE_URL, so a run without TF_ACC never starts it. Main also
// enables sweepers (-sweep=all), which only run against the real API.
func Main(m *testing.M) { MainWithFakeSetup(m, nil) }

// MainWithFakeSetup is Main with a setup run before the tests against the
// fake only, for example to shorten poll intervals.
func MainWithFakeSetup(m *testing.M, setup func()) {
	prepare(setup)
	// resource.TestMain exits the process, so the runner closes the fake.
	resource.TestMain(runner{m})
}

// prepare decides whether the tests use the fake and runs setup if they do.
// Against the fake it clears RESEND_API_KEY and RESEND_BASE_URL, so nothing
// configured before the fake starts can reach the real API.
func prepare(setup func()) {
	mainCalled = true
	usingFake = os.Getenv(RealEnv) != "1"
	if !usingFake {
		return
	}
	// Every provider setting from the environment is cleared, so a value
	// exported for the real API cannot change how the fake tests behave.
	for _, k := range fakeClearedEnv {
		if err := os.Unsetenv(k); err != nil {
			panic("acctest: unsetting " + k + ": " + err.Error())
		}
	}
	if setup != nil {
		setup()
	}
}

type runner struct{ m *testing.M }

func (r runner) Run() int {
	code := r.m.Run()
	fakeMu.Lock()
	defer fakeMu.Unlock()
	if fake != nil {
		fake.Close()
	}
	return code
}

func mustSetenv(key, value string) {
	if err := os.Setenv(key, value); err != nil {
		panic("acctest: setting " + key + ": " + err.Error())
	}
}

// PreCheck verifies the harness is set up; use it in every TestCase.
func PreCheck(t *testing.T) {
	t.Helper()
	if !mainCalled {
		t.Fatal("acctest.Main was not called: add `func TestMain(m *testing.M) { acctest.Main(m) }` to this package")
	}
	if !usingFake && os.Getenv("RESEND_API_KEY") == "" {
		t.Fatal(RealEnv + "=1 is set, so RESEND_API_KEY must be set to run acceptance tests against the real Resend API")
	}
	Fake()
}

// ActionsAndListsChecks are the TerraformVersionChecks for tests of actions
// or list resources: Terraform 1.14+, and never OpenTofu, which lacks both.
func ActionsAndListsChecks() []tfversion.TerraformVersionCheck {
	return []tfversion.TerraformVersionCheck{skipOpenTofu{}, tfversion.SkipBelow(tfversion.Version1_14_0)}
}

// skipOpenTofu skips the test when the tests run with OpenTofu.
type skipOpenTofu struct{}

func (skipOpenTofu) CheckTerraformVersion(_ context.Context, _ tfversion.CheckTerraformVersionRequest, resp *tfversion.CheckTerraformVersionResponse) {
	if usingOpenTofu() {
		resp.Skip = "OpenTofu has no actions and no list resources: skipping test"
	}
}

// usingOpenTofu reports whether the tests run with OpenTofu, detected by
// TF_ACC_PROVIDER_HOST=registry.opentofu.org or a tofu CLI.
func usingOpenTofu() bool {
	return os.Getenv("TF_ACC_PROVIDER_HOST") == "registry.opentofu.org" ||
		filepath.Base(os.Getenv("TF_ACC_TERRAFORM_PATH")) == "tofu"
}

// UsingFake reports whether the tests run against the fake Resend API.
func UsingFake() bool { return usingFake }

// Fake returns the running fake, starting it on first use, or nil when testing
// against the real API.
func Fake() *fakeresend.Server {
	if !usingFake {
		return nil
	}
	fakeMu.Lock()
	defer fakeMu.Unlock()
	if fake == nil {
		fake = fakeresend.New()
		mustSetenv("RESEND_API_KEY", fakeresend.APIKey)
		mustSetenv("RESEND_BASE_URL", fake.URL())
		if os.Getenv("RESEND_REQUESTS_PER_SECOND") == "" {
			mustSetenv("RESEND_REQUESTS_PER_SECOND", fakeRequestsPerSecond)
		}
	}
	return fake
}

// SkipIfFake skips the test when it runs against the fake.
func SkipIfFake(t *testing.T, reason string) {
	t.Helper()
	if usingFake {
		t.Skip("skipped against the fake Resend API: " + reason)
	}
}

// SkipIfReal skips the test when it runs against the real API.
func SkipIfReal(t *testing.T, reason string) {
	t.Helper()
	if !usingFake {
		t.Skip("skipped against the real Resend API: " + reason)
	}
}

// RandomName returns a name for a test object: NamePrefix followed by eight
// random lowercase letters and digits.
func RandomName(t *testing.T) string {
	t.Helper()
	return NamePrefix + randomString(8)
}

// TestDomain returns RESEND_TEST_DOMAIN against the real API (skipping the
// test when unset), or a fresh tfacc-<random>.example.com against the fake.
func TestDomain(t *testing.T) string {
	t.Helper()
	if !usingFake {
		d := os.Getenv("RESEND_TEST_DOMAIN")
		if d == "" {
			t.Skip("RESEND_TEST_DOMAIN must be set to run this test against the real Resend API")
		}
		return d
	}
	return NamePrefix + randomString(8) + ".example.com"
}

const alnum = "abcdefghijklmnopqrstuvwxyz0123456789"

func randomString(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand.Read never fails.
	for i := range b {
		// Slight modulo bias; fine for test names.
		b[i] = alnum[int(b[i])%len(alnum)]
	}
	return string(b)
}

// CheckFunc adapts f to a statecheck.StateCheck for custom assertions, such
// as on the fake's recorded requests. f runs after apply; an error fails the
// step.
func CheckFunc(f func() error) statecheck.StateCheck { return checkFunc(f) }

type checkFunc func() error

func (f checkFunc) CheckState(_ context.Context, _ statecheck.CheckStateRequest, resp *statecheck.CheckStateResponse) {
	resp.Error = f()
}

// Clients returns API clients for the API under test (fake or real), for
// checks that read objects directly. Call it from a test.
func Clients() (*clients.Clients, error) {
	Fake()
	return sweepClients()
}
