package resendx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/resend/resend-go/v4"
)

// Log is an API request log entry. List items carry no bodies.
type Log struct {
	ID             string          `json:"id"`
	CreatedAt      string          `json:"created_at"`
	Endpoint       string          `json:"endpoint"`
	Method         string          `json:"method"`
	ResponseStatus int64           `json:"response_status"`
	UserAgent      *string         `json:"user_agent"`
	RequestBody    json.RawMessage `json:"request_body"`
	ResponseBody   json.RawMessage `json:"response_body"`
}

// GetLog reads a log entry by id.
func (c *Client) GetLog(ctx context.Context, id string) (Log, error) {
	var l Log
	if err := c.Do(ctx, http.MethodGet, "logs/"+url.PathEscape(id), nil, &l); err != nil {
		return Log{}, err
	}
	return l, nil
}

// ListLogs reads one page of log entries, newest first.
func (c *Client) ListLogs(ctx context.Context, opts *resend.ListOptions) ([]Log, bool, error) {
	var out struct {
		HasMore bool  `json:"has_more"`
		Data    []Log `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, "logs"+pageQuery(opts), nil, &out); err != nil {
		return nil, false, err
	}
	return out.Data, out.HasMore, nil
}

// MetricsQuery is the query of GET /emails/metrics; empty fields take the
// API's defaults.
type MetricsQuery struct {
	StartDate   string
	EndDate     string
	Timezone    string
	Granularity string
	Metrics     []string
	Dimensions  []string
	DomainID    []string
	EmailID     []string
	BroadcastID []string
}

// Metrics is GET /emails/metrics. Each Data row holds dimension keys
// (strings) and metrics (numbers).
type Metrics struct {
	StartDate   string             `json:"start_date"`
	EndDate     string             `json:"end_date"`
	Granularity string             `json:"granularity"`
	Metrics     []string           `json:"metrics"`
	Dimensions  []string           `json:"dimensions"`
	Totals      map[string]float64 `json:"totals"`
	Data        []map[string]any   `json:"data"`
}

// GetMetrics reads email metrics.
func (c *Client) GetMetrics(ctx context.Context, q MetricsQuery) (Metrics, error) {
	v := url.Values{}
	set := func(k, s string) {
		if s != "" {
			v.Set(k, s)
		}
	}
	set("start_date", q.StartDate)
	set("end_date", q.EndDate)
	set("timezone", q.Timezone)
	set("granularity", q.Granularity)
	set("metrics", strings.Join(q.Metrics, ","))
	set("dimensions", strings.Join(q.Dimensions, ","))
	set("domain_id", strings.Join(q.DomainID, ","))
	set("email_id", strings.Join(q.EmailID, ","))
	set("broadcast_id", strings.Join(q.BroadcastID, ","))
	path := "emails/metrics"
	if len(v) > 0 {
		path += "?" + v.Encode()
	}
	var m Metrics
	if err := c.Do(ctx, http.MethodGet, path, nil, &m); err != nil {
		return Metrics{}, err
	}
	return m, nil
}
