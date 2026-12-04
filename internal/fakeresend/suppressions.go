package fakeresend

import (
	"encoding/json"
	"net/http"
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
//   - DELETE /suppressions/{id or email} returns {object, id, deleted}.
//
// Batch endpoints are not modelled; the provider does not use them.
func registerSuppressions(s *Server) {
	s.Handle(http.MethodPost, "/suppressions", addSuppression)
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
	email := strings.ToLower(strings.TrimSpace(*b.Email))
	if at := strings.Index(email, "@"); at < 1 || at == len(email)-1 || strings.ContainsAny(email, " \t") {
		validationError("The `email` field must be a valid email address.").Write(w)
		return
	}
	if id, _, ok := findSuppression(s, email); ok {
		WriteJSON(w, http.StatusOK, map[string]any{"object": "suppression", "id": id})
		return
	}
	id := s.Collection(SuppressionsCollection).Create(map[string]any{
		"email": email, "origin": "manual", "source_id": nil,
		"created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "suppression", "id": id})
}
