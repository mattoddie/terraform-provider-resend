package domain

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"
)

func TestRecordKeys(t *testing.T) {
	for _, tc := range []struct {
		name               string
		sending, receiving bool
		tracking           string
		want               []string
	}{
		{"sending only (API default)", true, false, "", []string{"spf_mx", "spf_txt", "dkim"}},
		{"sending and receiving", true, true, "", []string{"spf_mx", "spf_txt", "dkim", "receiving_mx"}},
		{"receiving only", false, true, "", []string{"receiving_mx"}},
		{"sending with tracking", true, false, "links", []string{"spf_mx", "spf_txt", "dkim", "tracking"}},
		{"everything", true, true, "links", []string{"spf_mx", "spf_txt", "dkim", "receiving_mx", "tracking"}},
		{"nothing enabled", false, false, "", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := RecordKeys(tc.sending, tc.receiving, tc.tracking); !slices.Equal(got, tc.want) {
				t.Errorf("RecordKeys(%v, %v, %q) = %v, want %v", tc.sending, tc.receiving, tc.tracking, got, tc.want)
			}
		})
	}
}

func keysOf(m map[string]resend.Record) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func TestKeyRecords(t *testing.T) {
	got := KeyRecords([]resend.Record{
		{Record: "SPF", Name: "send", Type: "MX", Priority: json.Number("10")},
		{Record: "SPF", Name: "send", Type: "TXT"},
		{Record: "DKIM", Name: "resend._domainkey", Type: "TXT"},
		{Record: "Receiving", Name: "example.com", Type: "MX"},
		{Record: "Tracking", Name: "links", Type: "CNAME"},
		{Record: "TrackingCAA", Name: "links", Type: "CAA"},
		{Record: "DMARC", Name: "_dmarc", Type: "TXT"},
		{Record: "Forge", Name: "b", Type: "CNAME"},
		{Record: "Forge", Name: "a", Type: "CNAME"},
	})
	want := []string{"dkim", "dmarc_1", "forge_1", "forge_2", "receiving_mx", "spf_mx", "spf_txt", "tracking", "tracking_caa"}
	if k := keysOf(got); !slices.Equal(k, want) {
		t.Fatalf("keys = %v, want %v", k, want)
	}
	if got["spf_mx"].Priority != "10" || got["dkim"].Name != "resend._domainkey" {
		t.Errorf("records mixed up: %+v", got)
	}
	if got["forge_1"].Name != "a" || got["forge_2"].Name != "b" {
		t.Errorf("unknown record types must be numbered in name order: %+v %+v", got["forge_1"], got["forge_2"])
	}
}

func TestKeyRecords_LegacyDKIM(t *testing.T) {
	got := KeyRecords([]resend.Record{
		{Record: "SPF", Name: "send", Type: "MX"},
		{Record: "DKIM", Name: "zzz._domainkey", Type: "CNAME"},
		{Record: "DKIM", Name: "aaa._domainkey", Type: "CNAME"},
		{Record: "DKIM", Name: "mmm._domainkey", Type: "CNAME"},
	})
	if k, want := keysOf(got), []string{"dkim_1", "dkim_2", "dkim_3", "spf_mx"}; !slices.Equal(k, want) {
		t.Fatalf("keys = %v, want %v", k, want)
	}
	for key, name := range map[string]string{"dkim_1": "aaa._domainkey", "dkim_2": "mmm._domainkey", "dkim_3": "zzz._domainkey"} {
		if got[key].Name != name {
			t.Errorf("%s = %q, want %q (sorted by name)", key, got[key].Name, name)
		}
	}
}

func TestPlannedKeys_KeepsLegacyDKIM(t *testing.T) {
	prior := []string{"spf_mx", "spf_txt", "dkim_1", "dkim_2", "dkim_3"}
	got := plannedKeys(true, true, "", prior)
	want := []string{"spf_mx", "spf_txt", "dkim_1", "dkim_2", "dkim_3", "receiving_mx"}
	if !slices.Equal(got, want) {
		t.Errorf("plannedKeys = %v, want %v", got, want)
	}
	if got := plannedKeys(false, true, "", prior); !slices.Equal(got, []string{"receiving_mx"}) {
		t.Errorf("sending disabled: plannedKeys = %v", got)
	}
}

func TestSplitRecords(t *testing.T) {
	keyed := KeyRecords([]resend.Record{
		{Record: "SPF", Name: "send", Type: "MX"},
		{Record: "SPF", Name: "send", Type: "TXT"},
		{Record: "DKIM", Name: "resend._domainkey", Type: "TXT"},
		{Record: "Tracking", Name: "links", Type: "CNAME"},
		{Record: "TrackingCAA", Name: "links", Type: "CAA"},
	})
	records, extra, missing := splitRecords(keyed, RecordKeys(true, false, "links"))
	if k := keysOf(records); !slices.Equal(k, []string{"dkim", "spf_mx", "spf_txt", "tracking"}) {
		t.Errorf("records keys = %v", k)
	}
	if k := keysOf(extra); !slices.Equal(k, []string{"tracking_caa"}) {
		t.Errorf("extra keys = %v", k)
	}
	if len(missing) != 0 {
		t.Errorf("missing = %v", missing)
	}

	_, _, missing = splitRecords(keyed, RecordKeys(true, true, "links"))
	if !slices.Equal(missing, []string{"receiving_mx"}) {
		t.Errorf("missing = %v, want [receiving_mx]", missing)
	}
}

func TestSetRecords_MissingKeyWarnsOnReadAndFailsOnApply(t *testing.T) {
	records := []resend.Record{
		{Record: "SPF", Name: "send", Type: "MX", Priority: json.Number("10")},
		{Record: "SPF", Name: "send", Type: "TXT"},
	}
	m := domainModel{Capabilities: capabilitiesValue(nil)}

	// Read: no planned keys, so the rules say dkim is expected.
	diags := m.setRecords(records, types.MapNull(recordObjectType))
	if diags.HasError() || diags.WarningsCount() != 1 || !strings.Contains(diags[0].Detail(), "dkim") {
		t.Fatalf("read: diags = %v, want one warning naming dkim", diags)
	}
	if k := slices.Sorted(maps.Keys(m.Records.Elements())); !slices.Equal(k, []string{"spf_mx", "spf_txt"}) {
		t.Errorf("read: records keys = %v", k)
	}

	// Create/Update: the plan promised dkim.
	diags = m.setRecords(records, plannedRecordsValue(RecordKeys(true, false, "")))
	if !diags.HasError() || !strings.Contains(diags[0].Detail(), "dkim") {
		t.Fatalf("apply: diags = %v, want an error naming dkim", diags)
	}
}
