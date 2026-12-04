package fakeresend

import (
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// BroadcastsCollection holds broadcasts.
const BroadcastsCollection = "broadcasts"

// broadcastBody is the JSON body of POST /broadcasts. reply_to is raw to tell
// a string from a list.
type broadcastBody struct {
	SegmentID   *string         `json:"segment_id"`
	AudienceID  *string         `json:"audience_id"`
	From        *string         `json:"from"`
	Subject     *string         `json:"subject"`
	ReplyTo     json.RawMessage `json:"reply_to"`
	HTML        *string         `json:"html"`
	Text        *string         `json:"text"`
	Name        *string         `json:"name"`
	PreviewText *string         `json:"preview_text"`
	TopicID     *string         `json:"topic_id"`
	Send        bool            `json:"send"`
	ScheduledAt *string         `json:"scheduled_at"`
}

// registerBroadcasts serves the broadcast endpoints, modelling the real API:
//
//   - POST /broadcasts needs segment_id (or deprecated audience_id), from and
//     subject, and creates a draft; send true sends it (sent), or schedules
//     it (queued) with scheduled_at. It returns only {id};
//   - GET /broadcasts/{id} carries every field (null when unset); list items
//     only id, name, segment_id, audience_id, status, created_at,
//     scheduled_at and sent_at;
//   - PATCH and DELETE work on drafts only (422 otherwise). In PATCH, null or
//     "" clears name, reply_to, preview_text, html, text and topic_id; absent
//     fields are kept; segment_id, from and subject cannot be cleared;
//   - POST .../send works on drafts only: sent, or queued with scheduled_at
//     (stored as given, natural language not parsed);
//   - POST .../cancel turns a queued broadcast back into a draft;
//   - POST .../duplicate copies it into a new draft, appending " (copy)" to
//     any name.
func registerBroadcasts(s *Server) {
	s.Handle(http.MethodPost, "/broadcasts", createBroadcast)
	s.Handle(http.MethodGet, "/broadcasts", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, b := range s.Collection(BroadcastsCollection).List() {
			items = append(items, map[string]any{
				"id": b["id"], "name": b["name"], "segment_id": b["segment_id"], "audience_id": b["audience_id"],
				"status": b["status"], "created_at": b["created_at"], "scheduled_at": b["scheduled_at"], "sent_at": b["sent_at"],
			})
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/broadcasts/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		b, ok := s.Collection(BroadcastsCollection).Get(r.PathValue("id"))
		if !ok {
			broadcastNotFound(w)
			return
		}
		b["object"] = "broadcast"
		WriteJSON(w, http.StatusOK, b)
	})
	s.Handle(http.MethodPatch, "/broadcasts/{id}", updateBroadcast)
	s.Handle(http.MethodDelete, "/broadcasts/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		b, ok := s.Collection(BroadcastsCollection).Get(id)
		if !ok {
			broadcastNotFound(w)
			return
		}
		if b["status"] != "draft" {
			validationError("Only broadcasts in draft status can be deleted.").Write(w)
			return
		}
		s.Collection(BroadcastsCollection).Delete(id)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "broadcast", "id": id, "deleted": true})
	})
	s.Handle(http.MethodPost, "/broadcasts/{id}/send", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		b, ok := s.Collection(BroadcastsCollection).Get(id)
		if !ok {
			broadcastNotFound(w)
			return
		}
		var body struct {
			ScheduledAt *string `json:"scheduled_at"`
		}
		if raw, _ := io.ReadAll(r.Body); len(raw) > 0 && json.Unmarshal(raw, &body) != nil {
			validationError("Invalid JSON body.").Write(w)
			return
		}
		if b["status"] != "draft" {
			validationError("Only broadcasts in draft status can be sent.").Write(w)
			return
		}
		sendBroadcast(b, body.ScheduledAt)
		s.Collection(BroadcastsCollection).Put(id, b)
		WriteJSON(w, http.StatusOK, map[string]any{"id": id})
	})
	s.Handle(http.MethodPost, "/broadcasts/{id}/cancel", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		b, ok := s.Collection(BroadcastsCollection).Get(id)
		if !ok {
			broadcastNotFound(w)
			return
		}
		if b["status"] != "queued" {
			validationError("Only scheduled broadcasts can be canceled.").Write(w)
			return
		}
		b["status"], b["scheduled_at"] = "draft", nil
		s.Collection(BroadcastsCollection).Put(id, b)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "broadcast", "id": id})
	})
	s.Handle(http.MethodPost, "/broadcasts/{id}/duplicate", func(w http.ResponseWriter, r *http.Request, s *Server) {
		b, ok := s.Collection(BroadcastsCollection).Get(r.PathValue("id"))
		if !ok {
			broadcastNotFound(w)
			return
		}
		if name, ok := b["name"].(string); ok {
			b["name"] = name + " (copy)"
		}
		b["status"], b["scheduled_at"], b["sent_at"] = "draft", nil, nil
		b["created_at"] = broadcastNow()
		id := s.Collection(BroadcastsCollection).Create(b)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "broadcast", "id": id})
	})
}

