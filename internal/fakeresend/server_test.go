package fakeresend

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// do sends a request to s with the fake's key and a User-Agent unless the
// caller overrides them through hdr (an empty value removes the header).
func do(t *testing.T, s *Server, method, path string, hdr map[string]string, body string) (*http.Response, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, s.URL()+strings.TrimPrefix(path, "/"), strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+APIKey)
	req.Header.Set("User-Agent", "fakeresend-test")
	for k, v := range hdr {
		if v == "" {
			// A present but empty User-Agent stops net/http adding its default.
			req.Header[http.CanonicalHeaderKey(k)] = []string{""}
			if k != "User-Agent" {
				req.Header.Del(k)
			}
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s: body is not a JSON object: %q", method, path, raw)
		}
	}
	return resp, out
}

func newServer(t *testing.T) *Server {
	t.Helper()
	s := New()
	t.Cleanup(s.Close)
	s.Handle(http.MethodGet, "/things", func(w http.ResponseWriter, r *http.Request, s *Server) {
		WriteList(w, r, s.Collection("things").List())
	})
	s.Handle(http.MethodGet, "/things/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		v, ok := s.Collection("things").Get(r.PathValue("id"))
		if !ok {
			WriteError(w, http.StatusNotFound, "not_found", "Thing not found")
			return
		}
		WriteJSON(w, http.StatusOK, v)
	})
	return s
}

func TestURLHasTrailingSlash(t *testing.T) {
	s := newServer(t)
	if !strings.HasSuffix(s.URL(), "/") {
		t.Fatalf("URL() = %q, want a trailing slash (the SDK requires one)", s.URL())
	}
}

func TestAuthRequired(t *testing.T) {
	s := newServer(t)

	resp, body := do(t, s, http.MethodGet, "things", map[string]string{"Authorization": ""}, "")
	if resp.StatusCode != http.StatusUnauthorized || body["name"] != "missing_api_key" {
		t.Errorf("no key: got %d %v, want 401 missing_api_key", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("error content type = %q, want application/json", ct)
	}

	resp, body = do(t, s, http.MethodGet, "things", map[string]string{"Authorization": "Bearer re_wrong"}, "")
	if resp.StatusCode != http.StatusForbidden || body["name"] != "validation_error" || body["message"] != "API key is invalid" {
		t.Errorf("wrong key: got %d %v, want 403 validation_error \"API key is invalid\"", resp.StatusCode, body)
	}

	resp, body = do(t, s, http.MethodGet, "things", map[string]string{"User-Agent": ""}, "")
	if resp.StatusCode != http.StatusForbidden || body["name"] != "missing_user_agent" {
		t.Errorf("no user agent: got %d %v, want 403 missing_user_agent", resp.StatusCode, body)
	}
	if body["statusCode"] != float64(http.StatusForbidden) || body["message"] == "" {
		t.Errorf("error body should carry statusCode and message: %v", body)
	}

	resp, _ = do(t, s, http.MethodGet, "things", nil, "")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("authenticated: got %d, want 200", resp.StatusCode)
	}
}

func TestUnknownRouteIs404JSON(t *testing.T) {
	s := newServer(t)
	resp, body := do(t, s, http.MethodGet, "nope", nil, "")
	if resp.StatusCode != http.StatusNotFound || body["name"] != "not_found" {
		t.Errorf("got %d %v, want 404 not_found", resp.StatusCode, body)
	}
}

func TestWrongMethodIs405JSON(t *testing.T) {
	s := newServer(t)
	resp, body := do(t, s, http.MethodDelete, "things", nil, "")
	if resp.StatusCode != http.StatusMethodNotAllowed || body["name"] != "method_not_allowed" {
		t.Errorf("got %d %v, want 405 method_not_allowed", resp.StatusCode, body)
	}
	if allow := resp.Header.Get("Allow"); !strings.Contains(allow, http.MethodGet) {
		t.Errorf("Allow = %q, want it to list GET", allow)
	}
}

func ids(t *testing.T, page map[string]any) []string {
	t.Helper()
	data, ok := page["data"].([]any)
	if !ok {
		t.Fatalf("page has no data array: %v", page)
	}
	out := make([]string, 0, len(data))
	for _, d := range data {
		out = append(out, d.(map[string]any)["id"].(string))
	}
	return out
}

