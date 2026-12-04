package fakeresend

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// DomainsCollection holds domains.
const DomainsCollection = "domains"

var domainRegions = []string{"us-east-1", "eu-west-1", "sa-east-1", "ap-northeast-1"}

// domainBody is the JSON body of POST and PATCH /domains. Pointers tell
// absent from zero.
type domainBody struct {
	Name              *string            `json:"name"`
	Region            *string            `json:"region"`
	CustomReturnPath  *string            `json:"custom_return_path"`
	TrackingSubdomain *string            `json:"tracking_subdomain"`
	OpenTracking      *bool              `json:"open_tracking"`
	ClickTracking     *bool              `json:"click_tracking"`
	Tls               *string            `json:"tls"`
	Capabilities      *map[string]string `json:"capabilities"`
}

// registerDomains serves the domain endpoints. Stored domains keep every
// setting, including ones the API never returns (tls, custom_return_path).
// Responses take the SDK's CreateDomainResponse, Domain and list item shapes,
// with DNS records derived from the settings:
//
//   - sending: SPF MX and TXT at the return path, DKIM TXT at
//     resend._domainkey;
//   - receiving: a Receiving MX at the domain;
//   - tracking_subdomain: a Tracking CNAME there.
//
// Names are lower-cased. A new domain is not_started; POST .../verify makes
// it pending for one GET, then verified (see StallDomainVerification and
// FailDomainVerificationUntil). DNS is checked only after a verify request,
// as Resend's docs imply; whether Resend re-checks on its own is unconfirmed.
//
// Forge: see enableForge. Claims: see registerDomainClaims.
func registerDomains(s *Server) {
	s.Handle(http.MethodPost, "/domains", createDomain)
	s.Handle(http.MethodGet, "/domains", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, d := range s.Collection(DomainsCollection).List() {
			items = append(items, domainListItem(d))
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/domains/{id}", getDomain)
	s.Handle(http.MethodPatch, "/domains/{id}", updateDomain)
	s.Handle(http.MethodDelete, "/domains/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if !s.Collection(DomainsCollection).Delete(id) {
			domainNotFound(w)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "domain", "id": id, "deleted": true})
	})
	s.Handle(http.MethodPost, "/domains/{id}/verify", verifyDomain)
	s.Handle(http.MethodPost, "/domains/{id}/forge", enableForge)
	registerDomainClaims(s)
}

