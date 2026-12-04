package fakeresend

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"time"
)

// ContactPropertiesCollection holds contact properties.
const ContactPropertiesCollection = "contact-properties"

var contactPropertyKey = regexp.MustCompile(`^[A-Za-z0-9_]{1,50}$`)

// contactPropertyBody is the JSON body of POST and PATCH /contact-properties.
// fallback_value is raw to tell null, a string and a number apart.
type contactPropertyBody struct {
	Key           *string         `json:"key"`
	Type          *string         `json:"type"`
	FallbackValue json.RawMessage `json:"fallback_value"`
}

// registerContactProperties serves the contact property endpoints, modelling
// the real API:
//
//   - POST takes key (letters, digits, underscores, at most 50, unique or
//     409), type (string or number) and optional fallback_value of that type
//     (422 otherwise); it returns only {object, id};
//   - GET and list items carry {id, key, type, fallback_value, created_at};
//     fallback_value is null when unset, else typed like the property;
//   - PATCH changes only fallback_value (null clears it) and returns
//     {object, id}; key and type are fixed.
func registerContactProperties(s *Server) {
	s.Handle(http.MethodPost, "/contact-properties", createContactProperty)
	s.Handle(http.MethodGet, "/contact-properties", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, p := range s.Collection(ContactPropertiesCollection).List() {
			p["object"] = "contact_property"
			items = append(items, p)
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/contact-properties/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		p, ok := s.Collection(ContactPropertiesCollection).Get(r.PathValue("id"))
		if !ok {
			contactPropertyNotFound(w)
			return
		}
		p["object"] = "contact_property"
		WriteJSON(w, http.StatusOK, p)
	})
	s.Handle(http.MethodPatch, "/contact-properties/{id}", updateContactProperty)
	s.Handle(http.MethodDelete, "/contact-properties/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if !s.Collection(ContactPropertiesCollection).Delete(id) {
			contactPropertyNotFound(w)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "contact_property", "id": id, "deleted": true})
	})
}

func contactPropertyNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Contact property not found")
}

// fallbackFor decodes a fallback_value for the given type; nil for absent or
// null.
func fallbackFor(typ string, raw json.RawMessage) (any, *Error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, validationError("Invalid `fallback_value`.")
	}
	switch v.(type) {
	case string:
		if typ == "string" {
			return v, nil
		}
	case float64:
		if typ == "number" {
			return v, nil
		}
	}
	return nil, validationError("The `fallback_value` must match the property `type`: a string for string, a number for number.")
}

func createContactProperty(w http.ResponseWriter, r *http.Request, s *Server) {
	var b contactPropertyBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	switch {
	case b.Key == nil:
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `key` field.")
		return
	case b.Type == nil:
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `type` field.")
		return
	case !contactPropertyKey.MatchString(*b.Key):
		validationError("The `key` field must be 1 to 50 letters, digits or underscores.").Write(w)
		return
	case *b.Type != "string" && *b.Type != "number":
		validationError("The `type` field must be `string` or `number`.").Write(w)
		return
	}
	fallback, e := fallbackFor(*b.Type, b.FallbackValue)
	if e != nil {
		e.Write(w)
		return
	}
	c := s.Collection(ContactPropertiesCollection)
	if _, _, taken := c.Find(func(p map[string]any) bool { return p["key"] == *b.Key }); taken {
		WriteError(w, http.StatusConflict, "invalid_idempotent_request", "A contact property with this key already exists.")
		return
	}
	id := c.Create(map[string]any{
		"key": *b.Key, "type": *b.Type, "fallback_value": fallback,
		"created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "contact_property", "id": id})
}

func updateContactProperty(w http.ResponseWriter, r *http.Request, s *Server) {
	id := r.PathValue("id")
	p, ok := s.Collection(ContactPropertiesCollection).Get(id)
	if !ok {
		contactPropertyNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var b contactPropertyBody
	if err != nil || json.Unmarshal(raw, &b) != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	var present map[string]json.RawMessage
	_ = json.Unmarshal(raw, &present)
	if _, has := present["fallback_value"]; has {
		fallback, e := fallbackFor(p["type"].(string), b.FallbackValue)
		if e != nil {
			e.Write(w)
			return
		}
		p["fallback_value"] = fallback
	}
	s.Collection(ContactPropertiesCollection).Put(id, p)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "contact_property", "id": id})
}
