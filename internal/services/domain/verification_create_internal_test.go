package domain

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// verificationRun is the outcome of runVerification.
type verificationRun struct {
	errors []diag.Diagnostic
	saved  bool
	fake   *fakeresend.Server
}

// summaries returns the summaries of the run's errors.
func (v verificationRun) summaries() []string {
	var out []string
	for _, d := range v.errors {
		out = append(out, d.Summary())
	}
	return out
}

// verifyRequests counts the run's POST /domains/{id}/verify requests.
func (v verificationRun) verifyRequests() int {
	n := 0
	for _, r := range v.fake.Requests() {
		if r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/verify") {
			n++
		}
	}
	return n
}

// runVerification runs resend_domain_verification's Create for a new domain,
// example.com, on a fresh fake, with the given create timeout. prepare runs
// before Create, with the domain ID; use it to stall or fail verification.
func runVerification(t *testing.T, ctx context.Context, timeout string, prepare func(s *fakeresend.Server, id string)) verificationRun {
	t.Helper()
	s := fakeresend.New()
	t.Cleanup(s.Close)
	c, err := clients.New(clients.Config{APIKey: fakeresend.APIKey, BaseURL: s.URL(), RequestsPerSecond: 1000, MaxRetries: 2, UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := c.SDK.Domains.CreateWithContext(ctx, &resend.CreateDomainRequest{Name: "example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if prepare != nil {
		prepare(s, d.Id)
	}

	r := &domainVerificationResource{client: c}
	var sch resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sch)
	typ := sch.Schema.Type().TerraformType(ctx)
	plan := tfsdk.Plan{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}
	diags := plan.Set(ctx, &domainVerificationModel{
		ID:         types.StringUnknown(),
		DomainID:   types.StringValue(d.Id),
		WaitFor:    types.SetValueMust(types.StringType, []attr.Value{types.StringValue(waitSending)}),
		Scope:      types.SetNull(types.StringType),
		Status:     types.StringUnknown(),
		VerifiedAt: types.StringUnknown(),
		Timeouts: timeouts.Value{Object: types.ObjectValueMust(
			map[string]attr.Type{"create": types.StringType},
			map[string]attr.Value{"create": types.StringValue(timeout)},
		)},
	})
	if diags.HasError() {
		t.Fatal(diags)
	}
	resp := resource.CreateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
	return verificationRun{errors: resp.Diagnostics.Errors(), saved: !resp.State.Raw.IsNull(), fake: s}
}

// createVerification runs Create for a stalled domain, checks that nothing
// was saved, and returns the errors' summaries.
func createVerification(t *testing.T, ctx context.Context, timeout string, prepare func(s *fakeresend.Server, id string)) []string {
	t.Helper()
	run := runVerification(t, ctx, timeout, func(s *fakeresend.Server, id string) {
		s.StallDomainVerification("example.com")
		if prepare != nil {
			prepare(s, id)
		}
	})
	if run.saved {
		t.Error("a failed verification saved state")
	}
	return run.summaries()
}

// fastVerification makes Create poll every 20ms and ask Resend to verify
// again every 100ms, for the rest of the test.
func fastVerification(t *testing.T) {
	t.Helper()
	poll, reverify := pollInterval, reverifyInterval
	pollInterval, reverifyInterval = 20*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { pollInterval, reverifyInterval = poll, reverify })
}

// TestDomainVerificationCreate_reverifies checks that Create asks Resend to
// verify again while it waits, and that a failed status before the timeout is
// not the end: the fake fails the first two verify requests and verifies on
// the third.
func TestDomainVerificationCreate_reverifies(t *testing.T) {
	fastVerification(t)
	run := runVerification(t, context.Background(), "10s", func(s *fakeresend.Server, _ string) {
		s.FailDomainVerificationUntil("example.com", 3)
	})
	if len(run.errors) != 0 || !run.saved {
		t.Fatalf("errors = %v, saved = %v; want a saved verification", run.summaries(), run.saved)
	}
	// The third verify request verifies the domain. A slow machine can send
	// one more before the read that sees it verified, so this is a minimum.
	if n := run.verifyRequests(); n < 3 {
		t.Errorf("verify requests = %d, want at least 3", n)
	}
}

// TestDomainVerificationCreate_reverifyErrorRetried checks that an API error
// on a later verify request does not fail Create: it is retried at the next
// interval. The fake fails the first verification, answers the second verify
// request with a 500, and verifies on the third.
func TestDomainVerificationCreate_reverifyErrorRetried(t *testing.T) {
	fastVerification(t)
	run := runVerification(t, context.Background(), "10s", func(s *fakeresend.Server, id string) {
		s.FailDomainVerificationUntil("example.com", 2)
		verify := "/domains/" + id + "/verify"
		s.FailAfter(http.MethodPost, verify, http.MethodPost, verify, http.StatusInternalServerError,
			nil, `{"name":"internal_server_error","message":"Something went wrong"}`)
	})
	if len(run.errors) != 0 || !run.saved {
		t.Fatalf("errors = %v, saved = %v; want a saved verification", run.summaries(), run.saved)
	}
	var statuses []int
	for _, r := range run.fake.Requests() {
		if r.Method == http.MethodPost && strings.HasSuffix(r.Path, "/verify") {
			statuses = append(statuses, r.Status)
		}
	}
	if len(statuses) < 3 || statuses[1] != http.StatusInternalServerError {
		t.Errorf("verify request statuses = %v, want at least 3 with the second failed", statuses)
	}
}

// TestDomainVerificationCreate_failedUntilTimeout checks that a domain Resend
// keeps reporting failed is verified again until the timeout, which then
// fails with the records that are not verified.
func TestDomainVerificationCreate_failedUntilTimeout(t *testing.T) {
	fastVerification(t)
	run := runVerification(t, context.Background(), "550ms", func(s *fakeresend.Server, _ string) {
		s.FailDomainVerificationUntil("example.com", 1000)
	})
	if run.saved {
		t.Error("a failed verification saved state")
	}
	if got := run.summaries(); len(got) != 1 || got[0] != "Domain verification timed out" {
		t.Fatalf("errors = %v, want Domain verification timed out", got)
	}
	// The last read is failed, or pending if it came right after a verify
	// request.
	if detail := run.errors[0].Detail(); !regexp.MustCompile(`\n  spf_mx: send MX \S+ \((failed|pending)\)\n`).MatchString(detail) {
		t.Errorf("detail = %q, want the records that are not verified", detail)
	}
	// One request at the start, then one about every 100ms until the
	// deadline: at least four in 550ms, allowing for a slow machine.
	if n := run.verifyRequests(); n < 4 {
		t.Errorf("verify requests = %d, want at least 4", n)
	}
}

func TestDomainVerificationCreate_cancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(300*time.Millisecond, cancel)
	got := createVerification(t, ctx, "1h", nil)
	if len(got) != 1 || got[0] != "Domain verification cancelled" {
		t.Errorf("errors = %v, want Domain verification cancelled", got)
	}
}

