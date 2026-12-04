package fakeresend

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Collections of contacts and their associations. Membership and
// subscription records are keyed "<contact id>/<segment or topic id>".
const (
	ContactsCollection           = "contacts"
	ContactSegmentsCollection    = "contact-segments"
	ContactTopicsCollection      = "contact-topics"
	ContactImportsCollection     = "contact-imports"
	contactImportPollsToComplete = 2
)

// MembershipID is the id of a record in ContactSegmentsCollection or
// ContactTopicsCollection.
func MembershipID(contactID, otherID string) string { return membershipID(contactID, otherID) }

func membershipID(contactID, otherID string) string { return contactID + "/" + otherID }

// contactBody is the JSON body of POST and PATCH /contacts. Fields are raw to
// tell absent, null and set apart.
type contactBody struct {
	Email        *string                    `json:"email"`
	FirstName    json.RawMessage            `json:"first_name"`
	LastName     json.RawMessage            `json:"last_name"`
	Unsubscribed *bool                      `json:"unsubscribed"`
	Properties   map[string]json.RawMessage `json:"properties"`
	Segments     []struct {
		ID string `json:"id"`
	} `json:"segments"`
	Topics []topicSubscription `json:"topics"`
}

type topicSubscription struct {
	ID           string `json:"id"`
	Subscription string `json:"subscription"`
}

// registerContacts serves the contact endpoints, modelling the real API:
//
//   - contacts are addressed by id or email; emails are lower-cased and
//     unique (409);
//   - POST /contacts takes email, first_name, last_name, unsubscribed,
//     properties, segments and topics, and returns {object, id};
//   - properties must exist and match their type (422); GET returns set ones
//     as {key: {value, type}}; list items carry none;
//   - PATCH changes present fields: null clears first_name, last_name or a
//     property, and email changes the address (409 if another contact has
//     it). Assumption, unconfirmed against the real API: the API reference
//     lists no email for PATCH, but the SDK's UpdateContactRequest has one,
//     so the fake assumes Resend updates it;
//   - deleting a contact removes its memberships and subscriptions;
//   - POST/DELETE /contacts/{id}/segments/{segment_id} add and remove a
//     membership; GET /contacts/{id}/segments lists them;
//   - GET /contacts/{id}/topics lists subscribed topics; PATCH sets them
//     (an array of {id, subscription}, as the SDKs send, or {"topics": [...]});
//   - POST /contacts/imports imports a multipart CSV at once but reports
//     queued, in_progress, then completed on successive GETs;
//   - GET /contacts/imports lists imports, optionally of one status.
func registerContacts(s *Server) {
	s.Handle(http.MethodPost, "/contacts", createContact)
	s.Handle(http.MethodGet, "/contacts", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, c := range s.Collection(ContactsCollection).List() {
			items = append(items, contactListItem(c))
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/contacts/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		_, c, ok := findContact(s, r.PathValue("id"))
		if !ok {
			contactNotFound(w)
			return
		}
		WriteJSON(w, http.StatusOK, contactJSON(s, c))
	})
	s.Handle(http.MethodPatch, "/contacts/{id}", updateContact)
	s.Handle(http.MethodDelete, "/contacts/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id, _, ok := findContact(s, r.PathValue("id"))
		if !ok {
			contactNotFound(w)
			return
		}
		s.Collection(ContactsCollection).Delete(id)
		ofContact := func(m map[string]any) bool { return m["contact_id"] == id }
		deleteMemberships(s, ContactSegmentsCollection, ofContact)
		deleteMemberships(s, ContactTopicsCollection, ofContact)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "contact", "id": id, "deleted": true})
	})

	s.Handle(http.MethodPost, "/contacts/{id}/segments/{segment_id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		cid, sid, ok := contactAndSegment(w, r, s)
		if !ok {
			return
		}
		mid := membershipID(cid, sid)
		if _, exists := s.Collection(ContactSegmentsCollection).Get(mid); !exists {
			s.Collection(ContactSegmentsCollection).Put(mid, map[string]any{
				"contact_id": cid, "segment_id": sid, "created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
			})
		}
		WriteJSON(w, http.StatusOK, map[string]any{"id": sid})
	})
	s.Handle(http.MethodDelete, "/contacts/{id}/segments/{segment_id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		cid, sid, ok := contactAndSegment(w, r, s)
		if !ok {
			return
		}
		if !s.Collection(ContactSegmentsCollection).Delete(membershipID(cid, sid)) {
			WriteError(w, http.StatusNotFound, "not_found", "Contact is not in the segment")
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"id": sid, "deleted": true})
	})
	// One route serves GET /contacts/{id}/segments, GET /contacts/{id}/topics
	// and GET /contacts/imports/{id}: separate patterns would conflict.
	s.Handle(http.MethodGet, "/contacts/{id}/{sub}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		switch id, sub := r.PathValue("id"), r.PathValue("sub"); {
		case id == "imports":
			getContactImport(w, s, sub)
		case sub == "segments":
			listContactSegments(w, r, s, id)
		case sub == "topics":
			listContactTopics(w, r, s, id)
		default:
			WriteError(w, http.StatusNotFound, "not_found", "The requested endpoint does not exist.")
		}
	})
	s.Handle(http.MethodPatch, "/contacts/{id}/topics", updateContactTopics)
	s.Handle(http.MethodPost, "/contacts/imports", createContactImport)
	s.Handle(http.MethodGet, "/contacts/imports", listContactImports)
}

func contactNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Contact not found")
}

// findContact finds a contact by id or, for a value with an @, by email.
func findContact(s *Server, idOrEmail string) (string, map[string]any, bool) {
	c := s.Collection(ContactsCollection)
	if strings.Contains(idOrEmail, "@") {
		email := strings.ToLower(idOrEmail)
		return c.Find(func(o map[string]any) bool { return o["email"] == email })
	}
	o, ok := c.Get(idOrEmail)
	return idOrEmail, o, ok
}

// contactAndSegment resolves a membership route's contact and segment, or
// writes a 404.
func contactAndSegment(w http.ResponseWriter, r *http.Request, s *Server) (string, string, bool) {
	cid, _, ok := findContact(s, r.PathValue("id"))
	if !ok {
		contactNotFound(w)
		return "", "", false
	}
	sid := r.PathValue("segment_id")
	if _, ok := s.Collection(SegmentsCollection).Get(sid); !ok {
		segmentNotFound(w)
		return "", "", false
	}
	return cid, sid, true
}

// deleteMemberships removes matching records from a membership collection.
func deleteMemberships(s *Server, collection string, match func(map[string]any) bool) {
	c := s.Collection(collection)
	for _, m := range c.List() {
		if match(m) {
			c.Delete(m["id"].(string))
		}
	}
}

// contactListItem is a contact as list endpoints return it: no properties.
func contactListItem(c map[string]any) map[string]any {
	delete(c, "properties")
	c["object"] = "contact"
	return c
}

// ReturnPropertyFallbacks makes GET /contacts/{id} also return unset
// properties with their fallback (or null), in case the real API does, to
// check the provider ignores properties it does not manage.
func (s *Server) ReturnPropertyFallbacks(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.contactFallbacks = on
}

// StallContactImports keeps imports in_progress while on.
func (s *Server) StallContactImports(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.importsStalled = on
}

// contactJSON is a contact as GET returns it, with properties as
// {key: {value, type}}.
func contactJSON(s *Server, c map[string]any) map[string]any {
	props := map[string]any{}
	s.mu.Lock()
	fallbacks := s.contactFallbacks
	s.mu.Unlock()
	if fallbacks {
		for _, p := range s.Collection(ContactPropertiesCollection).List() {
			props[p["key"].(string)] = map[string]any{"value": p["fallback_value"], "type": p["type"]}
		}
	}
	stored, _ := c["properties"].(map[string]any)
	for k, v := range stored {
		typ := "string"
		if _, p, ok := findPropertyByKey(s, k); ok {
			typ, _ = p["type"].(string)
		}
		props[k] = map[string]any{"value": v, "type": typ}
	}
	c["properties"] = props
	c["object"] = "contact"
	return c
}

func findPropertyByKey(s *Server, key string) (string, map[string]any, bool) {
	return s.Collection(ContactPropertiesCollection).Find(func(p map[string]any) bool { return p["key"] == key })
}

// applyProperties merges validated properties into stored; null removes one.
func applyProperties(s *Server, stored map[string]any, props map[string]json.RawMessage) *Error {
	for k, raw := range props {
		_, p, ok := findPropertyByKey(s, k)
		if !ok {
			return validationError("Contact property `" + k + "` does not exist.")
		}
		v, e := fallbackFor(p["type"].(string), raw)
		if e != nil {
			return validationError("The value of property `" + k + "` must match its type `" + p["type"].(string) + "`.")
		}
		if v == nil {
			delete(stored, k)
			continue
		}
		stored[k] = v
	}
	return nil
}

// nameValue decodes a first_name or last_name: nil for null or "".
func nameValue(raw json.RawMessage) (any, *Error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, validationError("Names must be strings.")
	}
	if s == "" {
		return nil, nil
	}
	return s, nil
}

