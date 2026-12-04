# Weekly delivery and open rates for November, per sending domain.
data "resend_email_metrics" "november" {
  start_date  = "2026-11-01"
  end_date    = "2026-11-30"
  timezone    = "Europe/London"
  granularity = "weekly"
  metrics     = ["sent", "delivery_rate", "open_rate"]
  dimensions  = ["period", "domain"]
}

output "november_sent" {
  value = data.resend_email_metrics.november.totals["sent"]
}