func TestDomainVerificationCreate_deadlineDuringVerify(t *testing.T) {
	got := createVerification(t, context.Background(), "500ms", func(s *fakeresend.Server, id string) {
		// The verify request is rate limited with a long Retry-After, so the
		// deadline passes while the transport waits to retry it.
		s.FailNext(http.MethodPost, "/domains/"+id+"/verify", http.StatusTooManyRequests,
			map[string]string{"Retry-After": "30"}, `{"name":"rate_limit_exceeded","message":"Too many requests"}`)
	})
	if len(got) != 1 || !strings.Contains(got[0], "timed out") {
		t.Errorf("errors = %v, want Domain verification timed out", got)
	}
}

// TestDomainVerificationCreate_deadlineDuringReverify checks that a timeout
// while a later verify request waits still lists the records that are not
// verified, from the last read of the domain.
func TestDomainVerificationCreate_deadlineDuringReverify(t *testing.T) {
	fastVerification(t)
	run := runVerification(t, context.Background(), "500ms", func(s *fakeresend.Server, id string) {
		s.StallDomainVerification("example.com")
		// The second verify request is rate limited with a long Retry-After,
		// so the deadline passes while the transport waits to retry it.
		verify := "/domains/" + id + "/verify"
		s.FailAfter(http.MethodPost, verify, http.MethodPost, verify, http.StatusTooManyRequests,
			map[string]string{"Retry-After": "30"}, `{"name":"rate_limit_exceeded","message":"Too many requests"}`)
	})
	if run.saved {
		t.Error("a failed verification saved state")
	}
	if got := run.summaries(); len(got) != 1 || got[0] != "Domain verification timed out" {
		t.Fatalf("errors = %v, want Domain verification timed out", got)
	}
	if detail := run.errors[0].Detail(); !regexp.MustCompile(`\n  spf_mx: send MX \S+ \(pending\)\n`).MatchString(detail) {
		t.Errorf("detail = %q, want the records that are not verified", detail)
	}
}