// verifyDomain serves POST /domains/{id}/verify. The body is optional (the
// SDK sends none without a scope). Without a scope, the domain and every
// record go pending. With scope ["forge"], only the Forge records (see
// enableForge) are checked and every other record keeps its status, as
// Resend documents; Forge must be enabled, or it answers 409
// forge_not_enabled. An unknown scope is a 422 and an empty one checks
// everything (both assumed; the docs list only "forge").
func verifyDomain(w http.ResponseWriter, r *http.Request, s *Server) {
	c := s.Collection(DomainsCollection)
	id := r.PathValue("id")
	d, ok := c.Get(id)
	if !ok {
		domainNotFound(w)
		return
	}
	var b struct {
		Scope []string `json:"scope"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil && !errors.Is(err, io.EOF) {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	for _, sc := range b.Scope {
		if sc != "forge" {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error",
				"The `scope` field must contain only `forge`.")
			return
		}
	}
	forgeOnly := len(b.Scope) > 0
	if forgeOnly && !forgeEnabled(d) {
		WriteError(w, http.StatusConflict, "forge_not_enabled", "Forge is not enabled on this domain.")
		return
	}
	calls, _ := d["verify_calls"].(int)
	calls++
	d["verify_calls"] = calls
	d["verify_fails"] = calls < s.verifySucceedsOn(d["name"].(string))
	if !forgeOnly {
		d["status"] = "pending"
	}
	if forgeEnabled(d) {
		d["forge_status"] = "pending"
		d["forge_checking"] = true
	}
	c.Put(id, d)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "domain", "id": id})
}

func createDomain(w http.ResponseWriter, r *http.Request, s *Server) {
	var b domainBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	d, e := newDomain(b)
	if e != nil {
		e.Write(w)
		return
	}
	id := s.Collection(DomainsCollection).Create(d)
	d["id"] = id
	resp := map[string]any{
		"id":             id,
		"name":           d["name"],
		"created_at":     d["created_at"],
		"status":         domainStatus(d),
		"records":        domainRecords(d, s.trackingCAA()),
		"region":         d["region"],
		"dnsProvider":    "Unidentified",
		"open_tracking":  d["open_tracking"],
		"click_tracking": d["click_tracking"],
		"capabilities":   d["capabilities"],
	}
	if ts := d["tracking_subdomain"].(string); ts != "" {
		resp["tracking_subdomain"] = ts
	}
	WriteJSON(w, http.StatusOK, resp)
}

// newDomain validates a create body and returns the domain with API defaults.
func newDomain(b domainBody) (map[string]any, *Error) {
	if b.Name == nil || !strings.Contains(*b.Name, ".") {
		return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error",
			Message: "The `name` field must be a domain name."}
	}
	d := map[string]any{
		"name":               strings.ToLower(*b.Name),
		"region":             "us-east-1",
		"status":             "not_started",
		"created_at":         time.Now().UTC().Format("2006-01-02 15:04:05.000000+00"),
		"custom_return_path": "send",
		"tls":                "opportunistic",
		"open_tracking":      false,
		"click_tracking":     false,
		"tracking_subdomain": "",
		"capabilities":       map[string]any{"sending": "enabled", "receiving": "disabled"},
		"dkim_value":         "p=" + randomKey(),
	}
	if b.Region != nil {
		if !slices.Contains(domainRegions, *b.Region) {
			return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error",
				Message: "The `region` field must be one of " + strings.Join(domainRegions, ", ") + "."}
		}
		d["region"] = *b.Region
	}
	if b.CustomReturnPath != nil {
		d["custom_return_path"] = strings.ToLower(*b.CustomReturnPath)
	}
	if e := applyDomainSettings(d, b); e != nil {
		return nil, e
	}
	return d, nil
}

func getDomain(w http.ResponseWriter, r *http.Request, s *Server) {
	c := s.Collection(DomainsCollection)
	id := r.PathValue("id")
	d, ok := c.Get(id)
	if !ok {
		domainNotFound(w)
		return
	}
	resp := domainView(d, s.trackingCAA())
	if !s.verificationStalled(d["name"].(string)) {
		outcome := "verified"
		if d["verify_fails"] == true {
			outcome = "failed"
		}
		if d["status"] == "pending" {
			d["status"] = outcome
		}
		// The Forge records start pending when Forge is enabled, but only
		// a verify request checks them.
		if d["forge_checking"] == true {
			d["forge_status"] = outcome
			delete(d, "forge_checking")
		}
		c.Put(id, d)
	}
	WriteJSON(w, http.StatusOK, resp)
}

func updateDomain(w http.ResponseWriter, r *http.Request, s *Server) {
	c := s.Collection(DomainsCollection)
	id := r.PathValue("id")
	d, ok := c.Get(id)
	if !ok {
		domainNotFound(w)
		return
	}
	var b domainBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	if e := applyDomainSettings(d, b); e != nil {
		e.Write(w)
		return
	}
	c.Put(id, d)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "domain", "id": id})
}

// applyDomainSettings applies the settings create and update share.
func applyDomainSettings(d map[string]any, b domainBody) *Error {
	if b.Tls != nil {
		if *b.Tls != "opportunistic" && *b.Tls != "enforced" {
			return &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error",
				Message: "The `tls` field must be either `opportunistic` or `enforced`."}
		}
		d["tls"] = *b.Tls
	}
	if b.Capabilities != nil {
		caps := d["capabilities"].(map[string]any)
		for _, k := range []string{"sending", "receiving"} {
			v, ok := (*b.Capabilities)[k]
			if !ok {
				continue
			}
			if v != "enabled" && v != "disabled" {
				return &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error",
					Message: "Capabilities must be either `enabled` or `disabled`."}
			}
			caps[k] = v
		}
		if caps["sending"] == "disabled" && caps["receiving"] == "disabled" {
			return &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error",
				Message: "At least one capability must be enabled."}
		}
	}
	if b.OpenTracking != nil {
		d["open_tracking"] = *b.OpenTracking
	}
	if b.ClickTracking != nil {
		d["click_tracking"] = *b.ClickTracking
	}
	if b.TrackingSubdomain != nil {
		// Resend's update-domain docs say tracking_subdomain "can only be
		// changed after it has been specified, never removed". The fake
		// assumes an empty value is rejected with a 422; to be confirmed
		// against the real API.
		if *b.TrackingSubdomain == "" && d["tracking_subdomain"] != "" {
			return &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error",
				Message: "The `tracking_subdomain` field can be changed but not removed."}
		}
		d["tracking_subdomain"] = strings.ToLower(*b.TrackingSubdomain)
	}
	return nil
}

// domainView is the GET /domains/{id} response (the SDK's Domain).
func domainView(d map[string]any, trackingCAA bool) map[string]any {
	v := domainListItem(d)
	v["object"] = "domain"
	v["records"] = domainRecords(d, trackingCAA)
	if ts := d["tracking_subdomain"].(string); ts != "" {
		v["tracking_subdomain"] = ts
	}
	if d["omit_tracking"] == true {
		delete(v, "open_tracking")
		delete(v, "click_tracking")
	}
	return v
}

// domainListItem is one item of GET /domains: no records and no
// tracking_subdomain.
func domainListItem(d map[string]any) map[string]any {
	v := map[string]any{
		"id":             d["id"],
		"name":           d["name"],
		"status":         domainStatus(d),
		"created_at":     d["created_at"],
		"region":         d["region"],
		"open_tracking":  d["open_tracking"],
		"click_tracking": d["click_tracking"],
		"capabilities":   d["capabilities"],
	}
	if d["omit_tracking"] == true {
		delete(v, "open_tracking")
		delete(v, "click_tracking")
	}
	return v
}

// domainStatus is the domain's status: the stored "status", which is also
// every non-Forge record's, recomputed from the Forge records once Forge is
// enabled. A verified domain is partially_verified while a Forge record is
// not verified, as Resend's enable-forge example shows, and verified again
// once they all are. That it returns to verified is an assumption (Resend
// does not document it), to be checked against the real API, as is keeping
// the status of a domain that was not verified when Forge was enabled.
func domainStatus(d map[string]any) string {
	status := d["status"].(string)
	if status == "verified" && forgeEnabled(d) && d["forge_status"] != "verified" {
		return "partially_verified"
	}
	return status
}

// domainRecords derives a domain's DNS records, each with the domain's
// stored status, except the Forge records (see enableForge). trackingCAA adds a TrackingCAA record; kinds in "omit_records" (see
// OmitDomainRecords) are left out.
func domainRecords(d map[string]any, trackingCAA bool) []any {
	status := d["status"].(string)
	region := d["region"].(string)
	returnPath := d["custom_return_path"].(string)
	caps := d["capabilities"].(map[string]any)
	rec := func(kind, name, typ, value string, priority int) map[string]any {
		m := map[string]any{"record": kind, "name": name, "type": typ, "ttl": "Auto", "status": status, "value": value}
		if priority > 0 {
			m["priority"] = priority
		}
		return m
	}
	var out []any
	if caps["sending"] == "enabled" {
		out = append(out,
			rec("SPF", returnPath, "MX", "feedback-smtp."+region+".amazonses.com", 10),
			rec("SPF", returnPath, "TXT", `"v=spf1 include:amazonses.com ~all"`, 0),
			rec("DKIM", "resend._domainkey", "TXT", d["dkim_value"].(string), 0),
		)
	}
	if caps["receiving"] == "enabled" {
		if forgeEnabled(d) {
			mx := rec("Receiving", d["name"].(string), "MX", "inbound."+region+".resend-dns.com", 10)
			mx["status"] = d["forge_status"]
			out = append(out, mx)
		} else {
			out = append(out, rec("Receiving", d["name"].(string), "MX", "inbound-smtp."+region+".amazonaws.com", 10))
		}
	}
	if ts := d["tracking_subdomain"].(string); ts != "" {
		out = append(out, rec("Tracking", ts, "CNAME", "links1.resend-dns.com", 0))
		if trackingCAA {
			// Advisory: its status stays pending however verification goes.
			caa := rec("TrackingCAA", ts, "CAA", `0 issue "amazon.com"`, 0)
			caa["status"] = "pending"
			out = append(out, caa)
		}
	}
	if fp, _ := d["forge_return_path"].(string); fp != "" && caps["sending"] == "enabled" {
		cname := rec("SPF", fp, "CNAME", "forge."+region+".resend-dns.com", 0)
		cname["status"] = d["forge_status"]
		out = append(out, cname)
	}
	omit, _ := d["omit_records"].([]any)
	return slices.DeleteFunc(out, func(r any) bool {
		return slices.Contains(omit, r.(map[string]any)["record"])
	})
}

// EmitTrackingCAA makes domains with a tracking subdomain also return an
// advisory TrackingCAA record, as Resend may, whose status stays pending, so
// tests can check nothing waits for it. Off by default.
func (s *Server) EmitTrackingCAA(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.domainTrackingCAA = on
}

func (s *Server) trackingCAA() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.domainTrackingCAA
}

// OmitDomainTracking makes GETs leave out open_tracking and click_tracking for
// the domain, as Resend has been seen to do. It reports whether it exists.
func (s *Server) OmitDomainTracking(id string) bool {
	c := s.Collection(DomainsCollection)
	d, ok := c.Get(id)
	if !ok {
		return false
	}
	d["omit_tracking"] = true
	c.Put(id, d)
	return true
}

// OmitDomainRecords makes the domain leave out records of the given kinds
// ("DKIM", "SPF", ...), as if the API's record set changed. It reports whether
// the domain exists.
func (s *Server) OmitDomainRecords(id string, kinds ...string) bool {
	c := s.Collection(DomainsCollection)
	d, ok := c.Get(id)
	if !ok {
		return false
	}
	omit := make([]any, len(kinds))
	for i, k := range kinds {
		omit[i] = k
	}
	d["omit_records"] = omit
	c.Put(id, d)
	return true
}

func domainNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Domain not found")
}

func randomKey() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // crypto/rand.Read never fails.
	return base64.StdEncoding.EncodeToString(b)
}

// forgeLabel is a valid Forge return-path label: starts with a letter, ends
// alphanumeric, hyphens allowed between, at most 63 characters.
var forgeLabel = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// enableForge serves POST /domains/{id}/forge, returning the full domain (as
// DomainForge.Enable expects). It adds an SPF CNAME at the Forge return path
// (custom_return_path lower-cased, default "forge"), which must be valid and
// differ from the current return path (return_path_unavailable). Repeat calls
// return the current state and ignore the body, as the API does. Forge
// cannot be disabled.
//
// The Forge records are that CNAME and, on a receiving domain, the Receiving
// MX, which gets a new value. As Resend documents, they start pending and a
// verified domain becomes partially_verified (see domainStatus); the other
// records keep their status. The Forge records have their own status
// ("forge_status"), which only a verify request moves, as it does the
// domain's: to the outcome on the next GET. That the moved Receiving MX is
// one of the records a forge-scoped verify checks is an assumption: the
// verify docs say "only the Forge record is checked", and the enable-forge
// docs say the MX gets a new value with status pending.
func enableForge(w http.ResponseWriter, r *http.Request, s *Server) {
	c := s.Collection(DomainsCollection)
	id := r.PathValue("id")
	d, ok := c.Get(id)
	if !ok {
		domainNotFound(w)
		return
	}
	if fp, _ := d["forge_return_path"].(string); fp != "" {
		WriteJSON(w, http.StatusOK, domainView(d, s.trackingCAA()))
		return
	}
	var b struct {
		CustomReturnPath *string `json:"custom_return_path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	label := "forge"
	if b.CustomReturnPath != nil {
		label = strings.ToLower(*b.CustomReturnPath)
		if !forgeLabel.MatchString(label) {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error",
				"The `custom_return_path` field must be a valid DNS label.")
			return
		}
	}
	if label == d["custom_return_path"] {
		WriteError(w, http.StatusUnprocessableEntity, "return_path_unavailable",
			"The return path is already in use.")
		return
	}
	d["forge_return_path"] = label
	d["forge_status"] = "pending"
	c.Put(id, d)
	WriteJSON(w, http.StatusOK, domainView(d, s.trackingCAA()))
}

