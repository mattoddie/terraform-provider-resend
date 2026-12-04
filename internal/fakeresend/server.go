// Package fakeresend is an in-process fake Resend API for acceptance tests,
// modelling authentication, cursor pagination, rate limiting and error
// shapes. Each area registers routes with Handle and keeps objects in a
// Collection.
package fakeresend

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
)

// APIKey is the only API key the fake accepts.
const APIKey = "re_fake_test_key" //nolint:gosec // G101: a made-up key for the in-process fake, not a credential

// HandlerFunc serves one route. s gives access to the fake's collections.
type HandlerFunc func(w http.ResponseWriter, r *http.Request, s *Server)

// RecordedRequest is a request the fake received, as sent by the client.
type RecordedRequest struct {
	Method string
	Path   string
	Query  url.Values
	Header http.Header
	Body   []byte
	// Status is the response status, or 0 while still being served.
	Status int
}

func (r RecordedRequest) clone() RecordedRequest {
	r.Query = cloneValues(r.Query)
	r.Header = r.Header.Clone()
	r.Body = bytes.Clone(r.Body)
	return r
}

func cloneValues(v url.Values) url.Values {
	return url.Values(http.Header(v).Clone())
}

type fault struct {
	method  string
	prefix  string
	status  int
	headers map[string]string
	body    string
	// after keeps the fault dormant until a matching request arrives; armed
	// records that it has.
	after *fault
	armed bool
}

// Server is a running fake Resend API.
type Server struct {
	ts  *httptest.Server
	mux *http.ServeMux

	mu          sync.Mutex
	collections map[string]*Collection[map[string]any]
	faults      []fault
	rateEvery   int
	count       int
	requests    []*RecordedRequest

	// domainTrackingCAA is set by EmitTrackingCAA.
	domainTrackingCAA bool
	// broadcastText is set by GenerateBroadcastText.
	broadcastText bool
	// contactFallbacks is set by ReturnPropertyFallbacks.
	contactFallbacks bool
	// automationConfigDefaults is set by SetAutomationConfigDefault.
	automationConfigDefaults map[string]any
	// importsStalled is set by StallContactImports.
	importsStalled bool
	// domainStalled holds lower-cased names from StallDomainVerification.
	domainStalled map[string]bool
	// domainFailUntil maps lower-cased names from FailDomainVerificationUntil
	// to the first verify request that succeeds.
	domainFailUntil map[string]int
}

// New starts a fake Resend API on a local port with every area's routes
// registered. Call Close when done.
func New() *Server {
	s := &Server{
		mux:         http.NewServeMux(),
		collections: map[string]*Collection[map[string]any]{},
	}
	registerDomains(s)
	registerAPIKeys(s)
	registerWebhooks(s)
	registerTemplates(s)
	registerTopics(s)
	registerContactProperties(s)
	registerSegments(s)
	registerContacts(s)
	registerBroadcasts(s)
	registerEvents(s)
	registerAutomations(s)
	registerSuppressions(s)
	registerInboxes(s)
	registerEmails(s)
	registerAccount(s)
	s.ts = httptest.NewServer(http.HandlerFunc(s.serveHTTP))
	return s
}

// URL returns the fake's base URL with the trailing slash the SDK requires.
func (s *Server) URL() string { return s.ts.URL + "/" }

// Close shuts the fake down.
func (s *Server) Close() { s.ts.Close() }

// Handle registers h for method and an http.ServeMux pattern ("/domains/{id}";
// read wildcards with r.PathValue). Duplicates panic, as with ServeMux.
func (s *Server) Handle(method, pattern string, h HandlerFunc) {
	s.mux.HandleFunc(method+" "+pattern, func(w http.ResponseWriter, r *http.Request) { h(w, r, s) })
}

// Collection returns the named collection of JSON-shaped objects, creating it
// on first use. Objects are deep-copied in and out, and Create and Put set
// each object's "id" (Paginate's cursor).
func (s *Server) Collection(name string) *Collection[map[string]any] {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.collections[name]
	if !ok {
		c = newMapCollection()
		s.collections[name] = c
	}
	return c
}

// Delete removes an object behind the provider's back, as a dashboard delete
// would, and reports whether it existed.
func (s *Server) Delete(collection, id string) bool {
	return s.Collection(collection).Delete(id)
}

// Patch merges JSON-shaped fields (see cloneMap) into an object behind the
// provider's back, as a dashboard edit would, and reports whether it existed.
func (s *Server) Patch(collection, id string, fields map[string]any) bool {
	c := s.Collection(collection)
	obj, ok := c.Get(id)
	if !ok {
		return false
	}
	for k, v := range fields {
		obj[k] = v
	}
	c.Put(id, obj)
	return true
}

// FailNext answers the next authenticated request matching method (empty for
// any) and pathPrefix (against the URL path, starting "/") with the given
// response instead of its handler. Faults are one-shot and queue in order. A
// non-empty body defaults Content-Type to application/json unless headers
// override it.
func (s *Server) FailNext(method, pathPrefix string, status int, headers map[string]string, body string) {
	s.addFault(method, pathPrefix, status, headers, body, nil)
}