func validEmail(e string) bool {
	at := strings.Index(e, "@")
	return at > 0 && at < len(e)-1 && !strings.ContainsAny(e, " ,;")
}

func emailTaken(s *Server, email, except string) bool {
	_, _, taken := s.Collection(ContactsCollection).Find(func(o map[string]any) bool {
		return o["email"] == email && o["id"] != except
	})
	return taken
}

func createContact(w http.ResponseWriter, r *http.Request, s *Server) {
	var b contactBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Email == nil {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `email` field.")
		return
	}
	email := strings.ToLower(*b.Email)
	if !validEmail(email) {
		validationError("Invalid `email` field.").Write(w)
		return
	}
	if emailTaken(s, email, "") {
		WriteError(w, http.StatusConflict, "invalid_idempotent_request", "A contact with this email already exists.")
		return
	}
	first, e1 := nameValue(b.FirstName)
	last, e2 := nameValue(b.LastName)
	if e := firstError(e1, e2); e != nil {
		e.Write(w)
		return
	}
	props := map[string]any{}
	if e := applyProperties(s, props, b.Properties); e != nil {
		e.Write(w)
		return
	}
	for _, seg := range b.Segments {
		if _, ok := s.Collection(SegmentsCollection).Get(seg.ID); !ok {
			segmentNotFound(w)
			return
		}
	}
	if e := checkSubscriptions(s, b.Topics); e != nil {
		e.Write(w)
		return
	}
	unsubscribed := b.Unsubscribed != nil && *b.Unsubscribed
	id := s.Collection(ContactsCollection).Create(map[string]any{
		"email": email, "first_name": first, "last_name": last, "unsubscribed": unsubscribed,
		"properties": props, "created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
	})
	for _, seg := range b.Segments {
		s.Collection(ContactSegmentsCollection).Put(membershipID(id, seg.ID), map[string]any{
			"contact_id": id, "segment_id": seg.ID, "created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
		})
	}
	setSubscriptions(s, id, b.Topics)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "contact", "id": id})
}

func firstError(errs ...*Error) *Error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

func updateContact(w http.ResponseWriter, r *http.Request, s *Server) {
	id, c, ok := findContact(s, r.PathValue("id"))
	if !ok {
		contactNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var b contactBody
	if err != nil || json.Unmarshal(raw, &b) != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Email != nil {
		// Email updates are assumed to be supported (the SDK sends one);
		// unconfirmed against the real API.
		email := strings.ToLower(*b.Email)
		if !validEmail(email) {
			validationError("Invalid `email` field.").Write(w)
			return
		}
		if emailTaken(s, email, id) {
			WriteError(w, http.StatusConflict, "invalid_idempotent_request", "A contact with this email already exists.")
			return
		}
		c["email"] = email
	}
	for field, rawName := range map[string]json.RawMessage{"first_name": b.FirstName, "last_name": b.LastName} {
		if len(rawName) == 0 {
			continue
		}
		v, e := nameValue(rawName)
		if e != nil {
			e.Write(w)
			return
		}
		c[field] = v
	}
	if b.Unsubscribed != nil {
		c["unsubscribed"] = *b.Unsubscribed
	}
	props, _ := c["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	if e := applyProperties(s, props, b.Properties); e != nil {
		e.Write(w)
		return
	}
	c["properties"] = props
	s.Collection(ContactsCollection).Put(id, c)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "contact", "id": id})
}

func listContactSegments(w http.ResponseWriter, r *http.Request, s *Server, idOrEmail string) {
	cid, _, ok := findContact(s, idOrEmail)
	if !ok {
		contactNotFound(w)
		return
	}
	var items []map[string]any
	for _, m := range s.Collection(ContactSegmentsCollection).List() {
		if m["contact_id"] != cid {
			continue
		}
		seg, ok := s.Collection(SegmentsCollection).Get(m["segment_id"].(string))
		if !ok {
			continue
		}
		items = append(items, map[string]any{"id": seg["id"], "name": seg["name"], "created_at": m["created_at"]})
	}
	WriteList(w, r, items)
}

