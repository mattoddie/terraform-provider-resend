# Move a scheduled email to a new time, by hand:
#   terraform apply -invoke=action.resend_email_reschedule.launch
action "resend_email_reschedule" "launch" {
  config {
    email_id     = "49a3999c-0ce1-4ea6-ab68-afcd6dc2e794"
    scheduled_at = "2026-12-25T09:00:00Z"
  }
}
