package fakeresend

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"
)

// WebhooksCollection holds webhooks.
const WebhooksCollection = "webhooks"

// WebhookEventsCollection holds webhook events (see SeedWebhookEvent).
const WebhookEventsCollection = "webhook-events"

// webhookBody is the JSON body of POST /webhooks and PATCH /webhooks/{id}.
type webhookBody struct {
	Endpoint *string   `json:"endpoint"`
	Events   *[]string `json:"events"`
	Status   *string   `json:"status"`
}

// registerWebhooks serves the webhook endpoints, modelling the real API:
//
//   - POST /webhooks returns only {object, id, signing_secret};
//   - POST /webhooks/{id}/signing-secret/rotate returns a new secret;
//   - list items carry {id, created_at, status, endpoint, events}; GET adds
//     the current signing_secret (whsec_...), as the API reference's
//     Retrieve Webhook response and the SDK's Webhook struct show;
//     status is enabled (default) or disabled, set only by PATCH;
//   - PATCH /webhooks/{id} changes endpoint, events and status and returns
//     {object, id};
//   - seeded events (SeedWebhookEvent, SeedWebhookEventWith) are listed at
//     GET /webhooks/{id}/events, newest first, as {id, type, created_at,
//     status}; read at GET .../events/{event_id} with next_attempt_at and
//     payload; their delivery attempts listed at GET .../attempts, newest
//     first, as {id, http_status_code, response, sent_at}; and replayed with
//     POST .../replay, for that webhook's events only. Both lists page with
//     limit and after; the API reference says they do not support before,
//     which the fake rejects with a 422 (assumed: the reference does not
//     say whether the API rejects or ignores it).
//
// The fake accepts any event name; the real API rejects unknown ones, so
// those tests run against the fake only.
func registerWebhooks(s *Server) {
	s.Handle(http.MethodPost, "/webhooks", createWebhook)
	s.Handle(http.MethodGet, "/webhooks", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, h := range s.Collection(WebhooksCollection).List() {
			items = append(items, webhookView(h))
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/webhooks/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		h, ok := s.Collection(WebhooksCollection).Get(r.PathValue("id"))
		if !ok {
			webhookNotFound(w)
			return
		}
		view := webhookView(h)
		view["object"] = "webhook"
		view["signing_secret"] = h["signing_secret"]
		WriteJSON(w, http.StatusOK, view)
	})
	s.Handle(http.MethodPatch, "/webhooks/{id}", updateWebhook)
	s.Handle(http.MethodDelete, "/webhooks/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if !s.Collection(WebhooksCollection).Delete(id) {
			webhookNotFound(w)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "webhook", "id": id, "deleted": true})
	})
	s.Handle(http.MethodPost, "/webhooks/{id}/signing-secret/rotate", func(w http.ResponseWriter, r *http.Request, s *Server) {
		c := s.Collection(WebhooksCollection)
		id := r.PathValue("id")
		h, ok := c.Get(id)
		if !ok {
			webhookNotFound(w)
			return
		}
		secret := newSigningSecret()
		h["signing_secret"] = secret
		c.Put(id, h)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "webhook", "id": id, "signing_secret": secret})
	})
	s.Handle(http.MethodGet, "/webhooks/{id}/events", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if _, ok := s.Collection(WebhooksCollection).Get(id); !ok {
			webhookNotFound(w)
			return
		}
		if r.URL.Query().Has("before") {
			validationError("The `before` parameter is not supported for this endpoint.").Write(w)
			return
		}
		var items []map[string]any
		for _, e := range s.Collection(WebhookEventsCollection).List() {
			if e["webhook_id"] != id {
				continue
			}
			items = append(items, map[string]any{
				"id": e["id"], "type": e["type"], "created_at": e["created_at"], "status": e["status"],
			})
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/webhooks/{id}/events/{event_id}/attempts", func(w http.ResponseWriter, r *http.Request, s *Server) {
		if _, ok := webhookEvent(s, r); !ok {
			webhookEventNotFound(w)
			return
		}
		if r.URL.Query().Has("before") {
			validationError("The `before` parameter is not supported for this endpoint.").Write(w)
			return
		}
		e, _ := s.Collection(WebhookEventsCollection).Get(r.PathValue("event_id"))
		attempts, _ := e["attempts"].([]any)
		items := make([]map[string]any, 0, len(attempts))
		for _, a := range attempts {
			if m, ok := a.(map[string]any); ok {
				items = append(items, m)
			}
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/webhooks/{id}/events/{event_id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		e, ok := webhookEvent(s, r)
		if !ok {
			webhookEventNotFound(w)
			return
		}
		WriteJSON(w, http.StatusOK, e)
	})
	s.Handle(http.MethodPost, "/webhooks/{id}/events/{event_id}/replay", func(w http.ResponseWriter, r *http.Request, s *Server) {
		e, ok := webhookEvent(s, r)
		if !ok {
			webhookEventNotFound(w)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "webhook_event", "id": e["id"]})
	})
}