// forgeEnabled reports whether Forge was enabled on the stored domain.
func forgeEnabled(d map[string]any) bool {
	fp, _ := d["forge_return_path"].(string)
	return fp != ""
}

// DomainClaimsCollection holds domain claims, keyed by placeholder domain ID.
const DomainClaimsCollection = "domain_claims"

// registerDomainClaims serves domain claims. With a single team, any name can
// be claimed: POST /domains/claim creates a placeholder domain (listed in GET
// /domains) and a pending claim with a TXT ownership record (the SDK's
// DomainClaim). POST .../claim/verify answers still pending; the next GET
// .../claim reports completed.
func registerDomainClaims(s *Server) {
	s.Handle(http.MethodPost, "/domains/claim", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var b domainBody
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
			return
		}
		d, e := newDomain(b)
		if e != nil {
			e.Write(w)
			return
		}
		domainID := s.Collection(DomainsCollection).Create(d)
		d["id"] = domainID
		now := time.Now().UTC()
		claim := map[string]any{
			"object":    "domain_claim",
			"claim_id":  NewID(),
			"name":      d["name"],
			"status":    "pending",
			"domain_id": domainID,
			"region":    d["region"],
			"record": map[string]any{
				"type":  "TXT",
				"name":  d["name"],
				"value": "resend-domain-verification=" + randomHex(16),
				"ttl":   "Auto",
			},
			"blocked_reason": nil,
			"failure_reason": nil,
			"created_at":     now.Format("2006-01-02 15:04:05.000000+00"),
			"expires_at":     now.Add(7 * 24 * time.Hour).Format("2006-01-02 15:04:05.000000+00"),
		}
		s.Collection(DomainClaimsCollection).Put(domainID, claim)
		WriteJSON(w, http.StatusCreated, claimView(claim))
	})
	s.Handle(http.MethodGet, "/domains/{id}/claim", func(w http.ResponseWriter, r *http.Request, s *Server) {
		c := s.Collection(DomainClaimsCollection)
		id := r.PathValue("id")
		claim, ok := c.Get(id)
		if !ok {
			WriteError(w, http.StatusNotFound, "not_found", "Domain claim not found")
			return
		}
		resp := claimView(claim)
		if claim["verify_requested"] == true && claim["status"] == "pending" {
			claim["status"] = "completed"
			c.Put(id, claim)
		}
		WriteJSON(w, http.StatusOK, resp)
	})
	s.Handle(http.MethodPost, "/domains/{id}/claim/verify", func(w http.ResponseWriter, r *http.Request, s *Server) {
		c := s.Collection(DomainClaimsCollection)
		id := r.PathValue("id")
		claim, ok := c.Get(id)
		if !ok {
			WriteError(w, http.StatusNotFound, "not_found", "Domain claim not found")
			return
		}
		claim["verify_requested"] = true
		c.Put(id, claim)
		WriteJSON(w, http.StatusOK, claimView(claim))
	})
}

