package fakeresend

import (
	"net/http"
	"testing"
)

// recordKinds returns "record/type" for each record in a domain response.
func recordKinds(t *testing.T, d map[string]any) []string {
	t.Helper()
	recs, ok := d["records"].([]any)
	if !ok {
		t.Fatalf("no records array in %v", d)
	}
	out := make([]string, 0, len(recs))
	for _, r := range recs {
		m := r.(map[string]any)
		out = append(out, m["record"].(string)+"/"+m["type"].(string))
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestDomains_CreateLowercasesAndReturnsSendingRecords(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	resp, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"Mail.Example.COM","custom_return_path":"outbound"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create: %d %v", resp.StatusCode, d)
	}
	if d["name"] != "mail.example.com" || d["status"] != "not_started" || d["region"] != "us-east-1" {
		t.Errorf("create response = %v", d)
	}
	if d["dnsProvider"] == nil {
		t.Errorf("create response should carry dnsProvider: %v", d)
	}
	if got, want := recordKinds(t, d), []string{"SPF/MX", "SPF/TXT", "DKIM/TXT"}; !equalStrings(got, want) {
		t.Errorf("records = %v, want %v", got, want)
	}
	recs := d["records"].([]any)
	if spf := recs[0].(map[string]any); spf["name"] != "outbound" || spf["priority"] != float64(10) || spf["ttl"] != "Auto" {
		t.Errorf("SPF MX record = %v, want name outbound, priority 10, ttl Auto", spf)
	}
	if dkim := recs[2].(map[string]any); dkim["name"] != "resend._domainkey" {
		t.Errorf("DKIM record = %v", dkim)
	}
	if _, ok := recs[1].(map[string]any)["priority"]; ok {
		t.Error("TXT records have no priority")
	}

	_, got := do(t, s, http.MethodGet, "domains/"+d["id"].(string), nil, "")
	for _, k := range []string{"tls", "custom_return_path", "dnsProvider"} {
		if _, ok := got[k]; ok {
			t.Errorf("GET must not return %q (the API does not): %v", k, got)
		}
	}
	if got["object"] != "domain" {
		t.Errorf("GET object = %v", got["object"])
	}
}

func TestDomains_RecordsFollowCapabilitiesAndTracking(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	_, d := do(t, s, http.MethodPost, "domains", nil,
		`{"name":"example.com","tracking_subdomain":"links","capabilities":{"sending":"enabled","receiving":"enabled"}}`)
	if got, want := recordKinds(t, d), []string{"SPF/MX", "SPF/TXT", "DKIM/TXT", "Receiving/MX", "Tracking/CNAME"}; !equalStrings(got, want) {
		t.Fatalf("records = %v, want %v", got, want)
	}
	id := d["id"].(string)

	// The tracking subdomain can be changed but not removed.
	resp, body := do(t, s, http.MethodPatch, "domains/"+id, nil, `{"tracking_subdomain":""}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("removing tracking_subdomain: %d %v, want 422", resp.StatusCode, body)
	}
	resp, _ = do(t, s, http.MethodPatch, "domains/"+id, nil,
		`{"capabilities":{"sending":"enabled","receiving":"disabled"},"tracking_subdomain":"Track","open_tracking":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch: %d", resp.StatusCode)
	}
	_, got := do(t, s, http.MethodGet, "domains/"+id, nil, "")
	if kinds, want := recordKinds(t, got), []string{"SPF/MX", "SPF/TXT", "DKIM/TXT", "Tracking/CNAME"}; !equalStrings(kinds, want) {
		t.Errorf("after disabling receiving and changing tracking: records = %v, want %v", kinds, want)
	}
	if got["tracking_subdomain"] != "track" || got["open_tracking"] != true {
		t.Errorf("after patch: %v", got)
	}
	if c := got["capabilities"].(map[string]any); c["receiving"] != "disabled" {
		t.Errorf("capabilities = %v", c)
	}

	resp, body = do(t, s, http.MethodPatch, "domains/"+id, nil, `{"capabilities":{"sending":"disabled","receiving":"disabled"}}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("disabling everything: %d %v, want 422", resp.StatusCode, body)
	}
}

func TestDomains_VerifyFlipsPendingOnNextGet(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"example.com"}`)
	id := d["id"].(string)

	if resp, _ := do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("verify: %d", resp.StatusCode)
	}
	for i, want := range []string{"pending", "verified", "verified"} {
		_, got := do(t, s, http.MethodGet, "domains/"+id, nil, "")
		if got["status"] != want {
			t.Errorf("GET %d: status %v, want %s", i+1, got["status"], want)
		}
		if rec := got["records"].([]any)[0].(map[string]any); rec["status"] != want {
			t.Errorf("GET %d: record status %v, want %s", i+1, rec["status"], want)
		}
	}
}

func TestDomains_ListAndDelete(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"example.com","region":"eu-west-1"}`)
	id := d["id"].(string)

	_, page := do(t, s, http.MethodGet, "domains", nil, "")
	items := page["data"].([]any)
	if len(items) != 1 {
		t.Fatalf("list = %v", page)
	}
	item := items[0].(map[string]any)
	if item["region"] != "eu-west-1" || item["records"] != nil || item["capabilities"] == nil {
		t.Errorf("list item = %v, want region and capabilities but no records", item)
	}

	resp, body := do(t, s, http.MethodDelete, "domains/"+id, nil, "")
	if resp.StatusCode != http.StatusOK || body["deleted"] != true {
		t.Errorf("delete: %d %v", resp.StatusCode, body)
	}
	for _, m := range []string{http.MethodGet, http.MethodDelete, http.MethodPatch} {
		if resp, _ := do(t, s, m, "domains/"+id, nil, "{}"); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s after delete: %d, want 404", m, resp.StatusCode)
		}
	}
}

func TestDomains_CreateValidates(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	for _, body := range []string{
		`{}`,
		`{"name":"example.com","region":"mars-1"}`,
		`{"name":"example.com","capabilities":{"sending":"disabled","receiving":"disabled"}}`,
		`{"name":"example.com","tls":"sometimes"}`,
	} {
		if resp, got := do(t, s, http.MethodPost, "domains", nil, body); resp.StatusCode != http.StatusUnprocessableEntity || got["name"] != "validation_error" {
			t.Errorf("%s: %d %v, want 422 validation_error", body, resp.StatusCode, got)
		}
	}
}

func TestDomains_TrackingCAAAndOmittedRecords(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	s.EmitTrackingCAA(true)
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"example.com","tracking_subdomain":"links"}`)
	if got, want := recordKinds(t, d), []string{"SPF/MX", "SPF/TXT", "DKIM/TXT", "Tracking/CNAME", "TrackingCAA/CAA"}; !equalStrings(got, want) {
		t.Fatalf("with EmitTrackingCAA: records = %v, want %v", got, want)
	}
	if caa := d["records"].([]any)[4].(map[string]any); caa["status"] != "pending" {
		t.Errorf("TrackingCAA status = %v, want pending (advisory)", caa["status"])
	}
	id := d["id"].(string)
	s.EmitTrackingCAA(false)
	if !s.OmitDomainRecords(id, "DKIM") || s.OmitDomainRecords("missing", "DKIM") {
		t.Fatal("OmitDomainRecords should report whether the domain exists")
	}
	_, got := do(t, s, http.MethodGet, "domains/"+id, nil, "")
	if kinds, want := recordKinds(t, got), []string{"SPF/MX", "SPF/TXT", "Tracking/CNAME"}; !equalStrings(kinds, want) {
		t.Errorf("after OmitDomainRecords(DKIM): records = %v, want %v", kinds, want)
	}
}

