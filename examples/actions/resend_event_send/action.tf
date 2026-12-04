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
