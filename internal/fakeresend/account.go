package fakeresend

import (
	"net/http"
	"strings"
	"time"
)

// UsageCollection holds the usage GET /usage returns: its first object, or
// defaultUsage when it is empty.
const UsageCollection = "usage"

// LogsCollection holds API request log entries, seeded with Seed.
const LogsCollection = "logs"

// OAuthGrantsCollection holds OAuth grants, seeded with Seed.
const OAuthGrantsCollection = "oauth_grants"

// allMetrics are the metrics GET /emails/metrics computes by default.
var allMetrics = []string{
	"received", "delivered", "complained", "suppressed", "bounced", "bounced_transient", "bounced_permanent",
	"bounced_undetermined", "opened", "clicked", "unsubscribed", "delivery_delayed", "failed", "sent",
	"unique_opened", "unique_clicked", "delivery_rate", "open_rate", "click_rate", "bounce_rate",
	"complaint_rate", "unsubscribe_rate",
}

// defaultUsage is a free plan's usage with nothing used.
func defaultUsage() map[string]any {
	period := func(limit int) map[string]any {
		return map[string]any{"used": 0, "limit": limit, "sent": 0, "received": 0, "resets_at": "2027-01-01T00:00:00Z"}
	}
	return map[string]any{
		"object":          "usage",
		"emails":          map[string]any{"daily": period(100), "monthly": period(3000)},
		"contacts":        map[string]any{"used": 0, "limit": 1000},
		"segments":        map[string]any{"used": 0, "limit": 3},
		"broadcasts":      map[string]any{"used": 0, "limit": nil},
		"ai_credits":      map[string]any{"used": 0, "limit": 50, "next_increase_at": nil},
		"automation_runs": map[string]any{"used": 0, "limit": 1000, "resets_at": "2027-01-01T00:00:00Z"},
		"domains":         map[string]any{"used": 0, "limit": 1},
		"rate_limit":      map[string]any{"limit": 2, "duration": "1s"},
	}
}

// registerAccount serves the account-level endpoints:
//
//   - GET /usage returns the seeded usage or defaultUsage;
//   - GET /emails/metrics echoes its query with the API's defaults (dates as
//     timestamps). Totals are 0 except sent (emails in the fake); the period
//     dimension gives one row for start_date, no dimensions no data;
//   - GET /logs lists entries without bodies; GET /logs/{id} includes them;
//   - GET /oauth/grants lists grants; DELETE /oauth/grants/{id} revokes one,
//     setting revoked_at and revoked_reason.
func registerAccount(s *Server) {
	s.Handle(http.MethodGet, "/usage", func(w http.ResponseWriter, r *http.Request, s *Server) {
		u := defaultUsage()
		if seeded := s.Collection(UsageCollection).List(); len(seeded) > 0 {
			u = seeded[0]
			delete(u, "id")
			u["object"] = "usage"
		}
		WriteJSON(w, http.StatusOK, u)
	})
	s.Handle(http.MethodGet, "/emails/metrics", emailMetrics)
	s.Handle(http.MethodGet, "/logs", func(w http.ResponseWriter, r *http.Request, s *Server) {
		var items []map[string]any
		for _, l := range s.Collection(LogsCollection).List() {
			delete(l, "request_body")
			delete(l, "response_body")
			items = append(items, l)
		}
		WriteList(w, r, items)
	})
	s.Handle(http.MethodGet, "/logs/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		l, ok := s.Collection(LogsCollection).Get(r.PathValue("id"))
		if !ok {
			WriteError(w, http.StatusNotFound, "not_found", "Log not found")
			return
		}
		l["object"] = "log"
		WriteJSON(w, http.StatusOK, l)
	})
	s.Handle(http.MethodGet, "/oauth/grants", func(w http.ResponseWriter, r *http.Request, s *Server) {
		WriteList(w, r, s.Collection(OAuthGrantsCollection).List())
	})
	s.Handle(http.MethodDelete, "/oauth/grants/{id}", func(w http.ResponseWriter, r *http.Request, s *Server) {
		c := s.Collection(OAuthGrantsCollection)
		id := r.PathValue("id")
		g, ok := c.Get(id)
		if !ok {
			WriteError(w, http.StatusNotFound, "not_found", "OAuth grant not found")
			return
		}
		if g["revoked_at"] == nil {
			g["revoked_at"] = time.Now().UTC().Format("2006-01-02 15:04:05.999999-07")
			g["revoked_reason"] = "revoked_by_user"
			c.Put(id, g)
		}
		WriteJSON(w, http.StatusOK, map[string]any{
			"object": "oauth_grant", "id": id, "revoked_at": g["revoked_at"], "revoked_reason": g["revoked_reason"],
		})
	})
}

func emailMetrics(w http.ResponseWriter, r *http.Request, s *Server) {
	q := r.URL.Query()
	list := func(k string) []string {
		if v := q.Get(k); v != "" {
			return strings.Split(v, ",")
		}
		return nil
	}
	metrics, dimensions := list("metrics"), list("dimensions")
	if metrics == nil {
		metrics = allMetrics
	}
	if dimensions == nil {
		dimensions = []string{}
	}
	if (q.Has("email_id") || contains(dimensions, "email")) && (q.Has("broadcast_id") || contains(dimensions, "broadcast")) {
		validationError("The `email` dimension and `email_id` cannot be combined with `broadcast`.").Write(w)
		return
	}
	end := q.Get("end_date")
	if end == "" {
		end = time.Now().UTC().Format("2006-01-02")
	}
	start := q.Get("start_date")
	if start == "" {
		start = "2026-11-28"
	}
	// The API echoes dates as timestamps.
	if len(start) == len("2006-01-02") {
		start += "T00:00:00.000Z"
	}
	if len(end) == len("2006-01-02") {
		end += "T23:59:59.999Z"
	}
	granularity := q.Get("granularity")
	if granularity == "" {
		granularity = "daily"
	}
	sent := len(s.Collection(EmailsCollection).List())
	values := map[string]any{}
	for _, m := range metrics {
		values[m] = 0
	}
	if _, ok := values["sent"]; ok {
		values["sent"] = sent
	}
	resp := map[string]any{
		"object": "email_metrics", "start_date": start, "end_date": end, "metrics": metrics,
		"dimensions": dimensions, "granularity": granularity, "totals": values,
	}
	if contains(dimensions, "period") {
		row := map[string]any{"period": "2026-11-30"}
		for _, m := range metrics {
			row[m] = 0
		}
		resp["data"] = []any{row}
	}
	WriteJSON(w, http.StatusOK, resp)
}

func contains(list []string, v string) bool {
	for _, e := range list {
		if e == v {
			return true
		}
	}
	return false
}
