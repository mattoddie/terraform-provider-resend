action "resend_webhook_event_replay" "example" {
  config {
    webhook_id = resend_webhook.events.id
    event_id   = "5d3b7a1e-9c2f-4b7e-8a41-0e6f3c1d2b90"
  }
}

# Invoke it on demand, for example after the endpoint was down:
#   terraform apply -invoke=action.resend_webhook_event_replay.example
