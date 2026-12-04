action "resend_webhook_event_replay" "example" {
  config {
    webhook_id = resend_webhook.events.id
    event_id   = "msg_1srOrx2ZWZBpBUvZwXKQmoEYga2"
  }
}

# Invoke it on demand, for example after the endpoint was down:
#   terraform apply -invoke=action.resend_webhook_event_replay.example
