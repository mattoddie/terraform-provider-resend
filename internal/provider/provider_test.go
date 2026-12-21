package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func providerSchema(t *testing.T) fwprovider.SchemaResponse {
	t.Helper()
	var resp fwprovider.SchemaResponse
	New("test")().Schema(context.Background(), fwprovider.SchemaRequest{}, &resp)
	return resp
}

// configValue builds a provider config object. Attributes missing from attrs
// are null; use tftypes.UnknownValue for unknown ones.
func configValue(t *testing.T, attrs map[string]any) (tftypes.Type, tftypes.Value) {
	t.Helper()
	typ := providerSchema(t).Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, attrType := range typ.AttributeTypes {
		if v, ok := attrs[name]; ok {
			vals[name] = tftypes.NewValue(attrType, v)
		} else {
			vals[name] = tftypes.NewValue(attrType, nil)
		}
	}
	return typ, tftypes.NewValue(typ, vals)
}

func configure(t *testing.T, attrs map[string]any) fwprovider.ConfigureResponse {
	t.Helper()
	_, raw := configValue(t, attrs)
	req := fwprovider.ConfigureRequest{
		TerraformVersion: "1.17.3",
		Config:           tfsdk.Config{Raw: raw, Schema: providerSchema(t).Schema},
	}
	resp := fwprovider.ConfigureResponse{}
	New("test")().Configure(context.Background(), req, &resp)
	return resp
}

func validate(t *testing.T, attrs map[string]any) []*tfprotov6.Diagnostic {
	t.Helper()
	typ, raw := configValue(t, attrs)
	dv, err := tfprotov6.NewDynamicValue(typ, raw)
	if err != nil {
		t.Fatal(err)
	}
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.ValidateProviderConfig(context.Background(), &tfprotov6.ValidateProviderConfigRequest{Config: &dv})
	if err != nil {
		t.Fatal(err)
	}
	return resp.Diagnostics
}

func count(diags []*tfprotov6.Diagnostic, sev tfprotov6.DiagnosticSeverity) int {
	n := 0
	for _, d := range diags {
		if d.Severity == sev {
			n++
		}
	}
	return n
}

func TestProviderSchemaValid(t *testing.T) {
	resp := providerSchema(t)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(context.Background()); diags.HasError() {
		t.Fatalf("schema implementation: %v", diags)
	}
	if !resp.Schema.Attributes["api_key"].IsSensitive() {
		t.Error("api_key must be sensitive")
	}
}

func TestConfigure_MissingAPIKey(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "")
	resp := configure(t, nil)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error")
	}
	var found bool
	for _, d := range resp.Diagnostics.Errors() {
		if awp, ok := d.(diag.DiagnosticWithPath); ok && awp.Path().Equal(path.Root("api_key")) {
			found = true
			if !strings.Contains(d.Detail(), "RESEND_API_KEY") {
				t.Errorf("detail should mention RESEND_API_KEY: %q", d.Detail())
			}
		}
	}
	if !found {
		t.Errorf("expected an attribute error on api_key, got %v", resp.Diagnostics)
	}
}

func TestConfigure_UnknownAPIKey(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer srv.Close()

	resp := configure(t, map[string]any{"api_key": tftypes.UnknownValue, "base_url": srv.URL})
	errs := resp.Diagnostics.Errors()
	if len(errs) != 1 || errs[0].Summary() != "Unknown Resend API key" {
		t.Fatalf("expected one 'Unknown Resend API key' error, got %v", resp.Diagnostics)
	}
	if awp, ok := errs[0].(diag.DiagnosticWithPath); !ok || !awp.Path().Equal(path.Root("api_key")) {
		t.Errorf("error should be on api_key")
	}
	if hits.Load() != 0 {
		t.Errorf("expected no HTTP requests, got %d", hits.Load())
	}
}

func TestConfigure_EnvFallback(t *testing.T) {
	t.Setenv("RESEND_API_KEY", "re_x")
	resp := configure(t, nil)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	for name, data := range map[string]any{
		"resource": resp.ResourceData, "data source": resp.DataSourceData, "list resource": resp.ListResourceData,
		"action": resp.ActionData, "ephemeral resource": resp.EphemeralResourceData,
	} {
		c, ok := data.(*clients.Clients)
		if !ok || c.SDK == nil {
			t.Errorf("%s data should be *clients.Clients with an SDK client, got %T", name, data)
		}
	}
}