func TestPaginate_LimitAfterBefore(t *testing.T) {
	s := newServer(t)
	c := s.Collection("things")
	// Resend lists newest first, so all holds the ids newest first.
	var all []string
	for i := range 25 {
		all = append([]string{c.Create(map[string]any{"name": fmt.Sprint(i)})}, all...)
	}

	type want struct {
		ids     []string
		hasMore bool
	}
	for _, tc := range []struct {
		query string
		want  want
	}{
		{"", want{all[:20], true}},
		{"?limit=100", want{all, false}},
		{"?limit=25", want{all, false}},
		{"?limit=10", want{all[:10], true}},
		{"?limit=10&after=" + all[9], want{all[10:20], true}},
		{"?limit=10&after=" + all[19], want{all[20:], false}},
		{"?limit=10&after=" + all[24], want{[]string{}, false}},
		{"?limit=10&before=" + all[20], want{all[10:20], true}},
		{"?limit=10&before=" + all[10], want{all[:10], false}},
		{"?limit=10&before=" + all[5], want{all[:5], false}},
	} {
		resp, page := do(t, s, http.MethodGet, "things"+tc.query, nil, "")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%q: status %d %v", tc.query, resp.StatusCode, page)
			continue
		}
		if page["object"] != "list" {
			t.Errorf("%q: object = %v, want list", tc.query, page["object"])
		}
		if got := ids(t, page); strings.Join(got, ",") != strings.Join(tc.want.ids, ",") {
			t.Errorf("%q: got %d ids %v, want %d %v", tc.query, len(got), got, len(tc.want.ids), tc.want.ids)
		}
		if page["has_more"] != tc.want.hasMore {
			t.Errorf("%q: has_more = %v, want %v", tc.query, page["has_more"], tc.want.hasMore)
		}
	}

	for _, q := range []string{"limit=0", "limit=101", "limit=abc", "after=x&before=y"} {
		resp, body := do(t, s, http.MethodGet, "things?"+q, nil, "")
		if resp.StatusCode != http.StatusUnprocessableEntity || body["name"] != "validation_error" {
			t.Errorf("%q: got %d %v, want 422 validation_error", q, resp.StatusCode, body)
		}
	}
}

