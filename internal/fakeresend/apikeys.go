package fakeresend

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"
)

// APIKeysCollection holds API keys.
const APIKeysCollection = "api-keys"

// apiKeyBody is the JSON body of POST /api-keys and PATCH /api-keys/{id}.
type apiKeyBody struct {
	Name       *string `json:"name"`
	Permission *string `json:"permission"`
	DomainID   *string `json:"domain_id"`
}

// registerAPIKeys serves the API key endpoints, modelling the real API:
//
//   - POST /api-keys returns only {id, token}; the token (re_...) is never
//     returned again;
//   - GET /api-keys lists {id, name, created_at, last_used_at}, newest first;
//     last_used_at is null until used (see MarkAPIKeyUsed). There is no GET
//     of one key; permission and domain_id are never returned;
//   - PATCH /api-keys/{id} renames a key;
//   - permission is full_access (default) or sending_access; domain_id needs
//     sending_access and an existing domain.
//
// Created keys do not authenticate: the fake accepts only APIKey.
func registerAPIKeys(s *Server) {
	s.Handle(http.MethodPost, "/api-keys", createAPIKey)
	s.Handle(http.MethodGet, "/api-keys", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, k := range s.Collection(APIKeysCollection).List() {
			items = append(items, map[string]any{
				"id":           k["id"],
				"name":         k["name"],
				"created_at":   k["created_at"],
				"last_used_at": k["last_used_at"],
			})
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodPatch, "/api-keys/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		c := s.Collection(APIKeysCollection)
		id := r.PathValue("id")
		k, ok := c.Get(id)
		if !ok {
			apiKeyNotFound(w)
			return
		}
		var b apiKeyBody
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
			return
		}
		if b.Name == nil || *b.Name == "" {
			WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
			return
		}
		k["name"] = *b.Name
		c.Put(id, k)
		WriteJSON(w, http.StatusOK, map[string]any{"object": "api_key", "id": id})
	})
	s.Handle(http.MethodDelete, "/api-keys/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		if !s.Collection(APIKeysCollection).Delete(r.PathValue("id")) {
			apiKeyNotFound(w)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

func createAPIKey(w http.ResponseWriter, r *http.Request, s *Server) {
	var b apiKeyBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error", "Invalid JSON body.")
		return
	}
	if b.Name == nil || *b.Name == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
		return
	}
	permission := "full_access"
	if b.Permission != nil && *b.Permission != "" {
		permission = *b.Permission
	}
	if permission != "full_access" && permission != "sending_access" {
		WriteError(w, http.StatusUnprocessableEntity, "validation_error",
			"The `permission` field must be either `full_access` or `sending_access`.")
		return
	}
	domainID := ""
	if b.DomainID != nil && *b.DomainID != "" {
		domainID = *b.DomainID
		if permission != "sending_access" {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error",
				"The `domain_id` field can only be used with `sending_access` permission.")
			return
		}
		if _, ok := s.Collection(DomainsCollection).Get(domainID); !ok {
			WriteError(w, http.StatusUnprocessableEntity, "validation_error", "The `domain_id` does not match a domain.")
			return
		}
	}
	var raw [16]byte
	_, _ = rand.Read(raw[:]) // crypto/rand.Read never fails.
	token := "re_" + hex.EncodeToString(raw[:])
	id := s.Collection(APIKeysCollection).Create(map[string]any{
		"name":         *b.Name,
		"permission":   permission,
		"domain_id":    domainID,
		"token":        token,
		"created_at":   time.Now().UTC().Format("2006-01-02T15:04:05.000000+00:00"),
		"last_used_at": nil,
	})
	WriteJSON(w, http.StatusOK, map[string]any{"id": id, "token": token})
}

func apiKeyNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "API key not found")
}

// MarkAPIKeyUsed sets the key's last_used_at to now and reports whether it
// exists.
func (s *Server) MarkAPIKeyUsed(id string) bool {
	c := s.Collection(APIKeysCollection)
	k, ok := c.Get(id)
	if !ok {
		return false
	}
	k["last_used_at"] = time.Now().UTC().Format("2006-01-02T15:04:05.000000+00:00")
	c.Put(id, k)
	return true
}