// GenerateBroadcastText makes the fake generate text from html, as Resend
// may: on create without text, and on a PATCH that changes html without text
// or clears text. Off by default.
func (s *Server) GenerateBroadcastText(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broadcastText = on
}

func (s *Server) generatesBroadcastText() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.broadcastText
}

// generateText fills text from html when the fake is set to generate it.
func generateText(s *Server, b map[string]any) {
	if html, ok := b["html"].(string); ok && s.generatesBroadcastText() && b["text"] == nil {
		b["text"] = plainText(html)
	}
}

func broadcastNow() string { return time.Now().UTC().Format("2006-01-02 15:04:05.999999-07") }

func broadcastNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Broadcast not found")
}

// sendBroadcast moves a draft to sent, or to queued when it is scheduled.
func sendBroadcast(b map[string]any, scheduledAt *string) {
	if scheduledAt != nil && *scheduledAt != "" {
		b["status"], b["scheduled_at"] = "queued", *scheduledAt
		return
	}
	b["status"], b["sent_at"] = "sent", broadcastNow()
}

func createBroadcast(w http.ResponseWriter, r *http.Request, s *Server) {
	var b broadcastBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	segmentID := ""
	if b.SegmentID != nil {
		segmentID = *b.SegmentID
	} else if b.AudienceID != nil {
		segmentID = *b.AudienceID
	}
	switch {
	case segmentID == "":
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `segment_id` field.")
		return
	case b.From == nil || *b.From == "":
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `from` field.")
		return
	case b.Subject == nil || *b.Subject == "":
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `subject` field.")
		return
	}
	if _, ok := s.Collection(SegmentsCollection).Get(segmentID); !ok {
		validationError("The `segment_id` does not match a segment.").Write(w)
		return
	}
	if b.TopicID != nil && *b.TopicID != "" {
		if _, ok := s.Collection(TopicsCollection).Get(*b.TopicID); !ok {
			validationError("The `topic_id` does not match a topic.").Write(w)
			return
		}
	}
	replyTo, e := replyToValue(b.ReplyTo)
	if e != nil {
		e.Write(w)
		return
	}
	obj := map[string]any{
		"name": strOrNil(b.Name), "segment_id": segmentID, "audience_id": segmentID, "from": *b.From,
		"subject": *b.Subject, "reply_to": replyTo, "preview_text": strOrNil(b.PreviewText), "status": "draft",
		"created_at": broadcastNow(), "scheduled_at": nil, "sent_at": nil,
		"html": strOrNil(b.HTML), "text": strOrNil(b.Text), "topic_id": strOrNil(b.TopicID),
	}
	generateText(s, obj)
	if b.Send {
		sendBroadcast(obj, b.ScheduledAt)
	}
	id := s.Collection(BroadcastsCollection).Create(obj)
	WriteJSON(w, http.StatusOK, map[string]any{"id": id})
}

func updateBroadcast(w http.ResponseWriter, r *http.Request, s *Server) {
	id := r.PathValue("id")
	b, ok := s.Collection(BroadcastsCollection).Get(id)
	if !ok {
		broadcastNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var present map[string]json.RawMessage
	if err != nil || json.Unmarshal(raw, &present) != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b["status"] != "draft" {
		validationError("Only broadcasts in draft status can be updated.").Write(w)
		return
	}
	// str decodes a string field; ok is false for another JSON type.
	str := func(k string) (v *string, ok bool) {
		if len(present[k]) == 0 || string(present[k]) == "null" {
			return nil, true
		}
		var s string
		if json.Unmarshal(present[k], &s) != nil {
			return nil, false
		}
		return &s, true
	}
	for _, k := range []string{"segment_id", "from", "subject"} {
		if _, has := present[k]; !has {
			continue
		}
		v, ok := str(k)
		if !ok || v == nil || *v == "" {
			validationError("The `" + k + "` field cannot be empty.").Write(w)
			return
		}
		b[k] = *v
		if k == "segment_id" {
			if _, ok := s.Collection(SegmentsCollection).Get(*v); !ok {
				validationError("The `segment_id` does not match a segment.").Write(w)
				return
			}
			b["audience_id"] = *v
		}
	}
	oldHTML := b["html"]
	for _, k := range []string{"name", "preview_text", "html", "text", "topic_id"} {
		if _, has := present[k]; !has {
			continue
		}
		v, ok := str(k)
		if !ok {
			validationError("The `" + k + "` field must be a string.").Write(w)
			return
		}
		if k == "topic_id" && v != nil && *v != "" {
			if _, ok := s.Collection(TopicsCollection).Get(*v); !ok {
				validationError("The `topic_id` does not match a topic.").Write(w)
				return
			}
		}
		b[k] = strOrNil(v)
	}
	if _, hasText := present["text"]; b["html"] != oldHTML && (!hasText || b["text"] == nil) && s.generatesBroadcastText() {
		b["text"] = nil
	}
	generateText(s, b)
	if _, has := present["reply_to"]; has {
		replyTo, e := replyToValue(present["reply_to"])
		if e != nil {
			e.Write(w)
			return
		}
		b["reply_to"] = replyTo
	}
	s.Collection(BroadcastsCollection).Put(id, b)
	WriteJSON(w, http.StatusOK, map[string]any{"id": id})
}