// webhookEvent returns the path's event if it exists and belongs to the
// path's webhook.
func webhookEvent(s *Server, r *http.Request) (map[string]any, bool) {
	if _, ok := s.Collection(WebhooksCollection).Get(r.PathValue("id")); !ok {
		return nil, false
	}
	e, ok := s.Collection(WebhookEventsCollection).Get(r.PathValue("event_id"))
	if !ok || e["webhook_id"] != r.PathValue("id") {
		return nil, false
	}
	out := map[string]any{}
	for _, k := range []string{"id", "type", "created_at", "status", "next_attempt_at", "payload"} {
		out[k] = e[k]
	}
	out["object"] = "webhook_event"
	return out, true
}

// WebhookEventSeed describes an event for SeedWebhookEventWith.
type WebhookEventSeed struct {
	ID       string         // the event ID, so configs can name it
	Type     string         // the event type, such as email.sent
	Status   string         // pending, attempting, success (the default) or failed
	Payload  map[string]any // defaults to {"type": Type}
	Attempts []WebhookAttemptSeed
}

// WebhookAttemptSeed is one delivery attempt of a seeded event, oldest first.
type WebhookAttemptSeed struct {
	HTTPStatusCode int
	Response       string
}

// SeedWebhookEvent adds a delivered event with the given id (so configs can
// name it) and type to the webhook, and reports whether the webhook exists.
func (s *Server) SeedWebhookEvent(webhookID, eventID, eventType string) bool {
	return s.SeedWebhookEventWith(webhookID, WebhookEventSeed{ID: eventID, Type: eventType})
}

// SeedWebhookEventWith adds the event to the webhook, after any seeded
// before it (so it lists first), and reports whether the webhook exists.
// next_attempt_at is set while the status is pending or attempting, null
// otherwise, as the API reference describes.
func (s *Server) SeedWebhookEventWith(webhookID string, e WebhookEventSeed) bool {
	if _, ok := s.Collection(WebhooksCollection).Get(webhookID); !ok {
		return false
	}
	now := time.Now().UTC()
	status := e.Status
	if status == "" {
		status = "success"
	}
	var next any
	if status == "pending" || status == "attempting" {
		next = now.Add(5 * time.Minute).Format("2006-01-02T15:04:05.000Z")
	}
	payload := e.Payload
	if payload == nil {
		payload = map[string]any{"type": e.Type}
	}
	attempts := make([]any, len(e.Attempts))
	for i, a := range e.Attempts {
		attempts[i] = map[string]any{
			"id":               "atmpt_" + NewID(),
			"http_status_code": a.HTTPStatusCode,
			"response":         a.Response,
			"sent_at":          now.Add(time.Duration(i-len(e.Attempts)) * time.Minute).Format("2006-01-02T15:04:05.000Z"),
		}
	}
	s.Collection(WebhookEventsCollection).Put(e.ID, map[string]any{
		"webhook_id":      webhookID,
		"type":            e.Type,
		"created_at":      now.Format("2006-01-02T15:04:05.000Z"),
		"status":          status,
		"next_attempt_at": next,
		"payload":         payload,
		"attempts":        attempts,
	})
	return true
}

// webhookView is the webhook as a list item, without the secret.
func webhookView(h map[string]any) map[string]any {
	return map[string]any{
		"id":         h["id"],
		"created_at": h["created_at"],
		"status":     h["status"],
		"endpoint":   h["endpoint"],
		"events":     h["events"],
	}
}

func createWebhook(w http.ResponseWriter, r *http.Request, s *Server) {
	var b webhookBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	if b.Endpoint == nil || *b.Endpoint == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `endpoint` field.")
		return
	}
	if b.Events == nil || len(*b.Events) == 0 {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `events` field.")
		return
	}
	secret := newSigningSecret()
	id := s.Collection(WebhooksCollection).Create(map[string]any{
		"endpoint":       *b.Endpoint,
		"events":         append([]string(nil), *b.Events...),
		"status":         "enabled",
		"signing_secret": secret,
		"created_at":     time.Now().UTC().Format("2006-01-02T15:04:05.000000+00:00"),
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "webhook", "id": id, "signing_secret": secret})
}

func updateWebhook(w http.ResponseWriter, r *http.Request, s *Server) {
	c := s.Collection(WebhooksCollection)
	id := r.PathValue("id")
	h, ok := c.Get(id)
	if !ok {
		webhookNotFound(w)
		return
	}
	var b webhookBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	if b.Endpoint != nil {
		if *b.Endpoint == "" {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error", "The `endpoint` field cannot be empty.")
			return
		}
		h["endpoint"] = *b.Endpoint
	}
	if b.Events != nil {
		if len(*b.Events) == 0 {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error", "The `events` field needs at least one event.")
			return
		}
		h["events"] = append([]string(nil), *b.Events...)
	}
	if b.Status != nil {
		if *b.Status != "enabled" && *b.Status != "disabled" {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error",
				"The `status` field must be either `enabled` or `disabled`.")
			return
		}
		h["status"] = *b.Status
	}
	c.Put(id, h)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "webhook", "id": id})
}

func newSigningSecret() string {
	var raw [24]byte
	_, _ = rand.Read(raw[:]) // crypto/rand.Read never fails.
	return "whsec_" + base64.StdEncoding.EncodeToString(raw[:])
}

func webhookNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Webhook not found")
}

func webhookEventNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Webhook event not found")
}
