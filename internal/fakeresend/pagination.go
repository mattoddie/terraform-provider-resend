package fakeresend

import (
	"net/http"
	"strconv"
)

const (
	defaultPageLimit = 20
	maxPageLimit     = 100
)

// Error is an API error a handler should send, in Resend's shape.
type Error struct {
	Status  int
	Name    string
	Message string
}

func (e *Error) Error() string { return e.Name + ": " + e.Message }

// Write sends the error as the response.
func (e *Error) Write(w http.ResponseWriter) { WriteError(w, e.Status, e.Name, e.Message) }

// validationError is a 422 validation_error with the given message.
func validationError(message string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Name: "validation_error", Message: message}
}

// Paginate returns one page in Resend's list envelope
// {"object":"list","has_more":..,"data":[..]}, following the request's
// cursor parameters as the real API does. items are given oldest first (as
// Collection.List returns them) and served newest first:
//
//   - limit: 1–100, default 20;
//   - no cursor: the newest items;
//   - after=<id>: the older items after that id;
//   - before=<id>: the newer items immediately before that id;
//   - after and before together are rejected.
//
// has_more reports more items in the paging direction. Items need an "id".
// An unknown cursor yields an empty page. Invalid parameters return a 422
// validation_error *Error; WriteList sends either outcome.
func Paginate(r *http.Request, oldestFirst []map[string]any) (map[string]any, *Error) {
	items := make([]map[string]any, len(oldestFirst))
	for i, v := range oldestFirst {
		items[len(items)-1-i] = v
	}

	q := r.URL.Query()
	limit := defaultPageLimit
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > maxPageLimit {
			return nil, &Error{
				Status:  http.StatusUnprocessableEntity,
				Name:    "validation_error",
				Message: "The `limit` parameter must be a number between 1 and 100.",
			}
		}
		limit = n
	}
	after, before := q.Get("after"), q.Get("before")
	if after != "" && before != "" {
		return nil, &Error{
			Status:  http.StatusUnprocessableEntity,
			Name:    "validation_error",
			Message: "The `after` and `before` parameters cannot be used together.",
		}
	}

	var page []map[string]any
	var hasMore bool
	switch {
	case before != "":
		end := indexOf(items, before)
		if end < 0 {
			end = 0
		}
		start := max(end-limit, 0)
		page, hasMore = items[start:end], start > 0
	default:
		start := 0
		if after != "" {
			start = indexOf(items, after) + 1
			if start == 0 {
				start = len(items)
			}
		}
		end := min(start+limit, len(items))
		page, hasMore = items[start:end], end < len(items)
	}

	data := make([]any, len(page))
	for i, v := range page {
		data[i] = v
	}
	return map[string]any{"object": "list", "has_more": hasMore, "data": data}, nil
}

// WriteList writes one page of items, given oldest first (see Paginate), or
// the validation error.
func WriteList(w http.ResponseWriter, r *http.Request, items []map[string]any) {
	page, err := Paginate(r, items)
	if err != nil {
		err.Write(w)
		return
	}
	WriteJSON(w, http.StatusOK, page)
}

func indexOf(items []map[string]any, id string) int {
	for i, v := range items {
		if v["id"] == id {
			return i
		}
	}
	return -1
}
