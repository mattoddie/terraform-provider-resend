resource "resend_broadcast" "december" {
  segment_id = "78261eea-8f8b-4381-83c6-79fa7120f1cf"
  from       = "Acme <news@example.com>"
  subject    = "What's new at Acme"
  html       = "<p>Hello</p>"
}

action "resend_broadcast_send" "december" {
  config {
    broadcast_id = resend_broadcast.december.id
    # Omit scheduled_at to send at once. It takes ISO 8601 or natural language.
    scheduled_at = "2026-12-15T09:00:00Z"
  }
}

# This sends real email and cannot be undone. Run it deliberately:
#   terraform apply -invoke=action.resend_broadcast_send.december
