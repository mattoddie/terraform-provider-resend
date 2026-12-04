package fakeresend

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// EmailsCollection holds sent and seeded emails. Their "attachments" are
// listed by GET /emails/{id}/attachments, not GET /emails/{id}.
const EmailsCollection = "emails"

// ReceivedEmailsCollection holds received emails, seeded with Seed.
const ReceivedEmailsCollection = "received_emails"

// idempotencyCollection maps each Idempotency-Key to its first body and
// response.
const idempotencyCollection = "email_idempotency"

const (
	maxEmailRecipients = 50
	maxBatchEmails     = 100
)

// registerEmails serves the email endpoints, modelling the real API:
//
//   - POST /emails takes from, to (1–50), subject (unless template), html,
//     text or template (not template with html or text), attachments (each
//     with exactly one of Base64 content and path), scheduled_at and the
//     rest, and returns {id}. last_event is "scheduled" or "sent";
//   - POST /emails/batch takes 1–100 such emails, without attachments or
//     scheduled_at, all or nothing, and returns {data: [{id}]};
//   - both honour Idempotency-Key: a repeat with the same body replays the
//     first response; another body is a 409 invalid_idempotent_request;
//   - GET /emails/{id} omits attachments, which GET .../attachments lists
//     (with signed download URLs);
//   - POST /emails/{id}/cancel and PATCH /emails/{id} (scheduled_at) need a
//     scheduled email (422 otherwise);
//   - GET /emails/receiving/{id} returns a received email, with null
//     authentication and a signed raw link unless seeded with them.
func registerEmails(s *Server) {
	s.Handle(http.MethodPost, "/emails", sendEmail)
	s.Handle(http.MethodPost, "/emails/batch", sendBatch)
	s.Handle(http.MethodGet, "/emails/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		e, ok := s.Collection(EmailsCollection).Get(r.PathValue("id"))
		if !ok {
			emailNotFound(w)
			return
		}
		delete(e, "attachments")
		e["object"] = "email"
		WriteJSON(w, http.StatusOK, e)
	})
	s.Handle(http.MethodPost, "/emails/{id}/cancel", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if !updateScheduled(w, s, id, func(e map[string]any) { e["last_event"] = "canceled" }) {
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "email", "id": id})
	})
	s.Handle(http.MethodPatch, "/emails/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var b struct {
			ScheduledAt *string `json:"scheduled_at"`
		}
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil || b.ScheduledAt == nil || *b.ScheduledAt == "" {
			validationError("The `scheduled_at` field is required.").Write(w)
			return
		}
		id := r.PathValue("id")
		if !updateScheduled(w, s, id, func(e map[string]any) { e["scheduled_at"] = *b.ScheduledAt }) {
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "email", "id": id})
	})
	// One route for both: the ServeMux patterns would overlap.
	s.Handle(http.MethodGet, "/emails/{first}/{second}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		switch first, second := r.PathValue("first"), r.PathValue("second"); {
		case first == "receiving":
			getReceivedEmail(w, s, second)
		case second == "attachments":
			listEmailAttachments(w, r, s, first)
		default:
			WriteError(w, http.StatusNotFound, "not_found", "The requested endpoint does not exist.")
		}
	})
}

func getReceivedEmail(w http.ResponseWriter, s *Server, id string) {
	e, ok := s.Collection(ReceivedEmailsCollection).Get(id)
	if !ok {
		emailNotFound(w)
		return
	}
	e["object"] = "email"
	// Fields a seeded email leaves out: no authentication results (as for
	// emails received before Resend added them) and a fresh signed link.
	if _, ok := e["authentication"]; !ok {
		e["authentication"] = nil
	}
	if _, ok := e["raw"]; !ok {
		e["raw"] = map[string]any{
			"download_url": "https://inbound-cdn.resend.com/" + id + "/raw?signature=fake",
			"expires_at":   time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		}
	}
	WriteJSON(w, http.StatusOK, e)
}

func listEmailAttachments(w http.ResponseWriter, r *http.Request, s *Server, id string) {
	e, ok := s.Collection(EmailsCollection).Get(id)
	if !ok {
		emailNotFound(w)
		return
	}
	var items []map[string]any
	atts, _ := e["attachments"].([]any)
	for _, a := range atts {
		if m, ok := a.(map[string]any); ok {
			items = append(items, m)
		}
	}
	WriteList(w, r, items)
}

func emailNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Email not found")
}

// updateScheduled applies change to a scheduled email, or writes 404 or 422
// and returns false.
func updateScheduled(w http.ResponseWriter, s *Server, id string, change func(map[string]any)) bool {
	c := s.Collection(EmailsCollection)
	e, ok := c.Get(id)
	if !ok {
		emailNotFound(w)
		return false
	}
	if e["last_event"] != "scheduled" {
		validationError(fmt.Sprintf("Email is %v and can no longer be changed; only scheduled emails can.", e["last_event"])).Write(w)
		return false
	}
	change(e)
	c.Put(id, e)
	return true
}

// idempotent answers a repeated Idempotency-Key and returns true; otherwise
// it returns false and a commit function that records the response.
func idempotent(w http.ResponseWriter, r *http.Request, s *Server, body []byte) (done bool, commit func(any)) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		return false, func(any) {}
	}
	c := s.Collection(idempotencyCollection)
	if prior, ok := c.Get(key); ok {
		if prior["body"] != string(bytes.TrimSpace(body)) {
			WriteError(w, http.StatusConflict, "invalid_idempotent_request",
				"Same idempotency key used with a different request payload. Change your idempotency key or payload.")
			return true, nil
		}
		WriteJSON(w, http.StatusOK, prior["response"])
		return true, nil
	}
	return false, func(resp any) {
		c.Put(key, map[string]any{"body": string(bytes.TrimSpace(body)), "response": resp})
	}
}

func readBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r.Body); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return nil, false
	}
	return buf.Bytes(), true
}

func sendEmail(w http.ResponseWriter, r *http.Request, s *Server) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var req map[string]any
	if err := json.Unmarshal(body, &req); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	email, apiErr := checkEmail(s, req, false)
	if apiErr != nil {
		apiErr.Write(w)
		return
	}
	done, commit := idempotent(w, r, s, body)
	if done {
		return
	}
	resp := map[string]any{"id": s.Collection(EmailsCollection).Create(email)}
	commit(resp)
	WriteJSON(w, http.StatusOK, resp)
}

func sendBatch(w http.ResponseWriter, r *http.Request, s *Server) {
	body, ok := readBody(w, r)
	if !ok {
		return
	}
	var reqs []map[string]any
	if err := json.Unmarshal(body, &reqs); err != nil {
		validationError("The request body must be an array of emails.").Write(w)
		return
	}
	if len(reqs) < 1 || len(reqs) > maxBatchEmails {
		validationError(fmt.Sprintf("A batch takes 1 to %d emails.", maxBatchEmails)).Write(w)
		return
	}
	emails := make([]map[string]any, len(reqs))
	for i, req := range reqs {
		e, apiErr := checkEmail(s, req, true)
		if apiErr != nil {
			apiErr.Message = fmt.Sprintf("emails[%d]: %s", i, apiErr.Message)
			apiErr.Write(w)
			return
		}
		emails[i] = e
	}
	done, commit := idempotent(w, r, s, body)
	if done {
		return
	}
	data := make([]any, len(emails))
	for i, e := range emails {
		data[i] = map[string]any{"id": s.Collection(EmailsCollection).Create(e)}
	}
	resp := map[string]any{"data": data}
	commit(resp)
	WriteJSON(w, http.StatusOK, resp)
}

// checkEmail validates one email request and returns the email to store.
func checkEmail(s *Server, req map[string]any, batch bool) (map[string]any, *Error) {
	from, _ := req["from"].(string)
	if strings.TrimSpace(from) == "" {
		// Resend takes the sender from the template when the request has
		// none, and requires it in the request if the template has no
		// default. The fake uses the template's current from, not that of
		// its published version.
		from = templateFrom(s, req["template"])
		if from == "" {
			return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "missing_required_field", Message: "Missing `from` field."}
		}
	}
	to, _ := req["to"].([]any)
	if len(to) < 1 || len(to) > maxEmailRecipients {
		return nil, validationError(fmt.Sprintf("The `to` field must hold 1 to %d addresses.", maxEmailRecipients))
	}
	_, hasTemplate := req["template"]
	_, hasHTML := req["html"]
	_, hasText := req["text"]
	switch {
	case hasTemplate && (hasHTML || hasText):
		return nil, validationError("The `template` field cannot be used with `html` or `text`.")
	case !hasTemplate && !hasHTML && !hasText:
		return nil, validationError("One of `html`, `text` or `template` is required.")
	}
	if _, ok := req["subject"]; !ok && !hasTemplate {
		return nil, &Error{Status: http.StatusUnprocessableEntity, Name: "missing_required_field", Message: "Missing `subject` field."}
	}
	if hasTemplate {
		t, _ := req["template"].(map[string]any)
		if id, _ := t["id"].(string); id == "" {
			return nil, validationError("The `template.id` field is required.")
		}
	}
	if _, ok := req["attachments"]; ok && batch {
		return nil, validationError("The `attachments` field is not supported in batch emails.")
	}
	var atts []any
	if raw, ok := req["attachments"].([]any); ok {
		for _, a := range raw {
			m, _ := a.(map[string]any)
			content, hasContent := m["content"].(string)
			_, hasPath := m["path"].(string)
			if hasContent == hasPath {
				return nil, validationError("Each attachment needs exactly one of `content` and `path`.")
			}
			if hasContent {
				if _, err := base64.StdEncoding.DecodeString(content); err != nil {
					return nil, validationError("Attachment `content` must be Base64-encoded.")
				}
			}
			disposition := "attachment"
			if m["content_id"] != nil {
				disposition = "inline"
			}
			id := NewID()
			atts = append(atts, map[string]any{
				"id": id, "filename": m["filename"], "content_type": m["content_type"],
				"content_disposition": disposition, "content_id": m["content_id"],
				"download_url": "https://cdn.resend.example/attachments/" + id + "?signature=fake",
				"expires_at":   time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
			})
		}
	}
	lastEvent, scheduledAt := "sent", req["scheduled_at"]
	if scheduledAt != nil {
		lastEvent = "scheduled"
	}
	subject, _ := req["subject"].(string)
	email := map[string]any{
		"from": from, "to": to, "subject": subject,
		"cc": req["cc"], "bcc": req["bcc"], "reply_to": req["reply_to"],
		"html": req["html"], "text": req["text"], "tags": req["tags"],
		"last_event": lastEvent, "scheduled_at": scheduledAt, "message_id": nil,
		"created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
	}
	if atts != nil {
		email["attachments"] = atts
	}
	return email, nil
}

// templateFrom returns the default sender of the template a send request
// names, or "" if it has none or the template does not exist.
func templateFrom(s *Server, raw any) string {
	t, _ := raw.(map[string]any)
	idOrAlias, _ := t["id"].(string)
	if idOrAlias == "" {
		return ""
	}
	_, tmpl, ok := findTemplate(s, idOrAlias)
	if !ok {
		return ""
	}
	from, _ := tmpl["from"].(string)
	return from
}
