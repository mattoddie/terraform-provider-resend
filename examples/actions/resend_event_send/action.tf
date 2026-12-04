action "resend_event_send" "test_signup" {
  config {
    event = "user.created"
    email = "test@example.com"
    payload = {
      plan  = "pro"
      seats = 3
    }
  }
}

# Send the event once, for example to try out an automation:
#   terraform apply -invoke=action.resend_event_send.test_signup
# Invoking it again with the same payload within 24 hours starts no new runs.

# An event from your own system: the key that identifies it there makes sure
# it starts the automation once, even if the action runs again.
action "resend_event_send" "order_paid" {
  config {
    event           = "order.paid"
    email           = "customer@example.com"
    idempotency_key = "order/123"
    payload = {
      order_id = "123"
    }
  }
}
