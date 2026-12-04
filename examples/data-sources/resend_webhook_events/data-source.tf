# The failed deliveries among the webhook's 100 newest events.
data "resend_webhook_events" "failed" {
  webhook_id = resend_webhook.app.id
  status     = ["failed"]
}

# Their IDs, for the resend_webhook_event_replay action's event_id:
#   terraform output -json failed_webhook_events
output "failed_webhook_events" {
  value = data.resend_webhook_events.failed.events[*].id
}

# Warn on every plan while deliveries are failing.
check "webhook_deliveries" {
  assert {
    condition     = length(data.resend_webhook_events.failed.events) == 0
    error_message = "${length(data.resend_webhook_events.failed.events)} recent webhook events failed to deliver."
  }
}
