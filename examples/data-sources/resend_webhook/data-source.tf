# Look a webhook up by ID...
data "resend_webhook" "by_id" {
  id = "4dd369bc-aa82-4ff3-97de-514ae3000ee0"
}

# ...or by its endpoint.
data "resend_webhook" "by_endpoint" {
  endpoint = "https://example.com/resend/webhooks"
}

output "webhook_events" {
  value = data.resend_webhook.by_endpoint.events
}