// listContactTopics lists the topics the contact has a subscription record
// for: those set at create, by PATCH .../topics or by an import. Assumption,
// unconfirmed against the real API: Resend's reference does not say whether
// topics the contact never set (still at their default_subscription), or
// private topics, are listed. The fake leaves out the unset ones and lists
// private ones like any other. If Resend instead omits topics whose
// subscription equals the default, resend_contact_topic_subscription.Read
// would drop such a resource from state and recreate it on every apply.
func listContactTopics(w http.ResponseWriter, r *http.Request, s *Server, idOrEmail string) {
	cid, _, ok := findContact(s, idOrEmail)
	if !ok {
		contactNotFound(w)
		return
	}
	var items []map[string]any
	for _, m := range s.Collection(ContactTopicsCollection).List() {
		if m["contact_id"] != cid {
			continue
		}
		t, ok := s.Collection(TopicsCollection).Get(m["topic_id"].(string))
		if !ok {
			continue
		}
		items = append(items, map[string]any{
			"id": t["id"], "name": t["name"], "description": t["description"], "subscription": m["subscription"],
		})
	}
	WriteList(w, r, items)
}

// checkSubscriptions validates topic subscriptions: the topics exist and each
// subscription is opt_in or opt_out.
func checkSubscriptions(s *Server, subs []topicSubscription) *Error {
	for _, t := range subs {
		if _, ok := s.Collection(TopicsCollection).Get(t.ID); !ok {
			return &Error{Status: http.StatusNotFound, Name: "not_found", Message: "Topic not found"}
		}
		if t.Subscription != "opt_in" && t.Subscription != "opt_out" {
			return validationError("The `subscription` field must be `opt_in` or `opt_out`.")
		}
	}
	return nil
}

func setSubscriptions(s *Server, contactID string, subs []topicSubscription) {
	for _, t := range subs {
		s.Collection(ContactTopicsCollection).Put(membershipID(contactID, t.ID), map[string]any{
			"contact_id": contactID, "topic_id": t.ID, "subscription": t.Subscription,
		})
	}
}