func TestDomains_OmitDomainTracking(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"example.com","open_tracking":true}`)
	id := d["id"].(string)
	if !s.OmitDomainTracking(id) || s.OmitDomainTracking("missing") {
		t.Fatal("OmitDomainTracking should report whether the domain exists")
	}
	_, got := do(t, s, http.MethodGet, "domains/"+id, nil, "")
	for _, k := range []string{"open_tracking", "click_tracking"} {
		if _, ok := got[k]; ok {
			t.Errorf("GET returned %s after OmitDomainTracking: %v", k, got)
		}
	}
	if got["status"] == nil || got["records"] == nil {
		t.Errorf("GET = %v, want the rest of the domain", got)
	}
	_, list := do(t, s, http.MethodGet, "domains", nil, "")
	item := list["data"].([]any)[0].(map[string]any)
	for _, k := range []string{"open_tracking", "click_tracking"} {
		if _, ok := item[k]; ok {
			t.Errorf("list item has %s after OmitDomainTracking: %v", k, item)
		}
	}
}

func TestDomains_StallDomainVerificationKeepsPending(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	s.StallDomainVerification("Stalled.Example.com")
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"stalled.example.com"}`)
	id := d["id"].(string)
	do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, "")
	for i := range 3 {
		_, got := do(t, s, http.MethodGet, "domains/"+id, nil, "")
		if got["status"] != "pending" {
			t.Errorf("GET %d: status %v, want pending", i+1, got["status"])
		}
	}
}