// FailAfter is FailNext armed only once a request matching afterMethod and
// afterPrefix arrives, for example to fail the read-back after a write but
// not the identical refresh before it.
func (s *Server) FailAfter(afterMethod, afterPrefix, method, pathPrefix string, status int, headers map[string]string, body string) {
	s.addFault(method, pathPrefix, status, headers, body, &fault{method: afterMethod, prefix: afterPrefix})
}

// addFault queues a fault and its trigger under one lock.
func (s *Server) addFault(method, pathPrefix string, status int, headers map[string]string, body string, after *fault) {
	h := make(map[string]string, len(headers))
	for k, v := range headers {
		h[k] = v
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults = append(s.faults, fault{method: method, prefix: pathPrefix, status: status, headers: h, body: body, after: after})
}

// RateLimitEvery answers every n-th request from now, retries included, with
// a 429 rate_limit_exceeded and retry-after: 0. n <= 0 turns it off; n == 1
// rejects everything.
func (s *Server) RateLimitEvery(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rateEvery = max(n, 0)
	s.count = 0
}

// Requests returns copies of every request so far, rejected ones included, in
// arrival order.
func (s *Server) Requests() []RecordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RecordedRequest, len(s.requests))
	for i, r := range s.requests {
		out[i] = r.clone()
	}
	return out
}

// ResetRequests forgets the recorded requests.
func (s *Server) ResetRequests() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = nil
}

func (s *Server) serveHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "Could not read the request body.")
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))

	rec := &RecordedRequest{
		Method: r.Method,
		Path:   r.URL.Path,
		Query:  cloneValues(r.URL.Query()),
		Header: r.Header.Clone(),
		Body:   bytes.Clone(body),
	}
	s.mu.Lock()
	s.requests = append(s.requests, rec)
	limited := false
	if s.rateEvery > 0 {
		s.count++
		limited = s.count%s.rateEvery == 0
	}
	s.mu.Unlock()

	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	defer func() {
		s.mu.Lock()
		rec.Status = sw.status
		s.mu.Unlock()
	}()
	w = sw

	if limited {
		w.Header().Set("Retry-After", "0")
		WriteError(w, http.StatusTooManyRequests, "rate_limit_exceeded",
			"Too many requests. You can only make 2 requests per second.")
		return
	}

	switch auth := r.Header.Get("Authorization"); {
	case auth == "":
		WriteError(w, http.StatusUnauthorized, "missing_api_key", "Missing API key in the authorization header.")
		return
	case auth != "Bearer "+APIKey:
		WriteError(w, http.StatusForbidden, "validation_error", "API key is invalid")
		return
	}
	if r.Header.Get("User-Agent") == "" {
		WriteError(w, http.StatusForbidden, "missing_user_agent", "Missing `User-Agent` header.")
		return
	}

	if f, ok := s.takeFault(r); ok {
		for k, v := range f.headers {
			w.Header().Set(k, v)
		}
		if f.body != "" && w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(f.status)
		_, _ = io.WriteString(w, f.body)
		return
	}

	s.route(w, r)
}

// route serves r from the registered routes, turning ServeMux's plain-text
// 404 and 405 into JSON errors in Resend's shape.
func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	h, pattern := s.mux.Handler(r)
	if pattern != "" {
		// Serve through the mux, not h, so r.PathValue works in handlers.
		s.mux.ServeHTTP(w, r)
		return
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	if rec.Code == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", rec.Header().Get("Allow"))
		WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Method "+r.Method+" is not allowed for this endpoint.")
		return
	}
	WriteError(w, http.StatusNotFound, "not_found", "The requested endpoint does not exist.")
}

func (s *Server) takeFault(r *http.Request) (fault, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, f := range s.faults {
		if f.after != nil && !f.armed {
			if (f.after.method == "" || f.after.method == r.Method) && strings.HasPrefix(r.URL.Path, f.after.prefix) {
				s.faults[i].armed = true
			}
			continue
		}
		if (f.method == "" || f.method == r.Method) && strings.HasPrefix(r.URL.Path, f.prefix) {
			s.faults = append(s.faults[:i:i], s.faults[i+1:]...)
			return f, true
		}
	}
	return fault{}, false
}

// WriteJSON writes v as a JSON response with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes an error in Resend's shape:
// {"statusCode":..,"name":..,"message":..}.
func WriteError(w http.ResponseWriter, status int, name, message string) {
	WriteJSON(w, status, map[string]any{"statusCode": status, "name": name, "message": message})
}

// statusWriter remembers the status a handler wrote, for RecordedRequest.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Seed stores obj in the named collection as if created through the API and
// returns its id (obj["id"] if a non-empty string, else a new one). Use it
// for objects the provider only reads (emails, logs, OAuth grants, usage).
func (s *Server) Seed(collection string, obj map[string]any) string {
	id, _ := obj["id"].(string)
	if id == "" {
		id = NewID()
	}
	s.Collection(collection).Put(id, obj)
	return id
}