func TestConfigure_RequestsPerSecondEnvFallback(t *testing.T) {
	t.Setenv("RESEND_REQUESTS_PER_SECOND", "2.5")
	resp := configure(t, map[string]any{"api_key": "re_x"})
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if got := resp.ResourceData.(*clients.Clients).RequestsPerSecond; got != 2.5 {
		t.Errorf("env value: requests per second = %v, want 2.5", got)
	}

	resp = configure(t, map[string]any{"api_key": "re_x", "requests_per_second": 4.0})
	if got := resp.ResourceData.(*clients.Clients).RequestsPerSecond; got != 4 {
		t.Errorf("config should win over env: requests per second = %v, want 4", got)
	}

	for _, bad := range []string{"0", "NaN", "-1"} {
		t.Setenv("RESEND_REQUESTS_PER_SECOND", bad)
		if resp := configure(t, map[string]any{"api_key": "re_x"}); !resp.Diagnostics.HasError() {
			t.Errorf("env value %q should be rejected", bad)
		}
	}
}

func TestConfigure_MaxRetriesEnvFallback(t *testing.T) {
	t.Setenv("RESEND_MAX_RETRIES", "")
	resp := configure(t, map[string]any{"api_key": "re_x"})
	if got := resp.ResourceData.(*clients.Clients).MaxRetries; got != 5 {
		t.Errorf("default: max retries = %d, want 5", got)
	}

	t.Setenv("RESEND_MAX_RETRIES", "0")
	resp = configure(t, map[string]any{"api_key": "re_x"})
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if got := resp.ResourceData.(*clients.Clients).MaxRetries; got != 0 {
		t.Errorf("env value: max retries = %d, want 0", got)
	}

	resp = configure(t, map[string]any{"api_key": "re_x", "max_retries": int64(8)})
	if got := resp.ResourceData.(*clients.Clients).MaxRetries; got != 8 {
		t.Errorf("config should win over env: max retries = %d, want 8", got)
	}

	for _, bad := range []string{"-1", "2.5", "many"} {
		t.Setenv("RESEND_MAX_RETRIES", bad)
		resp := configure(t, map[string]any{"api_key": "re_x"})
		if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics.Errors()[0].Detail(), "RESEND_MAX_RETRIES") {
			t.Errorf("env value %q should be rejected, got %v", bad, resp.Diagnostics)
		}
	}
}

func TestValidateConfig_RequestsPerSecondMessage(t *testing.T) {
	diags := validate(t, map[string]any{"requests_per_second": -1.0})
	if count(diags, tfprotov6.DiagnosticSeverityError) != 1 || !strings.Contains(diags[0].Detail, "must be greater than 0") {
		t.Errorf("want one 'must be greater than 0' error, got %v", diags)
	}
}

func TestConfigure_BaseURLAndUserAgent(t *testing.T) {
	resp := configure(t, map[string]any{"api_key": "re_x", "base_url": "http://localhost:1234/"})
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	c := resp.ResourceData.(*clients.Clients)
	if got := c.SDK.BaseURL.String(); got != "http://localhost:1234/" {
		t.Errorf("base url = %q", got)
	}
	want := "terraform-provider-resend/test (+https://registry.terraform.io/providers/mattoddie/resend) terraform/1.17.3"
	if c.SDK.UserAgent != want {
		t.Errorf("user agent = %q, want %q", c.SDK.UserAgent, want)
	}
}

// TestConfigure_PlaintextBaseURLWarning checks plain http warns for a remote
// host, but not for this machine, which test servers and local proxies use.
func TestConfigure_PlaintextBaseURLWarning(t *testing.T) {
	for url, want := range map[string]int{
		"http://api.example.com/": 1,
		"http://localhost:1234/":  0,
		"https://api.resend.com/": 0,
	} {
		resp := configure(t, map[string]any{"api_key": "re_x", "base_url": url})
		if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != want {
			t.Errorf("%s: diagnostics = %v, want %d warning(s)", url, resp.Diagnostics, want)
		}
	}
}

