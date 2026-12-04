package domain

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/resend/resend-go/v4"
)

// verificationDomain is a domain with the given status and records, given as
// record kind, type and status.
func verificationDomain(status string, records ...[3]string) resend.Domain {
	d := resend.Domain{Name: "example.com", Status: status}
	for _, r := range records {
		d.Records = append(d.Records, resend.Record{Record: r[0], Name: strings.ToLower(r[0]), Type: r[1], Value: "v", Status: r[2]})
	}
	return d
}

func TestVerificationComplete(t *testing.T) {
	sendingOK := [][3]string{{"SPF", "MX", "verified"}, {"SPF", "TXT", "verified"}, {"DKIM", "TXT", "verified"}}
	for _, tc := range []struct {
		name    string
		d       resend.Domain
		waitFor []string
		forge   bool
		want    bool
	}{
		{"verified", verificationDomain("verified", sendingOK...), []string{"sending"}, false, true},
		{"domain pending", verificationDomain("pending", sendingOK...), []string{"sending"}, false, false},
		{"sending record pending", verificationDomain("verified", [3]string{"SPF", "MX", "pending"}, [3]string{"DKIM", "TXT", "verified"}), []string{"sending"}, false, false},
		{"tracking pending, not waited for", verificationDomain("verified", append(sendingOK, [3]string{"Tracking", "CNAME", "pending"})...), []string{"sending"}, false, true},
		{"tracking pending, waited for", verificationDomain("verified", append(sendingOK, [3]string{"Tracking", "CNAME", "pending"})...), []string{"sending", "tracking"}, false, false},
		{"tracking CAA pending is advisory", verificationDomain("verified", append(sendingOK, [3]string{"Tracking", "CNAME", "verified"}, [3]string{"TrackingCAA", "CAA", "pending"})...), []string{"tracking"}, false, true},
		{"receiving pending, waited for", verificationDomain("verified", [3]string{"Receiving", "MX", "pending"}), []string{"receiving"}, false, false},
		{"unknown kind pending", verificationDomain("verified", append(sendingOK, [3]string{"Other", "TXT", "pending"})...), []string{"sending", "receiving", "tracking"}, false, true},
		{"forge: partially_verified domain, Forge records verified", verificationDomain("partially_verified", append(sendingOK, [3]string{"SPF", "CNAME", "verified"}, [3]string{"Receiving", "MX", "verified"})...), []string{"sending", "receiving"}, true, true},
		{"forge: CNAME pending", verificationDomain("partially_verified", append(sendingOK, [3]string{"SPF", "CNAME", "pending"})...), []string{"sending"}, true, false},
		{"forge: receiving MX pending, waited for", verificationDomain("partially_verified", append(sendingOK, [3]string{"SPF", "CNAME", "verified"}, [3]string{"Receiving", "MX", "pending"})...), []string{"sending", "receiving"}, true, false},
		{"forge: receiving MX pending, not waited for", verificationDomain("partially_verified", append(sendingOK, [3]string{"SPF", "CNAME", "verified"}, [3]string{"Receiving", "MX", "pending"})...), []string{"sending"}, true, true},
		{"forge: other records not checked", verificationDomain("partially_verified", [3]string{"SPF", "MX", "pending"}, [3]string{"DKIM", "TXT", "verified"}, [3]string{"SPF", "CNAME", "verified"}), []string{"sending"}, true, true},
		{"unscoped: partially_verified domain", verificationDomain("partially_verified", append(sendingOK, [3]string{"SPF", "CNAME", "verified"})...), []string{"sending"}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := verificationComplete(tc.d, tc.waitFor, tc.forge); got != tc.want {
				t.Errorf("verificationComplete = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCapabilitiesWithoutRecords(t *testing.T) {
	d := verificationDomain("pending", [3]string{"SPF", "MX", "pending"}, [3]string{"DKIM", "TXT", "pending"})
	if got := capabilitiesWithoutRecords(d.Records, []string{"tracking", "sending", "receiving"}); !slices.Equal(got, []string{"receiving", "tracking"}) {
		t.Errorf("capabilitiesWithoutRecords = %v, want [receiving tracking]", got)
	}
	if got := capabilitiesWithoutRecords(d.Records, []string{"sending"}); got != nil {
		t.Errorf("capabilitiesWithoutRecords = %v, want none", got)
	}
	// A TrackingCAA record alone does not count as tracking records.
	caa := verificationDomain("pending", [3]string{"TrackingCAA", "CAA", "pending"})
	if got := capabilitiesWithoutRecords(caa.Records, []string{"tracking"}); !slices.Equal(got, []string{"tracking"}) {
		t.Errorf("capabilitiesWithoutRecords = %v, want [tracking]", got)
	}
}

func TestUnverifiedRecordsDetail(t *testing.T) {
	d := resend.Domain{Name: "example.com", Status: "failed", Records: []resend.Record{
		{Record: "SPF", Name: "send", Type: "MX", Value: "feedback-smtp.us-east-1.amazonses.com", Status: "failed"},
		{Record: "SPF", Name: "send", Type: "TXT", Value: `"v=spf1 include:amazonses.com ~all"`, Status: "verified"},
		{Record: "DKIM", Name: "resend._domainkey", Type: "TXT", Value: "p=abc", Status: "pending"},
	}}
	got := unverifiedRecordsDetail(d)
	for _, want := range []string{
		"Domain status: failed.",
		"\n  dkim: resend._domainkey TXT p=abc (pending)\n  spf_mx: send MX feedback-smtp.us-east-1.amazonses.com (failed)\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("detail = %q, want it to contain %q", got, want)
		}
	}
	if strings.Contains(got, "spf_txt") {
		t.Errorf("detail = %q lists a verified record", got)
	}
}

// TestDomainForgeDelete_warns checks the warning destroying
// resend_domain_forge gives, which acceptance tests cannot observe.
func TestDomainForgeDelete_warns(t *testing.T) {
	ctx := context.Background()
	r := NewDomainForgeResource()
	var sch resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sch)
	typ := sch.Schema.Type().TerraformType(ctx)
	req := resource.DeleteRequest{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
	resp := resource.DeleteResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}}
	r.Delete(ctx, req, &resp)

	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 {
		t.Fatalf("diagnostics = %v, want one warning", resp.Diagnostics)
	}
	if got := resp.Diagnostics.Warnings()[0].Summary(); got != "Resend Forge cannot be disabled through the API; it remains enabled for this domain" {
		t.Errorf("warning = %q", got)
	}
}

func TestWarnOnForgeLabel(t *testing.T) {
	d := resend.Domain{Name: "example.com", Records: []resend.Record{
		{Record: "SPF", Name: "send", Type: "TXT"},
		{Record: "SPF", Name: "bounces", Type: "CNAME"},
	}}
	for _, tc := range []struct {
		name  string
		label types.String
		warns bool
	}{
		{"matches", types.StringValue("bounces"), false},
		{"not configured", types.StringNull(), false},
		{"kept earlier label", types.StringValue("outbound"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diags diag.Diagnostics
			warnOnForgeLabel(&diags, tc.label, d)
			if got := diags.WarningsCount() == 1; got != tc.warns || diags.HasError() {
				t.Fatalf("diagnostics = %v, want warning: %v", diags, tc.warns)
			}
			if tc.warns && !strings.Contains(diags.Warnings()[0].Detail(), `"bounces"`) {
				t.Errorf("warning detail = %q, want the kept label", diags.Warnings()[0].Detail())
			}
		})
	}
}
