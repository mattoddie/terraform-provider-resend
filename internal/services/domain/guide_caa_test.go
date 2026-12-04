package domain_test

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

// TestCloudflareGuideCAARegex checks the regex the Cloudflare onboarding
// guide uses to split a tracking CAA record's value into Cloudflare's flags,
// tag and value. Terraform's regex function uses Go's RE2 syntax, so the
// pattern is compiled here exactly as Terraform would compile it.
func TestCloudflareGuideCAARegex(t *testing.T) {
	src, err := os.ReadFile("../../../templates/guides/domain-onboarding-cloudflare.md.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`regex\(("(?:[^"\\]|\\.)*"), local\.tracking_caa\.value\)`).FindSubmatch(src)
	if m == nil {
		t.Fatal("the guide no longer has a regex(..., local.tracking_caa.value) call")
	}
	// HCL's string escapes used here (\\ and \") are Go's.
	pattern, err := strconv.Unquote(string(m[1]))
	if err != nil {
		t.Fatalf("unquoting %s: %v", m[1], err)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		t.Fatalf("compiling %q: %v", pattern, err)
	}
	for value, want := range map[string][3]string{
		`0 issue "amazon.com"`:                             {"0", "issue", "amazon.com"},
		`0 issue amazon.com`:                               {"0", "issue", "amazon.com"},
		`128 issuewild "amazon.com"`:                       {"128", "issuewild", "amazon.com"},
		`0  issue  "amazon.com; cansignhttpexchanges=yes"`: {"0", "issue", "amazon.com; cansignhttpexchanges=yes"},
	} {
		got := re.FindStringSubmatch(value)
		if got == nil || [3]string(got[1:]) != want {
			t.Errorf("regex on %q = %q, want %q", value, got, want)
		}
	}
	for _, value := range []string{`issue "amazon.com"`, `0 "amazon.com"`, ``} {
		if re.MatchString(value) {
			t.Errorf("regex matched malformed value %q", value)
		}
	}
}