func updateContactTopics(w http.ResponseWriter, r *http.Request, s *Server) {
	cid, _, ok := findContact(s, r.PathValue("id"))
	if !ok {
		contactNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	var subs []topicSubscription
	if json.Unmarshal(raw, &subs) != nil {
		var wrapped struct {
			Topics []topicSubscription `json:"topics"`
		}
		if json.Unmarshal(raw, &wrapped) != nil {
			validationError("Invalid JSON body.").Write(w)
			return
		}
		subs = wrapped.Topics
	}
	if len(subs) == 0 {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `topics` field.")
		return
	}
	if e := checkSubscriptions(s, subs); e != nil {
		e.Write(w)
		return
	}
	setSubscriptions(s, cid, subs)
	WriteJSON(w, http.StatusOK, map[string]any{"id": cid})
}

// importColumns maps contact fields to CSV column names (default: the field
// names).
type importColumns struct {
	Email        string `json:"email"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Unsubscribed string `json:"unsubscribed"`
}

func createContactImport(w http.ResponseWriter, r *http.Request, s *Server) {
	if err := r.ParseMultipartForm(1 << 20); err != nil { //nolint:gosec // G120: test-only fake; requests come from the tests themselves
		validationError("The request must be multipart/form-data.").Write(w)
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `file` field.")
		return
	}
	data, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		validationError("The `file` field could not be read.").Write(w)
		return
	}

	cols := importColumns{Email: "email", FirstName: "first_name", LastName: "last_name", Unsubscribed: "unsubscribed"}
	if v := r.FormValue("column_map"); v != "" && json.Unmarshal([]byte(v), &cols) != nil {
		validationError("The `column_map` field must be a JSON object.").Write(w)
		return
	}
	onConflict := r.FormValue("on_conflict")
	if onConflict == "" {
		onConflict = "skip"
	}
	if onConflict != "skip" && onConflict != "upsert" {
		validationError("The `on_conflict` field must be `upsert` or `skip`.").Write(w)
		return
	}
	var segments []struct {
		ID string `json:"id"`
	}
	var topics []topicSubscription
	if v := r.FormValue("segments"); v != "" && json.Unmarshal([]byte(v), &segments) != nil {
		validationError("The `segments` field must be a JSON array.").Write(w)
		return
	}
	if v := r.FormValue("topics"); v != "" && json.Unmarshal([]byte(v), &topics) != nil {
		validationError("The `topics` field must be a JSON array.").Write(w)
		return
	}
	for _, seg := range segments {
		if _, ok := s.Collection(SegmentsCollection).Get(seg.ID); !ok {
			segmentNotFound(w)
			return
		}
	}
	if e := checkSubscriptions(s, topics); e != nil {
		e.Write(w)
		return
	}
	rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil || len(rows) == 0 {
		validationError("The file must be a CSV file with a header row.").Write(w)
		return
	}
	index := map[string]int{}
	for i, h := range rows[0] {
		index[strings.TrimSpace(h)] = i
	}
	if _, ok := index[cols.Email]; !ok {
		validationError("The CSV file has no `" + cols.Email + "` column.").Write(w)
		return
	}
	cell := func(row []string, col string) string {
		if i, ok := index[col]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}

	counts := map[string]any{"total": 0, "created": 0, "updated": 0, "skipped": 0, "failed": 0}
	bump := func(k string) { counts[k] = counts[k].(int) + 1 }
	now := time.Now().UTC().Format("2006-01-02 15:04:05.999999-07")
	for _, row := range rows[1:] {
		bump("total")
		email := strings.ToLower(cell(row, cols.Email))
		if !validEmail(email) {
			bump("failed")
			continue
		}
		fields := map[string]any{}
		for field, col := range map[string]string{"first_name": cols.FirstName, "last_name": cols.LastName} {
			if v := cell(row, col); v != "" {
				fields[field] = v
			}
		}
		if v := cell(row, cols.Unsubscribed); v != "" {
			fields["unsubscribed"] = strings.EqualFold(v, "true")
		}
		id, c, exists := findContact(s, email)
		switch {
		case exists && onConflict == "skip":
			bump("skipped")
			continue
		case exists:
			for k, v := range fields {
				c[k] = v
			}
			s.Collection(ContactsCollection).Put(id, c)
			bump("updated")
		default:
			c = map[string]any{"email": email, "first_name": nil, "last_name": nil, "unsubscribed": false,
				"properties": map[string]any{}, "created_at": now}
			for k, v := range fields {
				c[k] = v
			}
			id = s.Collection(ContactsCollection).Create(c)
			bump("created")
		}
		for _, seg := range segments {
			s.Collection(ContactSegmentsCollection).Put(membershipID(id, seg.ID), map[string]any{
				"contact_id": id, "segment_id": seg.ID, "created_at": now,
			})
		}
		setSubscriptions(s, id, topics)
	}
	id := s.Collection(ContactImportsCollection).Create(map[string]any{
		"status": "queued", "created_at": now, "completed_at": nil, "counts": counts, "polls": 0,
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "contact_import", "id": id})
}

// getContactImport returns an import, advancing its status each call (queued,
// in_progress, completed), with counts once completed.
func getContactImport(w http.ResponseWriter, s *Server, id string) {
	c := s.Collection(ContactImportsCollection)
	imp, ok := c.Get(id)
	if !ok {
		WriteError(w, http.StatusNotFound, "not_found", "Contact import not found")
		return
	}
	polls, _ := imp["polls"].(int)
	s.mu.Lock()
	stalled := s.importsStalled
	s.mu.Unlock()
	switch {
	case stalled:
		imp["status"] = "in_progress"
	case polls >= contactImportPollsToComplete:
		imp["status"] = "completed"
		if imp["completed_at"] == nil {
			imp["completed_at"] = time.Now().UTC().Format("2006-01-02 15:04:05.999999-07")
		}
	case polls >= 1:
		imp["status"] = "in_progress"
	}
	imp["polls"] = polls + 1
	c.Put(id, imp)
	WriteJSON(w, http.StatusOK, contactImportView(id, imp))
}

// contactImportStatuses are the statuses GET /contacts/imports filters by.
var contactImportStatuses = []string{"queued", "in_progress", "completed", "failed"}

// listContactImports lists the imports newest first, as they stand (listing
// does not advance them), filtered by status (else 422). Assumption,
// unconfirmed against the real API: an unknown status is a 422
// validation_error, as for other list filters.
func listContactImports(w http.ResponseWriter, r *http.Request, s *Server) {
	status := r.URL.Query().Get("status")
	if r.URL.Query().Has("status") && !slices.Contains(contactImportStatuses, status) {
		validationError("The `status` parameter must be `queued`, `in_progress`, `completed` or `failed`.").Write(w)
		return
	}
	var items []map[string]any
	for _, imp := range s.Collection(ContactImportsCollection).List() {
		if status == "" || imp["status"] == status {
			items = append(items, contactImportView(imp["id"].(string), imp))
		}
	}
	WriteList(w, r, items)
}

// contactImportView is an import as the API returns it: completed_at null
// and no counts while it is queued or in progress. Assumption, unconfirmed
// against the real API: the reference only shows a completed import.
func contactImportView(id string, imp map[string]any) map[string]any {
	out := map[string]any{
		"object": "contact_import", "id": id, "status": imp["status"],
		"created_at": imp["created_at"], "completed_at": imp["completed_at"],
	}
	if imp["status"] != "queued" && imp["status"] != "in_progress" {
		out["counts"] = imp["counts"]
	}
	return out
}
