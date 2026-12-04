package clients

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestFromResource(t *testing.T) {
	var diags diag.Diagnostics
	if got := FromResource(nil, &diags); got != nil || diags.HasError() {
		t.Errorf("nil data: got %v, diags %v", got, diags)
	}

	want := &Clients{}
	if got := FromResource(want, &diags); got != want || diags.HasError() {
		t.Errorf("valid data: got %v, diags %v", got, diags)
	}

	if got := FromResource("nope", &diags); got != nil {
		t.Errorf("wrong type: got %v", got)
	}
	if !diags.HasError() || diags.Errors()[0].Summary() != "Unexpected provider data type" {
		t.Errorf("wrong type: diags %v", diags)
	}
}

func TestNew(t *testing.T) {
	c, err := New(Config{APIKey: "re_x", BaseURL: "http://localhost:1234/v1", RequestsPerSecond: 3, MaxRetries: 2, UserAgent: "ua"})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.SDK.BaseURL.String(); got != "http://localhost:1234/v1/" {
		t.Errorf("base URL = %q, want a trailing slash added", got)
	}
	if c.SDK.UserAgent != "ua" || c.X == nil || c.RequestsPerSecond != 3 || c.MaxRetries != 2 {
		t.Errorf("clients = %+v", c)
	}

	for _, cfg := range []Config{
		{APIKey: "", BaseURL: "https://api.resend.com/"},
		{APIKey: "re_x", BaseURL: "not a url"},
		{APIKey: "re_x", BaseURL: "/relative"},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("New(%+v) should fail", cfg)
		}
	}
}

func TestParseBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.resend.com":      "https://api.resend.com/",
		"https://api.resend.com/":     "https://api.resend.com/",
		"http://localhost:1234/v1":    "http://localhost:1234/v1/",
		"http://localhost:1234/v1/x/": "http://localhost:1234/v1/x/",
	} {
		u, err := ParseBaseURL(in)
		if err != nil || u.String() != want {
			t.Errorf("ParseBaseURL(%q) = %v, %v; want %q", in, u, err, want)
		}
	}
	for _, in := range []string{"", "not a url", "/relative", "api.resend.com", "https://"} {
		_, err := ParseBaseURL(in)
		if err == nil {
			t.Errorf("ParseBaseURL(%q) should fail", in)
			continue
		}
		want := `must be an absolute URL such as "https://api.resend.com/", got "` + in + `"`
		if err.Error() != want {
			t.Errorf("ParseBaseURL(%q) error = %q, want %q", in, err, want)
		}
	}
}