func TestDomains_FailDomainVerificationUntil(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	s.FailDomainVerificationUntil("Slow.Example.com", 3)
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"slow.example.com"}`)
	id := d["id"].(string)
	// Each verify request is checked once: pending on the next GET, then the
	// outcome. Only the third verify request finds the records.
	for call, want := range []string{"failed", "failed", "verified"} {
		do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, "")
		for i, status := range []string{"pending", want, want} {
			_, got := do(t, s, http.MethodGet, "domains/"+id, nil, "")
			if got["status"] != status {
				t.Errorf("verify %d, GET %d: status %v, want %s", call+1, i+1, got["status"], status)
			}
			if rec := got["records"].([]any)[0].(map[string]any); rec["status"] != status {
				t.Errorf("verify %d, GET %d: record status %v, want %s", call+1, i+1, rec["status"], status)
			}
		}
	}
}

func TestDomains_EnableForge(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"example.com"}`)
	id := d["id"].(string)

	if resp, body := do(t, s, http.MethodPost, "domains/"+id+"/forge", nil, `{"custom_return_path":"send"}`); resp.StatusCode != http.StatusUnprocessableEntity || body["name"] != "return_path_unavailable" {
		t.Errorf("forge at the current return path: %d %v, want 422 return_path_unavailable", resp.StatusCode, body)
	}
	if resp, body := do(t, s, http.MethodPost, "domains/"+id+"/forge", nil, `{"custom_return_path":"-bad"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("forge with an invalid label: %d %v, want 422", resp.StatusCode, body)
	}
	resp, got := do(t, s, http.MethodPost, "domains/"+id+"/forge", nil, `{"custom_return_path":"Bounces"}`)
	if resp.StatusCode != http.StatusOK || got["object"] != "domain" || got["id"] != id {
		t.Fatalf("forge: %d %v, want the full domain", resp.StatusCode, got)
	}
	if kinds, want := recordKinds(t, got), []string{"SPF/MX", "SPF/TXT", "DKIM/TXT", "SPF/CNAME"}; !equalStrings(kinds, want) {
		t.Errorf("records after forge = %v, want %v", kinds, want)
	}
	if rec := got["records"].([]any)[3].(map[string]any); rec["name"] != "bounces" || rec["status"] != "pending" {
		t.Errorf("forge record = %v, want name bounces, pending", rec)
	}
	// Enabling again returns the current state; the label cannot change.
	_, again := do(t, s, http.MethodPost, "domains/"+id+"/forge", nil, `{"custom_return_path":"other"}`)
	if rec := again["records"].([]any)[3].(map[string]any); rec["name"] != "bounces" {
		t.Errorf("forge record after a second enable = %v, want name bounces", rec)
	}
	if resp, _ := do(t, s, http.MethodPost, "domains/nope/forge", nil, `{}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("forge on a missing domain: %d, want 404", resp.StatusCode)
	}
}

