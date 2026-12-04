package fakeresend

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SuppressionsCollection holds suppressions.
const SuppressionsCollection = "suppressions"

// registerSuppressions serves the suppression endpoints, modelling the real
// API:
//
//   - POST /suppressions takes {email} (trimmed, lower-cased) as an upsert:
//     re-adding returns the existing id unchanged. New ones have origin
//     "manual" and null source_id. It returns only {object, id};
//   - GET /suppressions/{id or email} (email case-insensitive) carries {id,
//     email, origin, source_id, created_at}, or 404 "Suppression not found";
//   - GET /suppressions lists them, filtered by origin (bounce, complaint or
//     manual; else 422);
//   - DELETE /suppressions/{id or email} returns {object, id, deleted};
//   - POST /suppressions/batch/add takes {emails} (1–100), upserts each as
//     POST /suppressions does and returns {data: [{object, id}]}, one per
//     distinct address. An invalid address fails the whole request (422)
//     before anything is added;
//   - POST /suppressions/batch/remove takes {emails} or {ids} (exactly one,
//     1–100; ids in UUID form) and returns {data: [{object, id, deleted}]}
//     for those removed: addresses or ids not suppressed are left out, not
//     an error.
//
// Assumptions, unconfirmed against the real API: the reference documents
// neither an invalid entry in a batch nor duplicates; the fake rejects the
// first and collapses the second, as the SDK's comments describe.
func registerSuppressions(s *Server) {
	s.Handle(http.MethodPost, "/suppressions", addSuppression)
	s.Handle(http.MethodPost, "/suppressions/batch/add", addSuppressionBatch)
	s.Handle(http.MethodPost, "/suppressions/batch/remove", removeSuppressionBatch)
	s.Handle(http.MethodGet, "/suppressions", func(w http.ResponseWriter, r *http.Request, s *Server) {
		origin := r.URL.Query().Get("origin")
		if r.URL.Query().Has("origin") && origin != "bounce" && origin != "complaint" && origin != "manual" {
			validationError("The `origin` parameter must be `bounce`, `complaint` or `manual`.").Write(w)
			return
		}
		items := s.Collection(SuppressionsCollection).List()
		if origin != "" {
			kept := items[:0]
			for _, it := range items {
				if it["origin"] == origin {
					kept = append(kept, it)
				}
			}
			items = kept
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/suppressions/{key}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		_, sup, ok := findSuppression(s, r.PathValue("key"))
		if !ok {
			suppressionNotFound(w)
			return
		}
		sup["object"] = "suppression"
		WriteJSON(w, http.StatusOK, sup)
	})
	s.Handle(http.MethodDelete, "/suppressions/{key}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id, _, ok := findSuppression(s, r.PathValue("key"))
		if !ok {
			suppressionNotFound(w)
			return
		}
		s.Collection(SuppressionsCollection).Delete(id)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "suppression", "id": id, "deleted": true})
	})
}

func suppressionNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Suppression not found")
}

// findSuppression looks a suppression up by id or by email.
func findSuppression(s *Server, key string) (string, map[string]any, bool) {
	email := strings.ToLower(strings.TrimSpace(key))
	return s.Collection(SuppressionsCollection).Find(func(o map[string]any) bool {
		return o["id"] == key || o["email"] == email
	})
}

func addSuppression(w http.ResponseWriter, r *http.Request, s *Server) {
	var b struct {
		Email *string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Email == nil {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `email` field.")
		return
	}
	email, ok := suppressionEmail(*b.Email)
	if !ok {
		validationError("The `email` field must be a valid email address.").Write(w)
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"object": "suppression", "id": upsertSuppression(s, email)})
}

// suppressionEmail trims and lower-cases an address, and reports whether it
// is valid.
func suppressionEmail(raw string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(raw))
	at := strings.Index(email, "@")
	return email, at >= 1 && at < len(email)-1 && !strings.ContainsAny(email, " \t")
}

// upsertSuppression returns the id of the address's suppression, adding a
// manual one when there is none.
func upsertSuppression(s *Server, email string) string {
	if id, _, ok := findSuppression(s, email); ok {
		return id
	}
	return s.Collection(SuppressionsCollection).Create(map[string]any{
		"email": email, "origin": "manual", "source_id": nil,
		"created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
	})
}

// maxSuppressionBatch is the most entries a batch request takes.
const maxSuppressionBatch = 100

func addSuppressionBatch(w http.ResponseWriter, r *http.Request, s *Server) {
	var b struct {
		Emails []string `json:"emails"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if len(b.Emails) < 1 || len(b.Emails) > maxSuppressionBatch {
		validationError("The `emails` field must contain between 1 and 100 email addresses.").Write(w)
		return
	}
	var emails []string
	for _, raw := range b.Emails {
		email, ok := suppressionEmail(raw)
		if !ok {
			validationError("Each entry in `emails` must be a valid email address.").Write(w)
			return
		}
		if !slices.Contains(emails, email) {
			emails = append(emails, email)
		}
	}
	data := []any{}
	for _, email := range emails {
		data = append(data, map[string]any{"object": "suppression", "id": upsertSuppression(s, email)})
	}
	WriteJSON(w, http.StatusOK, map[string]any{"data": data})
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func removeSuppressionBatch(w http.ResponseWriter, r *http.Request, s *Server) {
	var b struct {
		Emails []string `json:"emails"`
		IDs    []string `json:"ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if (b.Emails == nil) == (b.IDs == nil) {
		validationError("Provide either `emails` or `ids`, but not both.").Write(w)
		return
	}
	keys, field := b.Emails, "emails"
	if b.IDs != nil {
		keys, field = b.IDs, "ids"
	}
	if len(keys) < 1 || len(keys) > maxSuppressionBatch {
		validationError("The `" + field + "` field must contain between 1 and 100 entries.").Write(w)
		return
	}
	for _, k := range keys {
		if field == "ids" && !uuidPattern.MatchString(k) {
			validationError("Each entry in `ids` must be a valid UUID.").Write(w)
			return
		}
		if _, ok := suppressionEmail(k); field == "emails" && !ok {
			validationError("Each entry in `emails` must be a valid email address.").Write(w)
			return
		}
	}
	data := []any{}
	for _, k := range keys {
		var id string
		var ok bool
		if field == "ids" {
			_, ok = s.Collection(SuppressionsCollection).Get(k)
			id = k
		} else {
			email, _ := suppressionEmail(k)
			id, _, ok = findSuppression(s, email)
		}
		if ok && s.Collection(SuppressionsCollection).Delete(id) {
			data = append(data, map[string]any{"object": "suppression", "id": id, "deleted": true})
		}
	}
	WriteJSON(w, http.StatusOK, map[string]any{"data": data})
}
