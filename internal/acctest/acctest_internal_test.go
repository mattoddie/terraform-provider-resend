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

	t.Setenv("RESEND_API_KEY", "")
	ran := false
	prepare(func() { ran = true })
	if !usingFake || !ran {
		t.Errorf("without RESEND_API_KEY: usingFake = %v, setup ran = %v; want both true", usingFake, ran)
	}
	if fake != nil {
		t.Error("prepare started the fake; it must start on first use, so runs without TF_ACC never start it")
	}

	t.Setenv("RESEND_API_KEY", "re_real")
	ran = false
	prepare(func() { ran = true })
	if usingFake || ran {
		t.Errorf("with RESEND_API_KEY: usingFake = %v, setup ran = %v; want both false", usingFake, ran)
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
