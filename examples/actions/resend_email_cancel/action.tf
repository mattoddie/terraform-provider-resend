# Cancel a scheduled email, by hand:
#   terraform apply -invoke=action.resend_email_cancel.launch
action "resend_email_cancel" "launch" {
  config {
    email_id = "49a3999c-0ce1-4ea6-ab68-afcd6dc2e794"
  }
}
