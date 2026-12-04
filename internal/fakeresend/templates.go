package fakeresend

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// TemplatesCollection holds templates.
const TemplatesCollection = "templates"

// templateTypes are the variable types the API accepts.
var templateTypes = map[string]bool{"string": true, "number": true, "boolean": true, "object": true, "list": true}

// templateBody is the JSON body of POST and PATCH /templates. Text and
// reply_to are raw to tell empty text, a string or a list from absent.
type templateBody struct {
	Name      *string            `json:"name"`
	Alias     *string            `json:"alias"`
	From      *string            `json:"from"`
	Subject   *string            `json:"subject"`
	ReplyTo   json.RawMessage    `json:"reply_to"`
	HTML      *string            `json:"html"`
	Text      *string            `json:"text"`
	Variables *[]templateVarBody `json:"variables"`
}

type templateVarBody struct {
	Key           string          `json:"key"`
	Type          string          `json:"type"`
	FallbackValue json.RawMessage `json:"fallback_value"`
}

// registerTemplates serves the template endpoints, modelling the real API:
//
//   - templates start as drafts (published_at null, has_unpublished_versions
//     true); POST .../publish sets status published, published_at, a new
//     current_version_id and has_unpublished_versions false;
//   - PATCH edits the draft, so a published template has unpublished
//     versions until republished; null clears alias, from, subject,
//     reply_to, variables or text;
//   - text is generated from html when not given, and regenerated when html
//     changes without text;
//   - GET carries every field (null when unset; variables with an id and
//     timestamps); list items only id, name, status, published_at,
//     created_at, updated_at and alias;
//   - every endpoint takes id or alias; aliases are unique (409);
//   - duplicate makes a new draft without an alias;
//   - variable types are string, number, boolean, object and list.
//
// Unlike the real API, the fake does not check html variables are declared.
func registerTemplates(s *Server) {
	s.Handle(http.MethodPost, "/templates", createTemplate)
	s.Handle(http.MethodGet, "/templates", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, t := range s.Collection(TemplatesCollection).List() {
			items = append(items, map[string]any{
				"id": t["id"], "name": t["name"], "status": t["status"], "published_at": t["published_at"],
				"created_at": t["created_at"], "updated_at": t["updated_at"], "alias": t["alias"],
			})
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/templates/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		_, t, ok := findTemplate(s, r.PathValue("id"))
		if !ok {
			templateNotFound(w)
			return
		}
		t["object"] = "template"
		WriteJSON(w, http.StatusOK, t)
	})
	s.Handle(http.MethodPatch, "/templates/{id}", updateTemplate)
	s.Handle(http.MethodDelete, "/templates/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id, _, ok := findTemplate(s, r.PathValue("id"))
		if !ok {
			templateNotFound(w)
			return
		}
		s.Collection(TemplatesCollection).Delete(id)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "template", "id": id, "deleted": true})
	})
	s.Handle(http.MethodPost, "/templates/{id}/publish", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id, t, ok := findTemplate(s, r.PathValue("id"))
		if !ok {
			templateNotFound(w)
			return
		}
		now := templateNow()
		t["status"] = "published"
		t["published_at"] = now
		t["current_version_id"] = NewID()
		t["has_unpublished_versions"] = false
		t["updated_at"] = now
		s.Collection(TemplatesCollection).Put(id, t)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "template", "id": id})
	})
	s.Handle(http.MethodPost, "/templates/{id}/duplicate", func(w http.ResponseWriter, r *http.Request, s *Server) {
		_, t, ok := findTemplate(s, r.PathValue("id"))
		if !ok {
			templateNotFound(w)
			return
		}
		now := templateNow()
		t["name"] = t["name"].(string) + " (Copy)"
		t["alias"] = nil
		t["status"] = "draft"
		t["published_at"] = nil
		t["current_version_id"] = NewID()
		t["has_unpublished_versions"] = true
		t["created_at"], t["updated_at"] = now, now
		t["variables"] = renewVariables(t["variables"])
		id := s.Collection(TemplatesCollection).Create(t)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "template", "id": id})
	})
}

func templateNow() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000000+00:00") }

// findTemplate returns the template whose id or alias is idOrAlias.
func findTemplate(s *Server, idOrAlias string) (string, map[string]any, bool) {
	c := s.Collection(TemplatesCollection)
	if t, ok := c.Get(idOrAlias); ok {
		return idOrAlias, t, true
	}
	id, t, ok := c.Find(func(t map[string]any) bool { return t["alias"] == idOrAlias })
	return id, t, ok
}

var htmlTag = regexp.MustCompile(`<[^>]*>`)

// plainText is a crude html-to-text conversion, standing in for Resend's.
func plainText(html string) string {
	return strings.TrimSpace(htmlTag.ReplaceAllString(html, " "))
}

// replyToValue converts a string or list reply_to to a list, or nil for none.
func replyToValue(raw json.RawMessage) (any, *Error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}, nil
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return many, nil
	}
	return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error", Message: "The `reply_to` field must be a string or an array of strings."}
}

