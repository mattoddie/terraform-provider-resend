package acctest

import (
	"os"
	"testing"
)

// TestPrepare checks that Main's setup decides the mode, runs the fake-only
// setup only for the fake, and leaves starting the fake to its first use.
func TestPrepare(t *testing.T) {
	savedUsing, savedFake := usingFake, fake
	t.Cleanup(func() { usingFake, fake = savedUsing, savedFake })
	fake = nil

	// An exported key alone must not select the real API, and against the
	// fake the key, base URL and other provider settings are cleared until the
	// fake sets them.
	t.Setenv(RealEnv, "")
	t.Setenv("RESEND_API_KEY", "re_real")
	t.Setenv("RESEND_BASE_URL", "https://api.resend.com/")
	t.Setenv("RESEND_REQUESTS_PER_SECOND", "2")
	t.Setenv("RESEND_MAX_RETRIES", "0")
	ran := false
	prepare(func() { ran = true })
	if !usingFake || !ran {
		t.Errorf("without %s: usingFake = %v, setup ran = %v; want both true", RealEnv, usingFake, ran)
	}
	if fake != nil {
		t.Error("prepare started the fake; it must start on first use, so runs without TF_ACC never start it")
	}
	for _, k := range []string{"RESEND_API_KEY", "RESEND_BASE_URL", "RESEND_REQUESTS_PER_SECOND", "RESEND_MAX_RETRIES"} {
		if v, ok := os.LookupEnv(k); ok {
			t.Errorf("against the fake, prepare left %s = %q; want it unset", k, v)
		}
	}

	t.Setenv(RealEnv, "true")
	prepare(nil)
	if !usingFake {
		t.Errorf("with %s=true: usingFake = false; only \"1\" selects the real API", RealEnv)
	}

	t.Setenv(RealEnv, "1")
	t.Setenv("RESEND_API_KEY", "re_real")
	ran = false
	prepare(func() { ran = true })
	if usingFake || ran {
		t.Errorf("with %s=1: usingFake = %v, setup ran = %v; want both false", RealEnv, usingFake, ran)
	}
	if got := os.Getenv("RESEND_API_KEY"); got != "re_real" {
		t.Errorf("against the real API, prepare changed RESEND_API_KEY to %q", got)
	}
}

// TestFakeStartsOnFirstUse checks that the fake starts when first needed and
// points the provider's environment at it.
func TestFakeStartsOnFirstUse(t *testing.T) {
	savedUsing, savedFake := usingFake, fake
	t.Cleanup(func() { usingFake, fake = savedUsing, savedFake })
	for _, k := range []string{"RESEND_API_KEY", "RESEND_BASE_URL", "RESEND_REQUESTS_PER_SECOND"} {
		t.Setenv(k, "")
	}
	usingFake, fake = true, nil

	f := Fake()
	if f == nil {
		t.Fatal("Fake() = nil against the fake")
	}
	t.Cleanup(f.Close)
	if Fake() != f {
		t.Error("Fake() started a second fake")
	}
	if got := os.Getenv("RESEND_BASE_URL"); got != f.URL() {
		t.Errorf("RESEND_BASE_URL = %q, want %q", got, f.URL())
	}
	if got := os.Getenv("RESEND_REQUESTS_PER_SECOND"); got != fakeRequestsPerSecond {
		t.Errorf("RESEND_REQUESTS_PER_SECOND = %q, want %q", got, fakeRequestsPerSecond)
	}

	usingFake, fake = false, nil
	if Fake() != nil {
		t.Error("Fake() started a fake against the real API")
	}
}