// claimView is a stored claim without the fake's bookkeeping. The collection
// keys claims by placeholder domain ID and sets "id" to it, so the claim's own
// ID is stored as "claim_id".
func claimView(claim map[string]any) map[string]any {
	v := maps.Clone(claim)
	v["id"] = v["claim_id"]
	delete(v, "claim_id")
	delete(v, "verify_requested")
	return v
}

// StallDomainVerification keeps the named domain (any case, even if created
// later) pending after verify, with pending records. Use a fresh name per
// test.
func (s *Server) StallDomainVerification(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.domainStalled == nil {
		s.domainStalled = map[string]bool{}
	}
	s.domainStalled[strings.ToLower(name)] = true
}

func (s *Server) verificationStalled(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.domainStalled[name]
}

// FailDomainVerificationUntil makes the named domain (any case, even if
// created later) fail verification before the verifyCall-th verify request:
// each earlier one leaves it pending for one GET, then failed, as if DNS had
// not propagated.
func (s *Server) FailDomainVerificationUntil(name string, verifyCall int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.domainFailUntil == nil {
		s.domainFailUntil = map[string]int{}
	}
	s.domainFailUntil[strings.ToLower(name)] = verifyCall
}

// verifySucceedsOn returns which verify request first succeeds for the
// domain: 1 unless FailDomainVerificationUntil says otherwise.
func (s *Server) verifySucceedsOn(name string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.domainFailUntil[name]; ok {
		return n
	}
	return 1
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand.Read never fails.
	return hex.EncodeToString(b)
}
