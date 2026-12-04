package fakeresend

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// EventsCollection holds event definitions.
const EventsCollection = "events"

// EventSendsCollection records events sent with POST /events/send.
const EventSendsCollection = "event_sends"

// eventIdempotencyCollection maps each Idempotency-Key of POST /events/send,
// scoped to the event and contact, to its first response.
const eventIdempotencyCollection = "event_idempotency"

// maxEventIdempotencyKey is the longest Idempotency-Key Resend takes.
const maxEventIdempotencyKey = 256

// eventSchemaTypes are the property types an event schema may use.
var eventSchemaTypes = map[string]bool{"string": true, "number": true, "boolean": true, "date": true}

// registerEvents serves the event endpoints, modelling the real API:
//
//   - POST /events takes a unique name ("resend:" prefix reserved) and
//     optional schema (property name to string, number, boolean or date),
//     and returns {object, id};
//   - GET, PATCH and DELETE /events/{id} take the id or name. GET and list
//     items carry {object, id, name, schema, created_at, updated_at}; schema
//     is null when unset, updated_at until the first update;
//   - PATCH changes only schema; null or {} clears it;
//   - POST /events/send takes event, exactly one of contact_id and email,
//     and an optional payload object, and returns 202 {object, event}. It
//     honours an Idempotency-Key (at most 256 characters) scoped to the
//     event and the contact: a repeat returns the first response with
//     Idempotent-Replayed: true and sends nothing, even with another
//     payload. The fake handles requests one at a time, so it never returns
//     the 409 for a key whose first request is still running; a longer key
//     is assumed to be a 422 (the reference gives the limit, not the error).
func registerEvents(s *Server) {
	s.Handle(http.MethodPost, "/events", createEvent)
	s.Handle(http.MethodPost, "/events/send", sendEvent)
	s.Handle(http.MethodGet, "/events", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, e := range s.Collection(EventsCollection).List() {
			e["object"] = "event"
			items = append(items, e)
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/events/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id, e, ok := findEvent(s, r.PathValue("id"))
		if !ok {
			eventNotFound(w)
			return
		}
		e["object"] = "event"
		e["id"] = id
		WriteJSON(w, http.StatusOK, e)
	})
	s.Handle(http.MethodPatch, "/events/{id}", updateEvent)
	s.Handle(http.MethodDelete, "/events/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id, _, ok := findEvent(s, r.PathValue("id"))
		if !ok || !s.Collection(EventsCollection).Delete(id) {
			eventNotFound(w)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "event", "id": id, "deleted": true})
	})
}

func eventNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Event not found")
}

// findEvent finds an event by id or by name.
func findEvent(s *Server, idOrName string) (string, map[string]any, bool) {
	c := s.Collection(EventsCollection)
	if e, ok := c.Get(idOrName); ok {
		return idOrName, e, true
	}
	return c.Find(func(o map[string]any) bool { return o["name"] == idOrName })
}

// eventSchema checks a raw schema: an object of known types, or nil for
// absent, null or {}.
func eventSchema(raw json.RawMessage) (map[string]any, *Error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var schema map[string]string
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, validationError("The `schema` field must be an object of property types.")
	}
	if len(schema) == 0 {
		return nil, nil
	}
	out := map[string]any{}
	for k, v := range schema {
		if !eventSchemaTypes[v] {
			return nil, validationError("Schema property `" + k + "` must be one of string, number, boolean or date.")
		}
		out[k] = v
	}
	return out, nil
}

func createEvent(w http.ResponseWriter, r *http.Request, s *Server) {
	var b struct {
		Name   *string         `json:"name"`
		Schema json.RawMessage `json:"schema"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Name == nil || strings.TrimSpace(*b.Name) == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
		return
	}
	if strings.HasPrefix(*b.Name, "resend:") {
		validationError("Event names starting with `resend:` are reserved.").Write(w)
		return
	}
	if _, _, exists := findEvent(s, *b.Name); exists {
		WriteError(w, http.StatusConflict, "invalid_idempotent_request", "An event with this name already exists.")
		return
	}
	schema, apiErr := eventSchema(b.Schema)
	if apiErr != nil {
		apiErr.Write(w)
		return
	}
	var schemaValue any
	if schema != nil {
		schemaValue = schema
	}
	id := s.Collection(EventsCollection).Create(map[string]any{
		"name": *b.Name, "schema": schemaValue, "updated_at": nil,
		"created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "event", "id": id})
}

func updateEvent(w http.ResponseWriter, r *http.Request, s *Server) {
	id, e, ok := findEvent(s, r.PathValue("id"))
	if !ok {
		eventNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var b struct {
		Schema json.RawMessage `json:"schema"`
	}
	if err != nil || json.Unmarshal(raw, &b) != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	schema, apiErr := eventSchema(b.Schema)
	if apiErr != nil {
		apiErr.Write(w)
		return
	}
	e["schema"] = nil
	if schema != nil {
		e["schema"] = schema
	}
	e["updated_at"] = time.Now().UTC().Format("2006-01-02 15:04:05.999999-07")
	s.Collection(EventsCollection).Put(id, e)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "event", "id": id})
}

func sendEvent(w http.ResponseWriter, r *http.Request, s *Server) {
	var b struct {
		Event     string          `json:"event"`
		ContactID string          `json:"contact_id"`
		Email     string          `json:"email"`
		Payload   json.RawMessage `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Event == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `event` field.")
		return
	}
	if (b.ContactID == "") == (b.Email == "") {
		validationError("Exactly one of `contact_id` and `email` must be set.").Write(w)
		return
	}
	var payload any
	if len(b.Payload) > 0 && string(b.Payload) != "null" {
		var obj map[string]any
		if err := json.Unmarshal(b.Payload, &obj); err != nil {
			validationError("The `payload` field must be an object.").Write(w)
			return
		}
		payload = obj
	}
	resp := map[string]any{"object": "event", "event": b.Event}
	key := r.Header.Get("Idempotency-Key")
	if len(key) > maxEventIdempotencyKey {
		validationError("The `Idempotency-Key` header must be at most 256 characters.").Write(w)
		return
	}
	var scoped string
	if key != "" {
		// Keys are scoped to the event and the contact, by ID or by
		// (case-insensitive) email, which count as different contacts.
		who := "contact_id:" + b.ContactID
		if b.ContactID == "" {
			who = "email:" + strings.ToLower(b.Email)
		}
		scoped = key + "\x00" + b.Event + "\x00" + who
		if prior, ok := s.Collection(eventIdempotencyCollection).Get(scoped); ok {
			w.Header().Set("Idempotent-Replayed", "true")
			WriteJSON(w, http.StatusAccepted, prior["response"])
			return
		}
		w.Header().Set("Idempotent-Replayed", "false")
	}
	s.Collection(EventSendsCollection).Create(map[string]any{
		"event": b.Event, "contact_id": b.ContactID, "email": strings.ToLower(b.Email), "payload": payload,
	})
	if scoped != "" {
		s.Collection(eventIdempotencyCollection).Put(scoped, map[string]any{"response": resp})
	}
	WriteJSON(w, http.StatusAccepted, resp)
}
