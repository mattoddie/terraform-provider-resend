data "resend_webhook_event" "missed" {
  webhook_id = resend_webhook.app.id
  id         = "msg_1srOrx2ZWZBpBUvZwXKQmoEYga2"
}

# Why the endpoint rejected it: the status code of each attempt, newest first.
output "missed_event_attempts" {
  value = data.resend_webhook_event.missed.attempts[*].http_status_code
}

# The payload is sensitive JSON; decode it to read fields.
output "missed_event_email_id" {
  value     = jsondecode(data.resend_webhook_event.missed.payload).data.email_id
  sensitive = true
}
