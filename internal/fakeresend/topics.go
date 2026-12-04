package fakeresend

import (
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// TopicsCollection holds topics.
const TopicsCollection = "topics"

const (
	topicNameMax        = 50
	topicDescriptionMax = 200
)

// topicBody is the JSON body of POST /topics and PATCH /topics/{id}.
type topicBody struct {
	Name                *string `json:"name"`
	Description         *string `json:"description"`
	DefaultSubscription *string `json:"default_subscription"`
	Visibility          *string `json:"visibility"`
}

// registerTopics serves the topic endpoints, modelling the real API:
//
//   - POST /topics takes name (at most 50), default_subscription (opt_in or
//     opt_out), optional description (at most 200) and visibility (public or
//     private, default private), and returns only {object, id};
//   - GET and list items carry {id, name, description, default_subscription,
//     visibility, created_at}; description is null when unset;
//   - PATCH changes name, description (null or "" clears it) and visibility,
//     returning {object, id}; default_subscription is ignored;
//   - names are not unique.
func registerTopics(s *Server) {
	s.Handle(http.MethodPost, "/topics", createTopic)
	s.Handle(http.MethodGet, "/topics", func(w http.ResponseWriter, r *http.Request, s *Server) {
		WriteList(w, r, s.Collection(TopicsCollection).List())
	})
	s.Handle(http.MethodGet, "/topics/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		t, ok := s.Collection(TopicsCollection).Get(r.PathValue("id"))
		if !ok {
			topicNotFound(w)
			return
		}
		t["object"] = "topic"
		WriteJSON(w, http.StatusOK, t)
	})
	s.Handle(http.MethodPatch, "/topics/{id}", updateTopic)
	s.Handle(http.MethodDelete, "/topics/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if !s.Collection(TopicsCollection).Delete(id) {
			topicNotFound(w)
			return
		}
		WriteJSON(w, http.StatusOK, map[string]any{"object": "topic", "id": id, "deleted": true})
	})
}

func topicNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Topic not found")
}

// checkTopicFields validates the fields of b that are present.
func checkTopicFields(b topicBody) *Error {
	switch {
	case b.Name != nil && (*b.Name == "" || len([]rune(*b.Name)) > topicNameMax):
		return validationError("The `name` field must be between 1 and 50 characters.")
	case b.Description != nil && len([]rune(*b.Description)) > topicDescriptionMax:
		return validationError("The `description` field must be at most 200 characters.")
	case b.Visibility != nil && *b.Visibility != "public" && *b.Visibility != "private":
		return validationError("The `visibility` field must be `public` or `private`.")
	}
	return nil
}

func createTopic(w http.ResponseWriter, r *http.Request, s *Server) {
	var b topicBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Name == nil {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
		return
	}
	if b.DefaultSubscription == nil {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `default_subscription` field.")
		return
	}
	if *b.DefaultSubscription != "opt_in" && *b.DefaultSubscription != "opt_out" {
		validationError("The `default_subscription` field must be `opt_in` or `opt_out`.").Write(w)
		return
	}
	if e := checkTopicFields(b); e != nil {
		e.Write(w)
		return
	}
	visibility := "private"
	if b.Visibility != nil {
		visibility = *b.Visibility
	}
	id := s.Collection(TopicsCollection).Create(map[string]any{
		"name": *b.Name, "description": strOrNil(b.Description), "default_subscription": *b.DefaultSubscription,
		"visibility": visibility, "created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "topic", "id": id})
}

func updateTopic(w http.ResponseWriter, r *http.Request, s *Server) {
	id := r.PathValue("id")
	t, ok := s.Collection(TopicsCollection).Get(id)
	if !ok {
		topicNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var b topicBody
	if err != nil || json.Unmarshal(raw, &b) != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	var present map[string]json.RawMessage
	_ = json.Unmarshal(raw, &present)
	if string(present["name"]) == "null" || string(present["visibility"]) == "null" {
		validationError("The `name` and `visibility` fields cannot be null.").Write(w)
		return
	}
	if e := checkTopicFields(b); e != nil {
		e.Write(w)
		return
	}
	if b.Name != nil {
		t["name"] = *b.Name
	}
	if b.Visibility != nil {
		t["visibility"] = *b.Visibility
	}
	if _, has := present["description"]; has {
		t["description"] = strOrNil(b.Description)
	}
	s.Collection(TopicsCollection).Put(id, t)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "topic", "id": id})
}
