action "resend_broadcast_cancel" "december" {
  config {
    broadcast_id = "49a3999c-0ce1-4ea6-ab68-afcd6dc2e794" # a scheduled broadcast
  }
}

# Cancel a scheduled broadcast before Resend sends it:
#   terraform apply -invoke=action.resend_broadcast_cancel.december
