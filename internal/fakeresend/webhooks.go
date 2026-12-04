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
//   - seeded events (SeedWebhookEvent) are read at GET
//     .../events/{event_id} and replayed with POST .../replay, for that
//     webhook's events only.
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

// SeedWebhookEvent adds a delivered event with the given id (so configs can
// name it) and type to the webhook, and reports whether the webhook exists.
func (s *Server) SeedWebhookEvent(webhookID, eventID, eventType string) bool {
	if _, ok := s.Collection(WebhooksCollection).Get(webhookID); !ok {
		return false
	}
	s.Collection(WebhookEventsCollection).Put(eventID, map[string]any{
		"webhook_id":      webhookID,
		"type":            eventType,
		"created_at":      time.Now().UTC().Format("2006-01-02T15:04:05.000000+00:00"),
		"status":          "success",
		"next_attempt_at": nil,
		"payload":         map[string]any{"type": eventType},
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