func TestFailNext_OneShot(t *testing.T) {
	s := newServer(t)
	id := s.Collection("things").Create(map[string]any{"name": "a"})

	s.FailNext(http.MethodGet, "/things/", http.StatusInternalServerError,
		map[string]string{"X-Fault": "yes"}, `{"statusCode":500,"name":"application_error","message":"boom"}`)

	// A request that does not match the method and prefix passes through.
	if resp, _ := do(t, s, http.MethodGet, "things", nil, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("non-matching request: status %d, want 200", resp.StatusCode)
	}
	resp, body := do(t, s, http.MethodGet, "things/"+id, nil, "")
	if resp.StatusCode != http.StatusInternalServerError || body["name"] != "application_error" || resp.Header.Get("X-Fault") != "yes" {
		t.Fatalf("matching request: got %d %v %v, want the injected 500", resp.StatusCode, body, resp.Header)
	}
	if resp, _ := do(t, s, http.MethodGet, "things/"+id, nil, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("second request: status %d, want 200 (fault is one-shot)", resp.StatusCode)
	}

	// An empty method matches any method; faults queue in order.
	s.FailNext("", "/things", http.StatusConflict, nil, "")
	s.FailNext("", "/things", http.StatusBadGateway, nil, "")
	if resp, _ := do(t, s, http.MethodGet, "things", nil, ""); resp.StatusCode != http.StatusConflict {
		t.Errorf("first queued fault: status %d, want 409", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodGet, "things", nil, ""); resp.StatusCode != http.StatusBadGateway {
		t.Errorf("second queued fault: status %d, want 502", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodGet, "things", nil, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("after faults: status %d, want 200", resp.StatusCode)
	}
}

func TestFailAfter_WaitsForTrigger(t *testing.T) {
	s := newServer(t)
	id := s.Collection("things").Create(map[string]any{"name": "a"})
	s.FailAfter(http.MethodPatch, "/things/", http.MethodGet, "/things/", http.StatusInternalServerError, nil, "")

	// Reads before the trigger pass, and the trigger itself is not failed.
	if resp, _ := do(t, s, http.MethodGet, "things/"+id, nil, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("read before the trigger: status %d, want 200", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodPatch, "things/"+id, nil, `{}`); resp.StatusCode == http.StatusInternalServerError {
		t.Fatalf("the trigger was failed")
	}
	if resp, _ := do(t, s, http.MethodGet, "things/"+id, nil, ""); resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("read after the trigger: status %d, want 500", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodGet, "things/"+id, nil, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("next read: status %d, want 200 (one-shot)", resp.StatusCode)
	}
}

func TestRateLimitEvery(t *testing.T) {
	s := newServer(t)
	s.RateLimitEvery(3)
	var got []int
	for range 7 {
		resp, body := do(t, s, http.MethodGet, "things", nil, "")
		got = append(got, resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests {
			if resp.Header.Get("Retry-After") != "0" || body["name"] != "rate_limit_exceeded" {
				t.Errorf("429 should carry retry-after: 0 and rate_limit_exceeded, got %v %v", resp.Header, body)
			}
		}
	}
	want := []int{200, 200, 429, 200, 200, 429, 200}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
	var recorded []int
	for _, r := range s.Requests() {
		recorded = append(recorded, r.Status)
	}
	if fmt.Sprint(recorded) != fmt.Sprint(want) {
		t.Errorf("recorded statuses = %v, want %v", recorded, want)
	}

	s.RateLimitEvery(0)
	for range 4 {
		if resp, _ := do(t, s, http.MethodGet, "things", nil, ""); resp.StatusCode != http.StatusOK {
			t.Fatalf("rate limiting disabled: status %d", resp.StatusCode)
		}
	}
}

func TestRequestsRecorded(t *testing.T) {
	s := newServer(t)
	do(t, s, http.MethodPost, "things?x=1", map[string]string{"Content-Type": "application/json"}, `{"a":1}`)
	do(t, s, http.MethodGet, "things", map[string]string{"Authorization": ""}, "")

	reqs := s.Requests()
	if len(reqs) != 2 {
		t.Fatalf("recorded %d requests, want 2 (unauthenticated ones too)", len(reqs))
	}
	r := reqs[0]
	if r.Method != http.MethodPost || r.Path != "/things" || r.Query.Get("x") != "1" ||
		string(r.Body) != `{"a":1}` || r.Header.Get("Content-Type") != "application/json" {
		t.Errorf("recorded %+v", r)
	}

	reqs[0].Body[0] = 'X'
	if string(s.Requests()[0].Body) != `{"a":1}` {
		t.Error("Requests must return copies")
	}

	s.ResetRequests()
	if n := len(s.Requests()); n != 0 {
		t.Errorf("after reset: %d requests", n)
	}
}

var uuidV4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestCollection_CRUD(t *testing.T) {
	c := NewCollection[string]()
	a := c.Create("a")
	b := c.Create("b")
	if !uuidV4.MatchString(a) || a == b {
		t.Fatalf("ids %q, %q should be distinct UUIDv4s", a, b)
	}
	if v, ok := c.Get(a); !ok || v != "a" {
		t.Errorf("Get(a) = %q, %v", v, ok)
	}
	if _, ok := c.Get("missing"); ok {
		t.Error("Get(missing) should report false")
	}

	c.Put(a, "a2")
	c.Put("custom", "c")
	if got := c.List(); fmt.Sprint(got) != "[a2 b c]" {
		t.Errorf("List() = %v, want insertion order [a2 b c]", got)
	}

	id, v, ok := c.Find(func(s string) bool { return strings.HasPrefix(s, "b") })
	if !ok || id != b || v != "b" {
		t.Errorf("Find = %q %q %v", id, v, ok)
	}
	if _, _, ok := c.Find(func(string) bool { return false }); ok {
		t.Error("Find with no match should report false")
	}

	if !c.Delete(a) || c.Delete(a) {
		t.Error("Delete should report true once, then false")
	}
	if got := c.List(); fmt.Sprint(got) != "[b c]" {
		t.Errorf("after delete: List() = %v", got)
	}
	c.Put(a, "back")
	if got := c.List(); fmt.Sprint(got) != "[b c back]" {
		t.Errorf("re-put after delete goes last: List() = %v", got)
	}
}

func TestCollection_MapsAreCopied(t *testing.T) {
	s := newServer(t)
	c := s.Collection("things")
	if s.Collection("things") != c {
		t.Fatal("Collection should return the same collection for a name")
	}
	in := map[string]any{"name": "a", "tags": []any{"x"}, "nested": map[string]any{"k": "v"}}
	id := c.Create(in)
	in["name"] = "mutated"

	got, _ := c.Get(id)
	if got["name"] != "a" || got["id"] != id {
		t.Errorf("Create must store a copy stamped with its id, got %v", got)
	}
	if _, ok := in["id"]; ok {
		t.Error("Create must not modify the caller's map")
	}
	c.Put("chosen", map[string]any{"id": "other"})
	if v, _ := c.Get("chosen"); v["id"] != "chosen" {
		t.Errorf("Put must set id to the key, got %v", v)
	}
	got["nested"].(map[string]any)["k"] = "mutated"
	got["tags"].([]any)[0] = "mutated"
	again, _ := c.Get(id)
	if again["nested"].(map[string]any)["k"] != "v" || again["tags"].([]any)[0] != "x" {
		t.Error("Get must return a deep copy")
	}
	list := c.List()
	list[0]["name"] = "mutated"
	if len(list) != 2 {
		t.Fatalf("List() has %d items, want 2", len(list))
	}
	if v, _ := c.Get(id); v["name"] != "a" {
		t.Error("List must return copies")
	}
}

func TestServerDelete(t *testing.T) {
	s := newServer(t)
	id := s.Collection("things").Create(map[string]any{"name": "a"})
	if !s.Delete("things", id) {
		t.Fatal("Delete should report true for an existing object")
	}
	if resp, _ := do(t, s, http.MethodGet, "things/"+id, nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("after Delete: status %d, want 404", resp.StatusCode)
	}
	if s.Delete("things", id) {
		t.Error("second Delete should report false")
	}
}

func TestConcurrentRequests(t *testing.T) {
	s := newServer(t)
	s.Handle(http.MethodPost, "/things", func(w http.ResponseWriter, r *http.Request, s *Server) {
		id := s.Collection("things").Create(map[string]any{})
		WriteJSON(w, http.StatusCreated, map[string]any{"id": id})
	})
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			req, _ := http.NewRequest(http.MethodPost, s.URL()+"things", strings.NewReader("{}"))
			req.Header.Set("Authorization", "Bearer "+APIKey)
			req.Header.Set("User-Agent", "fakeresend-test")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			_ = resp.Body.Close()
		})
	}
	wg.Wait()
	if n := len(s.Collection("things").List()); n != 50 {
		t.Errorf("created %d, want 50", n)
	}
	if n := len(s.Requests()); n != 50 {
		t.Errorf("recorded %d, want 50", n)
	}
}

// TestFailAfter_ConcurrentRegistration checks that FailAfter attaches its
// trigger to its own fault even while other goroutines add faults.
func TestFailAfter_ConcurrentRegistration(t *testing.T) {
	s := New()
	defer s.Close()
	const n = 2000
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(2)
		go func() {
			defer wg.Done()
			s.FailAfter("POST", "/trigger", "GET", fmt.Sprintf("/after/%d", i), 500, nil, "")
		}()
		go func() {
			defer wg.Done()
			s.FailNext("GET", fmt.Sprintf("/plain/%d", i), 500, nil, "")
		}()
	}
	wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.faults) != 2*n {
		t.Fatalf("%d faults, want %d", len(s.faults), 2*n)
	}
	for _, f := range s.faults {
		gated := f.after != nil
		if strings.HasPrefix(f.prefix, "/after/") != gated {
			t.Fatalf("fault for %s: has trigger = %v", f.prefix, gated)
		}
	}
}

// TestCloneValue_RejectsUnsupportedTypes checks that storing a mutable value
// the store cannot deep-copy fails loudly instead of being shared.
func TestCloneValue_RejectsUnsupportedTypes(t *testing.T) {
	for name, v := range map[string]any{
		"map[string]string": map[string]string{"a": "b"},
		"[]int":             []int{1},
		"pointer":           new(string),
		"struct":            struct{ A string }{"a"},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("cloneValue(%T) did not panic", v)
				}
			}()
			cloneValue(v)
		})
	}
	for _, v := range []any{nil, "s", true, 1, int64(1), 1.5, json.Number("1")} {
		if got := cloneValue(v); got != v {
			t.Errorf("cloneValue(%#v) = %#v", v, got)
		}
	}
}
