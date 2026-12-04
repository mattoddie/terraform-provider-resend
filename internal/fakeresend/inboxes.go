package fakeresend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Collections of inboxes and their labels. Agent settings live in the inbox.
const (
	InboxesCollection      = "inboxes"
	InboxLabelsCollection  = "inbox-labels"
	inboxMaxName           = 64
	inboxMaxFromName       = 78
	inboxMaxAgentInstructs = 4000
)

var (
	inboxAgentTones = []string{"concise_professional", "concise_casual", "expanded_professional", "expanded_casual"}
	inboxAgentActs  = []string{"draft_reply", "forward_thread", "add_labels", "assign_thread", "mark_as_spam", "archive", "move_to_trash"}
	labelColorRe    = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	// labelPalette is where a label's color comes from when none is given.
	labelPalette = []string{"#E5484D", "#F76B15", "#FFC53D", "#30A46C", "#0090FF", "#8E4EC6"}
)

// registerInboxes serves the inbox endpoints, modelling the real API:
//
//   - POST /inboxes takes {email_address, name, from_name, forwarding} and
//     returns only {object, id}. The address is trimmed, lower-cased, on an
//     account domain and unique (409). name (1-64 after trimming) defaults
//     to the address; from_name is a plain name of at most 78. forwarding
//     sets receiving_address (else null) and is never returned;
//   - GET /inboxes/{id or address} returns {id, name, email_address,
//     domain_id, receiving_address, from_name, unread, drafts, last_received,
//     created_at, updated_at}, or 404 "Inbox not found". List items omit
//     domain_id, receiving_address and drafts;
//   - PATCH /inboxes/{key} needs name or from_name ("" or null removes it).
//     Forwarding and the address are fixed;
//   - DELETE /inboxes/{key} removes the inbox and its labels;
//   - labels: GET .../labels is an unpaginated {object, data} list, with no
//     GET of one label. POST takes {name, color}: names trimmed, at most 64,
//     unique per inbox ignoring case (409); color #RRGGBB, upper-cased,
//     random when omitted. PATCH changes either; DELETE removes one;
//   - agent: GET .../agent returns {instructions, tone, actions} (null, null,
//     [] when unset); PATCH needs at least one, null clears instructions and
//     tone, and actions replaces the set (deduplicated, [] disables all).
//
// Threads, drafts and sending are not modelled.
func registerInboxes(s *Server) {
	s.Handle(http.MethodPost, "/inboxes", createInbox)
	s.Handle(http.MethodGet, "/inboxes", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, in := range s.Collection(InboxesCollection).List() {
			items = append(items, map[string]any{
				"id": in["id"], "name": in["name"], "email_address": in["email_address"], "from_name": in["from_name"],
				"unread": in["unread"], "last_received": in["last_received"],
				"created_at": in["created_at"], "updated_at": in["updated_at"],
			})
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/inboxes/{key}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		_, in, ok := findInbox(s, r.PathValue("key"))
		if !ok {
			inboxNotFound(w)
			return
		}
		delete(in, "agent")
		in["object"] = "inbox"
		WriteJSON(w, http.StatusOK, in)
	})
	s.Handle(http.MethodPatch, "/inboxes/{key}", updateInbox)
	s.Handle(http.MethodDelete, "/inboxes/{key}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id, _, ok := findInbox(s, r.PathValue("key"))
		if !ok {
			inboxNotFound(w)
			return
		}
		s.Collection(InboxesCollection).Delete(id)
		labels := s.Collection(InboxLabelsCollection)
		for _, l := range labels.List() {
			if l["inbox_id"] == id {
				labels.Delete(l["id"].(string))
			}
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "inbox", "id": id, "deleted": true})
	})

	s.Handle(http.MethodGet, "/inboxes/{key}/labels", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id, _, ok := findInbox(s, r.PathValue("key"))
		if !ok {
			inboxNotFound(w)
			return
		}
		items := []map[string]any{}
		for _, l := range s.Collection(InboxLabelsCollection).List() {
			if l["inbox_id"] == id {
				items = append(items, labelView(l))
			}
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "list", "data": items})
	})
	s.Handle(http.MethodPost, "/inboxes/{key}/labels", createInboxLabel)
	s.Handle(http.MethodPatch, "/inboxes/{key}/labels/{label}", updateInboxLabel)
	s.Handle(http.MethodDelete, "/inboxes/{key}/labels/{label}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		inboxID, _, ok := findInbox(s, r.PathValue("key"))
		if !ok {
			inboxNotFound(w)
			return
		}
		id := r.PathValue("label")
		if l, found := s.Collection(InboxLabelsCollection).Get(id); !found || l["inbox_id"] != inboxID {
			labelNotFound(w)
			return
		}
		s.Collection(InboxLabelsCollection).Delete(id)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "label", "id": id, "deleted": true})
	})

	s.Handle(http.MethodGet, "/inboxes/{key}/agent", func(w http.ResponseWriter, r *http.Request, s *Server) {
		_, in, ok := findInbox(s, r.PathValue("key"))
		if !ok {
			inboxNotFound(w)
			return
		}
		agent := in["agent"].(map[string]any)
		WriteJSON(w, http.StatusOK, map[string]any{
			"object": "agent", "instructions": agent["instructions"], "tone": agent["tone"], "actions": agent["actions"],
		})
	})
	s.Handle(http.MethodPatch, "/inboxes/{key}/agent", updateInboxAgent)
}

func inboxNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Inbox not found")
}

func labelNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Label not found")
}

// findInbox looks an inbox up by id or by address.
func findInbox(s *Server, key string) (string, map[string]any, bool) {
	address := strings.ToLower(strings.TrimSpace(key))
	return s.Collection(InboxesCollection).Find(func(o map[string]any) bool {
		return o["id"] == key || o["email_address"] == address
	})
}

func labelView(l map[string]any) map[string]any {
	return map[string]any{"id": l["id"], "name": l["name"], "color": l["color"], "created_at": l["created_at"]}
}

// decodeObject reads a JSON object body with raw values, to tell null from
// absent.
func decodeObject(r *http.Request) (map[string]json.RawMessage, bool) {
	var m map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

// rawString decodes a string or null. present is false for an absent key;
// null is present with a nil string.
func rawString(m map[string]json.RawMessage, key string) (v *string, present, ok bool) {
	raw, present := m[key]
	if !present {
		return nil, false, true
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, true, false
	}
	return v, true, true
}

func createInbox(w http.ResponseWriter, r *http.Request, s *Server) {
	body, ok := decodeObject(r)
	if !ok {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	addr, present, ok := rawString(body, "email_address")
	if !present || addr == nil {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `email_address` field.")
		return
	}
	email := strings.ToLower(strings.TrimSpace(*addr))
	at := strings.Index(email, "@")
	if !ok || at < 1 || at == len(email)-1 || strings.ContainsAny(email, " \t") {
		validationError("The `email_address` field must be a valid email address.").Write(w)
		return
	}
	name := email
	if v, present, ok := rawString(body, "name"); !ok {
		validationError("The `name` field must be a string.").Write(w)
		return
	} else if present && v != nil {
		name = strings.TrimSpace(*v)
		if n := utf8.RuneCountInString(name); n < 1 || n > inboxMaxName {
			validationError("The `name` field must be between 1 and 64 characters.").Write(w)
			return
		}
	}
	var fromName any
	if v, present, ok := rawString(body, "from_name"); !ok {
		validationError("The `from_name` field must be a string.").Write(w)
		return
	} else if present && v != nil {
		if msg := checkFromName(*v); msg != "" {
			validationError(msg).Write(w)
			return
		}
		if t := strings.TrimSpace(*v); t != "" {
			fromName = t
		}
	}
	forwarding := false
	if raw, present := body["forwarding"]; present && string(raw) != "null" {
		if err := json.Unmarshal(raw, &forwarding); err != nil {
			validationError("The `forwarding` field must be a boolean.").Write(w)
			return
		}
	}
	domainID := ""
	for _, d := range s.Collection(DomainsCollection).List() {
		if d["name"] == email[at+1:] {
			domainID, _ = d["id"].(string)
		}
	}
	if domainID == "" {
		validationError("The domain of `email_address` is not one of your domains.").Write(w)
		return
	}
	if _, _, exists := findInbox(s, email); exists {
		WriteError(w, http.StatusConflict, "conflict", "An inbox with this email address already exists.")
		return
	}
	var receiving any
	if forwarding {
		receiving = "inbox-" + NewID()[:8] + "@forward.fake-resend.test"
	}
	now := fakeTimestamp()
	id := s.Collection(InboxesCollection).Create(map[string]any{
		"name": name, "email_address": email, "domain_id": domainID, "receiving_address": receiving,
		"from_name": fromName, "unread": float64(0), "drafts": float64(0), "last_received": nil,
		"created_at": now, "updated_at": now,
		"agent": map[string]any{"instructions": nil, "tone": nil, "actions": []any{}},
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "inbox", "id": id})
}

// checkFromName returns the validation message for a from_name, or "".
func checkFromName(v string) string {
	if utf8.RuneCountInString(strings.TrimSpace(v)) > inboxMaxFromName {
		return "The `from_name` field must be at most 78 characters."
	}
	if strings.ContainsAny(v, "<>") {
		return "The `from_name` field must be a plain name, not an email address."
	}
	return ""
}

func updateInbox(w http.ResponseWriter, r *http.Request, s *Server) {
	id, in, ok := findInbox(s, r.PathValue("key"))
	if !ok {
		inboxNotFound(w)
		return
	}
	body, ok := decodeObject(r)
	if !ok {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	name, nameSet, nameOK := rawString(body, "name")
	fromName, fromSet, fromOK := rawString(body, "from_name")
	if !nameOK || !fromOK {
		validationError("`name` and `from_name` must be strings.").Write(w)
		return
	}
	if !nameSet && !fromSet {
		validationError("At least one of `name` or `from_name` is required.").Write(w)
		return
	}
	if nameSet {
		if name == nil {
			validationError("The `name` field cannot be null.").Write(w)
			return
		}
		t := strings.TrimSpace(*name)
		if n := utf8.RuneCountInString(t); n < 1 || n > inboxMaxName {
			validationError("The `name` field must be between 1 and 64 characters.").Write(w)
			return
		}
		in["name"] = t
	}
	if fromSet {
		in["from_name"] = nil
		if fromName != nil {
			if msg := checkFromName(*fromName); msg != "" {
				validationError(msg).Write(w)
				return
			}
			if t := strings.TrimSpace(*fromName); t != "" {
				in["from_name"] = t
			}
		}
	}
	in["updated_at"] = fakeTimestamp()
	s.Collection(InboxesCollection).Put(id, in)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "inbox", "id": id})
}

// labelNameTaken reports whether another label of the inbox has the name,
// compared without case.
func labelNameTaken(s *Server, inboxID, name, exceptID string) bool {
	for _, l := range s.Collection(InboxLabelsCollection).List() {
		if l["inbox_id"] == inboxID && l["id"] != exceptID && strings.EqualFold(l["name"].(string), name) {
			return true
		}
	}
	return false
}

func validLabelName(name string) bool {
	n := utf8.RuneCountInString(name)
	return n >= 1 && n <= inboxMaxName
}

func createInboxLabel(w http.ResponseWriter, r *http.Request, s *Server) {
	inboxID, _, ok := findInbox(s, r.PathValue("key"))
	if !ok {
		inboxNotFound(w)
		return
	}
	body, ok := decodeObject(r)
	if !ok {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	name, present, strOK := rawString(body, "name")
	if !present || name == nil {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
		return
	}
	color, colorSet, colorOK := rawString(body, "color")
	if !strOK || !colorOK {
		validationError("`name` and `color` must be strings.").Write(w)
		return
	}
	trimmed := strings.TrimSpace(*name)
	if !validLabelName(trimmed) {
		validationError("The `name` field must be between 1 and 64 characters.").Write(w)
		return
	}
	var hex string
	switch {
	case colorSet && color != nil:
		if !labelColorRe.MatchString(*color) {
			validationError("The `color` field must be a #RRGGBB hex color.").Write(w)
			return
		}
		hex = strings.ToUpper(*color)
	default:
		hex = labelPalette[len(s.Collection(InboxLabelsCollection).List())%len(labelPalette)]
	}
	if labelNameTaken(s, inboxID, trimmed, "") {
		WriteError(w, http.StatusConflict, "conflict", "A label with this name already exists on the inbox.")
		return
	}
	id := s.Collection(InboxLabelsCollection).Create(map[string]any{
		"inbox_id": inboxID, "name": trimmed, "color": hex, "created_at": fakeTimestamp(),
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "label", "id": id})
}

func updateInboxLabel(w http.ResponseWriter, r *http.Request, s *Server) {
	inboxID, _, ok := findInbox(s, r.PathValue("key"))
	if !ok {
		inboxNotFound(w)
		return
	}
	id := r.PathValue("label")
	label, found := s.Collection(InboxLabelsCollection).Get(id)
	if !found || label["inbox_id"] != inboxID {
		labelNotFound(w)
		return
	}
	body, ok := decodeObject(r)
	if !ok {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	name, nameSet, nameOK := rawString(body, "name")
	color, colorSet, colorOK := rawString(body, "color")
	if !nameOK || !colorOK || (nameSet && name == nil) || (colorSet && color == nil) {
		validationError("`name` and `color` must be strings.").Write(w)
		return
	}
	if nameSet {
		t := strings.TrimSpace(*name)
		if !validLabelName(t) {
			validationError("The `name` field must be between 1 and 64 characters.").Write(w)
			return
		}
		if labelNameTaken(s, inboxID, t, id) {
			WriteError(w, http.StatusConflict, "conflict", "A label with this name already exists on the inbox.")
			return
		}
		label["name"] = t
	}
	if colorSet {
		if !labelColorRe.MatchString(*color) {
			validationError("The `color` field must be a #RRGGBB hex color.").Write(w)
			return
		}
		label["color"] = strings.ToUpper(*color)
	}
	s.Collection(InboxLabelsCollection).Put(id, label)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "label", "id": id})
}

func updateInboxAgent(w http.ResponseWriter, r *http.Request, s *Server) {
	id, in, ok := findInbox(s, r.PathValue("key"))
	if !ok {
		inboxNotFound(w)
		return
	}
	body, ok := decodeObject(r)
	if !ok {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	agent := in["agent"].(map[string]any)
	_, hasInstr := body["instructions"]
	_, hasTone := body["tone"]
	_, hasActions := body["actions"]
	if !hasInstr && !hasTone && !hasActions {
		validationError("At least one of `instructions`, `tone` or `actions` is required.").Write(w)
		return
	}
	if hasInstr {
		v, _, strOK := rawString(body, "instructions")
		if !strOK {
			validationError("The `instructions` field must be a string or null.").Write(w)
			return
		}
		if v == nil {
			agent["instructions"] = nil
		} else {
			t := strings.TrimSpace(*v)
			if t == "" || utf8.RuneCountInString(t) > inboxMaxAgentInstructs {
				validationError("The `instructions` field must be between 1 and 4000 characters after trimming.").Write(w)
				return
			}
			agent["instructions"] = t
		}
	}
	if hasTone {
		v, _, strOK := rawString(body, "tone")
		if !strOK || (v != nil && !slices.Contains(inboxAgentTones, *v)) {
			validationError("The `tone` field must be null or one of " + strings.Join(inboxAgentTones, ", ") + ".").Write(w)
			return
		}
		if v == nil {
			agent["tone"] = nil
		} else {
			agent["tone"] = *v
		}
	}
	if hasActions {
		var acts []string
		if err := json.Unmarshal(body["actions"], &acts); err != nil || acts == nil {
			validationError("The `actions` field must be an array of strings.").Write(w)
			return
		}
		kept := []any{}
		for _, a := range acts {
			if !slices.Contains(inboxAgentActs, a) {
				validationError(fmt.Sprintf("Unknown action %q; use one of %s.", a, strings.Join(inboxAgentActs, ", "))).Write(w)
				return
			}
			if !slices.Contains(kept, any(a)) {
				kept = append(kept, a)
			}
		}
		agent["actions"] = kept
	}
	in["agent"] = agent
	s.Collection(InboxesCollection).Put(id, in)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "agent", "id": id})
}