func TestDomains_VerifyForgeScope(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"example.com","capabilities":{"sending":"enabled","receiving":"enabled"}}`)
	id := d["id"].(string)
	statuses := func() (domain string, byKind map[string]any) {
		_, got := do(t, s, http.MethodGet, "domains/"+id, nil, "")
		byKind = map[string]any{}
		for _, r := range got["records"].([]any) {
			rec := r.(map[string]any)
			byKind[rec["record"].(string)+"/"+rec["type"].(string)] = rec["status"]
		}
		return got["status"].(string), byKind
	}

	if resp, body := do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, `{"scope":["forge"]}`); resp.StatusCode != http.StatusConflict || body["name"] != "forge_not_enabled" {
		t.Errorf("forge scope without Forge: %d %v, want 409 forge_not_enabled", resp.StatusCode, body)
	}
	if resp, body := do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, `{"scope":["dkim"]}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("unknown scope: %d %v, want 422", resp.StatusCode, body)
	}

	// Verify everything, then enable Forge: its records start pending and
	// the domain is partially verified.
	do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, "")
	statuses()
	do(t, s, http.MethodPost, "domains/"+id+"/forge", nil, `{}`)
	for i := range 2 {
		// Only a verify request checks them, however often the domain is read.
		status, recs := statuses()
		if status != "partially_verified" || recs["SPF/CNAME"] != "pending" || recs["Receiving/MX"] != "pending" || recs["DKIM/TXT"] != "verified" {
			t.Errorf("GET %d after enabling Forge: status %s, records %v", i+1, status, recs)
		}
	}

	// The Forge scope checks only the Forge records; the others keep their
	// status, and once the Forge records are verified so is the domain.
	if resp, body := do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, `{"scope":["forge"]}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("forge scope: %d %v", resp.StatusCode, body)
	}
	status, recs := statuses()
	if status != "partially_verified" || recs["SPF/CNAME"] != "pending" || recs["Receiving/MX"] != "pending" || recs["SPF/TXT"] != "verified" {
		t.Errorf("first GET after a forge-scoped verify: status %s, records %v", status, recs)
	}
	status, recs = statuses()
	if status != "verified" || recs["SPF/CNAME"] != "verified" || recs["Receiving/MX"] != "verified" || recs["DKIM/TXT"] != "verified" {
		t.Errorf("second GET after a forge-scoped verify: status %s, records %v", status, recs)
	}
	_, list := do(t, s, http.MethodGet, "domains", nil, "")
	if item := list["data"].([]any)[0].(map[string]any); item["status"] != "verified" {
		t.Errorf("listed status %v, want verified", item["status"])
	}
}

// TestDomains_ForgeScopeKeepsOtherRecords checks that a forge-scoped verify
// that fails leaves the other records verified, and that a domain that was
// not verified when Forge was enabled keeps its status.
func TestDomains_ForgeScopeKeepsOtherRecords(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, d := do(t, s, http.MethodPost, "domains", nil, `{"name":"keep.example.com"}`)
	id := d["id"].(string)
	get := func() map[string]any {
		_, got := do(t, s, http.MethodGet, "domains/"+id, nil, "")
		return got
	}
	recordStatus := func(got map[string]any, kind string) any {
		for _, r := range got["records"].([]any) {
			rec := r.(map[string]any)
			if rec["record"].(string)+"/"+rec["type"].(string) == kind {
				return rec["status"]
			}
		}
		return nil
	}

	do(t, s, http.MethodPost, "domains/"+id+"/forge", nil, `{}`)
	if got := get(); got["status"] != "not_started" || recordStatus(got, "SPF/CNAME") != "pending" {
		t.Errorf("Forge on an unverified domain: status %v, CNAME %v", got["status"], recordStatus(got, "SPF/CNAME"))
	}
	do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, "")
	get()
	if got := get(); got["status"] != "verified" || recordStatus(got, "SPF/CNAME") != "verified" {
		t.Fatalf("after a full verify: status %v, CNAME %v", got["status"], recordStatus(got, "SPF/CNAME"))
	}

	s.FailDomainVerificationUntil("keep.example.com", 3)
	do(t, s, http.MethodPost, "domains/"+id+"/verify", nil, `{"scope":["forge"]}`)
	get()
	got := get()
	if got["status"] != "partially_verified" || recordStatus(got, "SPF/CNAME") != "failed" ||
		recordStatus(got, "DKIM/TXT") != "verified" || recordStatus(got, "SPF/MX") != "verified" {
		t.Errorf("after a failed forge-scoped verify: %v", got)
	}
}

func TestDomains_Claim(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	resp, claim := do(t, s, http.MethodPost, "domains/claim", nil, `{"name":"Claimed.Example.com","region":"eu-west-1"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("claim: %d %v", resp.StatusCode, claim)
	}
	if claim["object"] != "domain_claim" || claim["name"] != "claimed.example.com" || claim["status"] != "pending" || claim["region"] != "eu-west-1" {
		t.Errorf("claim = %v", claim)
	}
	if rec, _ := claim["record"].(map[string]any); rec["type"] != "TXT" || rec["name"] != "claimed.example.com" {
		t.Errorf("claim record = %v, want a TXT at the domain", claim["record"])
	}
	domainID := claim["domain_id"].(string)
	if resp, d := do(t, s, http.MethodGet, "domains/"+domainID, nil, ""); resp.StatusCode != http.StatusOK || d["name"] != "claimed.example.com" {
		t.Errorf("placeholder domain: %d %v", resp.StatusCode, d)
	}

	_, verified := do(t, s, http.MethodPost, "domains/"+domainID+"/claim/verify", nil, "")
	if verified["status"] != "pending" || verified["verify_requested"] != nil {
		t.Errorf("claim verify = %v, want pending without bookkeeping fields", verified)
	}
	for i, want := range []string{"pending", "completed"} {
		_, got := do(t, s, http.MethodGet, "domains/"+domainID+"/claim", nil, "")
		if got["status"] != want {
			t.Errorf("GET claim %d: status %v, want %s", i+1, got["status"], want)
		}
		if got["id"] != claim["id"] || got["domain_id"] != domainID || got["claim_id"] != nil {
			t.Errorf("GET claim %d: id %v, domain_id %v, want the claim's id %v and domain_id %s", i+1, got["id"], got["domain_id"], claim["id"], domainID)
		}
	}
	if resp, _ := do(t, s, http.MethodPost, "domains/nope/claim/verify", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("verify of a missing claim: %d, want 404", resp.StatusCode)
	}
}