// variablesValue converts and validates the request's variables.
func variablesValue(vars []templateVarBody) ([]map[string]any, *Error) {
	out := []map[string]any{}
	seen := map[string]bool{}
	now := templateNow()
	for _, v := range vars {
		switch {
		case v.Key == "":
			return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error", Message: "Each variable needs a `key`."}
		case !templateTypes[v.Type]:
			return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error",
				Message: "The variable `type` must be one of string, number, boolean, object or list."}
		case seen[v.Key]:
			return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error", Message: "Variable keys must be unique."}
		}
		seen[v.Key] = true
		var fallback any
		if len(v.FallbackValue) > 0 {
			if err := json.Unmarshal(v.FallbackValue, &fallback); err != nil {
				return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error", Message: "Invalid `fallback_value`."}
			}
		}
		out = append(out, map[string]any{
			"id": NewID(), "key": v.Key, "type": v.Type, "fallback_value": fallback, "created_at": now, "updated_at": now,
		})
	}
	return out, nil
}

// renewVariables gives a duplicate's variables new ids.
func renewVariables(v any) []map[string]any {
	old, _ := v.([]map[string]any)
	out := make([]map[string]any, len(old))
	for i, o := range old {
		n := cloneMap(o)
		n["id"] = NewID()
		out[i] = n
	}
	return out
}

// aliasTaken reports whether a template other than except has the alias.
func aliasTaken(s *Server, alias, except string) bool {
	id, _, ok := s.Collection(TemplatesCollection).Find(func(t map[string]any) bool { return t["alias"] == alias })
	return ok && id != except
}

func createTemplate(w http.ResponseWriter, r *http.Request, s *Server) {
	var b templateBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	if b.Name == nil || *b.Name == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
		return
	}
	if b.HTML == nil || *b.HTML == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `html` field.")
		return
	}
	var alias any
	if b.Alias != nil && *b.Alias != "" {
		if aliasTaken(s, *b.Alias, "") {
			WriteError(w, http.StatusConflict, "invalid_idempotent_request", "A template with this alias already exists.")
			return
		}
		alias = *b.Alias
	}
	replyTo, e := replyToValue(b.ReplyTo)
	if e != nil {
		e.Write(w)
		return
	}
	var vars []templateVarBody
	if b.Variables != nil {
		vars = *b.Variables
	}
	variables, e := variablesValue(vars)
	if e != nil {
		e.Write(w)
		return
	}
	text := plainText(*b.HTML)
	if b.Text != nil {
		text = *b.Text
	}
	now := templateNow()
	id := s.Collection(TemplatesCollection).Create(map[string]any{
		"name": *b.Name, "alias": alias, "from": strOrNil(b.From), "subject": strOrNil(b.Subject),
		"reply_to": replyTo, "html": *b.HTML, "text": text, "variables": variables,
		"status": "draft", "published_at": nil, "current_version_id": NewID(), "has_unpublished_versions": true,
		"created_at": now, "updated_at": now,
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "template", "id": id})
}

func strOrNil(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	return *s
}

func updateTemplate(w http.ResponseWriter, r *http.Request, s *Server) {
	id, t, ok := findTemplate(s, r.PathValue("id"))
	if !ok {
		templateNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var b templateBody
	var present map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &b) != nil || json.Unmarshal(raw, &present) != nil {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	// null clears alias, from, subject, reply_to, variables and text; absent
	// fields are kept.
	isNull := func(k string) bool { return string(present[k]) == "null" }
	if b.Name != nil {
		if *b.Name == "" {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error", "The `name` field cannot be empty.")
			return
		}
		t["name"] = *b.Name
	}
	if isNull("name") || isNull("html") {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "The `name` and `html` fields cannot be null.")
		return
	}
	switch {
	case isNull("alias"):
		t["alias"] = nil
	case b.Alias != nil && *b.Alias != "":
		if aliasTaken(s, *b.Alias, id) {
			WriteError(w, http.StatusConflict, "invalid_idempotent_request", "A template with this alias already exists.")
			return
		}
		t["alias"] = *b.Alias
	}
	switch {
	case isNull("from"):
		t["from"] = nil
	case b.From != nil && *b.From != "":
		t["from"] = *b.From
	}
	switch {
	case isNull("subject"):
		t["subject"] = nil
	case b.Subject != nil && *b.Subject != "":
		t["subject"] = *b.Subject
	}
	if _, has := present["reply_to"]; has {
		replyTo, e := replyToValue(b.ReplyTo)
		if e != nil {
			e.Write(w)
			return
		}
		t["reply_to"] = replyTo
	}
	if b.HTML != nil {
		if *b.HTML == "" {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error", "The `html` field cannot be empty.")
			return
		}
		if *b.HTML != t["html"] && b.Text == nil && !isNull("text") {
			t["text"] = plainText(*b.HTML)
		}
		t["html"] = *b.HTML
	}
	switch {
	case isNull("text"):
		t["text"] = plainText(t["html"].(string))
	case b.Text != nil:
		t["text"] = *b.Text
	}
	if _, has := present["variables"]; has {
		var vars []templateVarBody
		if b.Variables != nil {
			vars = *b.Variables
		}
		variables, e := variablesValue(vars)
		if e != nil {
			e.Write(w)
			return
		}
		t["variables"] = variables
	}
	t["has_unpublished_versions"] = true
	t["updated_at"] = templateNow()
	s.Collection(TemplatesCollection).Put(id, t)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "template", "id": id})
}

func templateNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Template not found")
}