func TestValidateConfig_KeyPrefixWarning(t *testing.T) {
	diags := validate(t, map[string]any{"api_key": "abc"})
	if count(diags, tfprotov6.DiagnosticSeverityError) != 0 {
		t.Errorf("unexpected errors: %v", diags)
	}
	if count(diags, tfprotov6.DiagnosticSeverityWarning) != 1 {
		t.Errorf("expected one warning, got %v", diags)
	}
	if diags := validate(t, map[string]any{"api_key": "re_abc"}); len(diags) != 0 {
		t.Errorf("re_ key should produce no diagnostics, got %v", diags)
	}
}

func TestValidateConfig_RequestsPerSecond(t *testing.T) {
	for _, tc := range []struct {
		v       float64
		wantErr bool
	}{{0, true}, {-1, true}, {0.5, false}, {10, false}} {
		diags := validate(t, map[string]any{"requests_per_second": tc.v})
		if got := count(diags, tfprotov6.DiagnosticSeverityError) > 0; got != tc.wantErr {
			t.Errorf("requests_per_second=%v: error=%v, want %v (%v)", tc.v, got, tc.wantErr, diags)
		}
	}
}

func TestValidateConfig_MaxRetries(t *testing.T) {
	for _, tc := range []struct {
		v       int64
		wantErr bool
	}{{-1, true}, {0, false}, {5, false}} {
		diags := validate(t, map[string]any{"max_retries": tc.v})
		if got := count(diags, tfprotov6.DiagnosticSeverityError) > 0; got != tc.wantErr {
			t.Errorf("max_retries=%v: error=%v, want %v (%v)", tc.v, got, tc.wantErr, diags)
		}
	}
}

func TestUserAgent(t *testing.T) {
	got := userAgent("1.2.3", "1.17.3")
	want := "terraform-provider-resend/1.2.3 (+https://registry.terraform.io/providers/mattoddie/resend) terraform/1.17.3"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestConfigure_SendingAccessKey(t *testing.T) {
	// Configure makes no API call, so the sending-access mapping is pinned
	// against a real SDK error from a server that answers 403.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"statusCode":403,"name":"restricted_api_key","message":"This API key is restricted to only send emails"}`))
	}))
	defer srv.Close()

	resp := configure(t, map[string]any{"api_key": "re_sending", "base_url": srv.URL + "/"})
	c, ok := resp.ResourceData.(*clients.Clients)
	if !ok || c.X == nil {
		t.Fatalf("ResourceData = %#v, want *clients.Clients with X set", resp.ResourceData)
	}

	err := c.X.Do(context.Background(), http.MethodGet, "domains", nil, nil)
	summary, detail := resendx.Describe(err)
	if summary != "Resend API key has sending access only" ||
		detail != "this API key has sending access only; managing Resend resources needs a full access key" {
		t.Fatalf("summary=%q detail=%q", summary, detail)
	}
}

// TestIdentitySchemasDescribed checks that every resource identity
// attribute has a description, which the docs show under "Identity Schema".
func TestIdentitySchemasDescribed(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.GetResourceIdentitySchemas(context.Background(), &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.IdentitySchemas) == 0 {
		t.Fatal("no identity schemas")
	}
	for typeName, s := range resp.IdentitySchemas {
		for _, a := range s.IdentityAttributes {
			if strings.TrimSpace(a.Description) == "" {
				t.Errorf("%s identity attribute %s has no description", typeName, a.Name)
			}
		}
	}
}

// TestEmailBodiesSensitive checks data source email bodies are sensitive, as
// they often hold magic links, one-time codes and password-reset URLs.
func TestEmailBodiesSensitive(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, typeName := range []string{"resend_email", "resend_received_email"} {
		s, ok := resp.DataSourceSchemas[typeName]
		if !ok {
			t.Fatalf("no %s data source", typeName)
		}
		for _, name := range []string{"html", "text"} {
			found := false
			for _, a := range s.Block.Attributes {
				if a.Name == name {
					found = true
					if !a.Sensitive {
						t.Errorf("%s.%s is not sensitive", typeName, name)
					}
				}
			}
			if !found {
				t.Errorf("%s has no %s attribute", typeName, name)
			}
		}
	}
}
