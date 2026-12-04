package fakeresend

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// SegmentsCollection holds segments.
const SegmentsCollection = "segments"

// segmentBody is the JSON body of POST and PATCH /segments. filter is raw to
// tell null from an object.
type segmentBody struct {
	Name   *string         `json:"name"`
	Filter json.RawMessage `json:"filter"`
}

// registerSegments serves the segment endpoints, modelling the real API:
//
//   - POST /segments takes name and optional filter (object or null), and
//     returns {object, id, name};
//   - GET /segments/{id} carries {id, name, filter, created_at}; filter is
//     null when unset, with keys sorted (stored decoded);
//   - list items carry {id, name, created_at}, without filter;
//   - PATCH changes only name (required) and returns {object, id};
//   - deleting a segment removes its contacts from it.
func registerSegments(s *Server) {
	s.Handle(http.MethodPost, "/segments", createSegment)
	s.Handle(http.MethodGet, "/segments", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, seg := range s.Collection(SegmentsCollection).List() {
			delete(seg, "filter")
			seg["object"] = "segment"
			items = append(items, seg)
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/segments/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		seg, ok := s.Collection(SegmentsCollection).Get(r.PathValue("id"))
		if !ok {
			segmentNotFound(w)
			return
		}
		seg["object"] = "segment"
		WriteJSON(w, http.StatusOK, seg)
	})
	s.Handle(http.MethodGet, "/segments/{id}/contacts", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if _, ok := s.Collection(SegmentsCollection).Get(id); !ok {
			segmentNotFound(w)
			return
		}
		var items []map[string]any
		for _, c := range s.Collection(ContactsCollection).List() {
			if _, member := s.Collection(ContactSegmentsCollection).Get(membershipID(c["id"].(string), id)); member {
				items = append(items, contactListItem(c))
			}
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodPatch, "/segments/{id}", updateSegment)
	s.Handle(http.MethodDelete, "/segments/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := r.PathValue("id")
		if !s.Collection(SegmentsCollection).Delete(id) {
			segmentNotFound(w)
			return
		}
		deleteMemberships(s, ContactSegmentsCollection, func(m map[string]any) bool { return m["segment_id"] == id })
		WriteJSON(w, http.StatusOK, map[string]any{"object": "segment", "id": id, "deleted": true})
	})
}

func segmentNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not_found", "Segment not found")
}

func createSegment(w http.ResponseWriter, r *http.Request, s *Server) {
	var b segmentBody
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Name == nil || strings.TrimSpace(*b.Name) == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
		return
	}
	var filter any
	if len(b.Filter) > 0 && string(b.Filter) != "null" {
		var obj map[string]any
		if err := json.Unmarshal(b.Filter, &obj); err != nil {
			validationError("The `filter` field must be an object.").Write(w)
			return
		}
		filter = obj
	}
	id := s.Collection(SegmentsCollection).Create(map[string]any{
		"name": *b.Name, "filter": filter, "created_at": time.Now().UTC().Format("2006-01-02 15:04:05.999999-07"),
	})
	WriteJSON(w, http.StatusOK, map[string]any{"object": "segment", "id": id, "name": *b.Name})
}

func updateSegment(w http.ResponseWriter, r *http.Request, s *Server) {
	id := r.PathValue("id")
	seg, ok := s.Collection(SegmentsCollection).Get(id)
	if !ok {
		segmentNotFound(w)
		return
	}
	raw, err := io.ReadAll(r.Body)
	var b segmentBody
	if err != nil || json.Unmarshal(raw, &b) != nil {
		validationError("Invalid JSON body.").Write(w)
		return
	}
	if b.Name == nil || strings.TrimSpace(*b.Name) == "" {
		WriteError(w, http.StatusUnprocessableEntity, "missing_required_field", "Missing `name` field.")
		return
	}
	seg["name"] = *b.Name
	s.Collection(SegmentsCollection).Put(id, seg)
	WriteJSON(w, http.StatusOK, map[string]any{"object": "segment", "id": id})
}
